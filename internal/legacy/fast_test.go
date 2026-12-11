package legacy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	gopath "path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/xlsx"
)

// Fake legacy site for doc 10 fast-harvest tests: counting logins/detail
// GETs/postDTs, optional latency (in-flight measurement), session-expiry
// injection (Runtime Error pages), and 429 injection.

type fakeLegacySite struct {
	srv *httptest.Server

	mu            sync.Mutex
	listRows      map[string][]map[string]any // by API path
	postRows      map[string][]map[string]any // by API path (enrolments/sessions/rosters)
	detailHTML    func(path string) string
	movementsXLSX []byte
	// movementsRows (header+data): when set, ExportMovement records the
	// requested window and DownloadTransaction serves the filtered
	// subset (inclusive whole days, like the real site per the spike).
	movementsRows [][]string
	exportStart   string
	exportEnd     string
	exportCalls   atomic.Int64

	logins       atomic.Int64
	detailGETs   atomic.Int64
	detailByPath sync.Map // path -> *atomic.Int64
	postByPath   sync.Map // path -> *atomic.Int64
	inFlight     atomic.Int64
	maxFlight    atomic.Int64

	latency     time.Duration
	capLength   int
	expireArmed atomic.Bool // while set, detail GETs answer Runtime Error; a login POST clears it
	fail429     sync.Map    // path -> *atomic.Int64 remaining 429s
}

func (f *fakeLegacySite) countPath(m *sync.Map, path string) int64 {
	v, _ := m.LoadOrStore(path, &atomic.Int64{})
	c := v.(*atomic.Int64)
	return c.Add(1)
}

func (f *fakeLegacySite) pathCount(m *sync.Map, path string) int64 {
	v, ok := m.Load(path)
	if !ok {
		return 0
	}
	return v.(*atomic.Int64).Load()
}

func (f *fakeLegacySite) detailCount(path string) int64 { return f.pathCount(&f.detailByPath, path) }
func (f *fakeLegacySite) postCount(path string) int64   { return f.pathCount(&f.postByPath, path) }

func (f *fakeLegacySite) track(w http.ResponseWriter, r *http.Request, fn func()) {
	cur := f.inFlight.Add(1)
	for {
		m := f.maxFlight.Load()
		if cur <= m || f.maxFlight.CompareAndSwap(m, cur) {
			break
		}
	}
	defer f.inFlight.Add(-1)
	if f.latency > 0 {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(f.latency):
		}
	}
	fn()
}

func newFakeLegacySite(t *testing.T) *fakeLegacySite {
	t.Helper()
	f := &fakeLegacySite{
		listRows: map[string][]map[string]any{},
		postRows: map[string][]map[string]any{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/admin/", func(w http.ResponseWriter, r *http.Request) {
		// Login POST is /admin/ exactly; detail pages live deeper.
		if r.URL.Path == "/admin/" {
			if r.Method != http.MethodPost {
				http.NotFound(w, r)
				return
			}
			f.logins.Add(1)
			f.expireArmed.Store(false)
			http.Redirect(w, r, "/admin/Home", http.StatusFound)
			return
		}
		if r.URL.Path == "/admin/Home" {
			w.Write([]byte("home"))
			return
		}
		if r.URL.Path == "/admin/Point/ExportMovement" {
			_ = r.ParseForm()
			f.mu.Lock()
			f.exportStart = r.Form.Get("StartDate")
			f.exportEnd = r.Form.Get("EndDate")
			f.mu.Unlock()
			f.exportCalls.Add(1)
			w.Write([]byte("true"))
			return
		}
		if r.URL.Path == "/admin/Point/DownloadTransaction" {
			if f.movementsRows != nil {
				f.mu.Lock()
				rows := f.movementsRows
				startS, endS := f.exportStart, f.exportEnd
				f.mu.Unlock()
				filtered := [][]string{rows[0]}
				if startS != "" && endS != "" {
					ws, _ := time.Parse("02/01/2006", startS)
					we, _ := time.Parse("02/01/2006", endS)
					endExcl := we.AddDate(0, 0, 1)
					for _, row := range rows[1:] {
						dd, err1 := time.Parse("02/01/2006 15:04:05", row[0])
						if err1 != nil {
							dd, _ = time.Parse("02/01/2006", row[0])
						}
						if dd.IsZero() {
							continue
						}
						if !dd.Before(ws) && dd.Before(endExcl) {
							filtered = append(filtered, row)
						}
					}
				} else {
					filtered = append(filtered, rows[1:]...)
				}
				b, _ := xlsx.Write("Sheet1", filtered)
				w.Write(b)
				return
			}
			w.Write(f.movementsXLSX)
			return
		}
		// Detail HTML pages.
		f.track(w, r, func() {
			f.detailGETs.Add(1)
			f.countPath(&f.detailByPath, r.URL.Path)
			if f.expireArmed.Load() {
				w.Write([]byte("<html>Runtime Error</html>"))
				return
			}
			htmlBody := "<html><body><form><input type=\"text\" name=\"FULL_NAME\" value=\"Fake\"></form></body></html>"
			if f.detailHTML != nil {
				htmlBody = f.detailHTML(r.URL.Path)
			}
			w.Write([]byte(htmlBody))
		})
	})
	mux.HandleFunc("/admin/api/", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", 400)
			return
		}
		path := r.URL.Path
		if v, ok := f.fail429.Load(path); ok {
			c := v.(*atomic.Int64)
			if c.Load() > 0 {
				c.Add(-1)
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
		}
		start, _ := strconv.Atoi(r.Form.Get("start"))
		length, _ := strconv.Atoi(r.Form.Get("length"))
		if length <= 0 {
			length = 500
		}
		if f.capLength > 0 && length > f.capLength {
			length = f.capLength
		}
		f.mu.Lock()
		rows := f.listRows[path]
		if rows == nil {
			rows = f.postRows[path]
		}
		f.mu.Unlock()
		f.countPath(&f.postByPath, path)
		total := len(rows)
		end := start + length
		if end > total {
			end = total
		}
		if start > total {
			start = total
		}
		var data []any
		for i := start; i < end; i++ {
			data = append(data, rows[i])
		}
		if data == nil {
			data = []any{}
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"draw":1,"recordsTotal":%d,"recordsFiltered":%d,"data":%s}`, total, total, mustJSON(data))
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeLegacySite) cfg() service.MigrationConfig {
	return service.MigrationConfig{
		OldSiteBaseURL: f.srv.URL, OldSiteUsername: "a@test.local", OldSitePassword: "secret-pw",
		HarvestWorkers: 4, HarvestRPS: 1000, MediaWorkers: 4, CacheTTLHours: 24,
	}
}

// seedSmallLegacy fills the minimum rows every endpoint needs.
func (f *fakeLegacySite) seedSmallLegacy() {
	f.listRows["/admin/api/UserGroupSearch"] = []map[string]any{
		{"StudentGuid": "g1", "StudentID": "W240001", "School": "Alpha"},
		{"StudentGuid": "g2", "StudentID": "W240002", "School": "Beta"},
	}
	f.listRows["/admin/api/AdminSearch"] = []map[string]any{
		{"ADMIN_ID": "staff1", "EMAIL": "a@test.local", "ROLE_NAME": "Administrator"},
	}
	f.listRows["/admin/api/PermisisonSearch"] = []map[string]any{{"ID": 1, "ROLE_NAME": "Administrator"}}
	f.listRows["/admin/api/RewardSearch"] = []map[string]any{{"RewardID": 7, "RewardName": "Sticker"}}
	f.listRows["/admin/api/SearchCampaignIndex"] = []map[string]any{{"ID": 5, "Name": "Join Bonus"}}
	f.listRows["/admin/api/SearchCourseIndex"] = []map[string]any{{"ID": 9, "Name": "Math"}}
	f.listRows["/admin/api/ClassAttendanceSearch"] = []map[string]any{{"ID": 3, "CourseName": "Math"}}
	f.postRows["/admin/api/SearchEnrollment"] = []map[string]any{}
	f.postRows["/admin/api/ClassAttendanceDetailSearch"] = []map[string]any{{"dID": "d1", "course_id": 3}}
	f.postRows["/admin/api/ClassAttendanceStudentCheckInSearch"] = []map[string]any{{"StudentName": "x"}}
}

func harvestAll(t *testing.T, c *legacyClient, lake string, cache *legacyCache, mode string) {
	t.Helper()
	ctx := context.Background()
	if err := c.harvestListsCached(ctx, lake, nil, cache); err != nil {
		t.Fatalf("lists: %v", err)
	}
	if cache != nil {
		if err := cache.save(); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.harvestDetailsMode(ctx, lake, nil, cache, mode); err != nil {
		t.Fatalf("details(%s): %v", mode, err)
	}
}

// Doc 10 FR-1/2/4 + NFR-2/3: warm cache = zero detail HTTP; one flipped
// list row = exactly one refetch; corrupt entry and expired TTL refetch;
// full mode forces fresh.
func TestFastHarvestCacheChangedOnly(t *testing.T) {
	f := newFakeLegacySite(t)
	f.seedSmallLegacy()
	c, err := newLegacyClient(f.cfg())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.login(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.resolveSessionUserID(ctx); err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	cacheDir := gopath.Join(base, "legacy-cache")
	cache, err := loadLegacyCache(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	lake1 := gopath.Join(base, "job1")
	harvestAll(t, c, lake1, cache, "delta")
	detailsAfterCold := f.detailGETs.Load()
	if detailsAfterCold != 7 {
		t.Fatalf("cold detail GETs = %d, want 7 HTML details", detailsAfterCold)
	}
	// Warm run into a fresh lake: zero detail/postDT HTTP.
	lake2 := gopath.Join(base, "job2")
	harvestAll(t, c, lake2, cache, "delta")
	if got := f.detailGETs.Load(); got != detailsAfterCold {
		t.Fatalf("warm detail GETs = %d, want unchanged %d (cache hits must skip HTTP)", got, detailsAfterCold)
	}
	for _, p := range []string{"/admin/api/SearchEnrollment", "/admin/api/ClassAttendanceDetailSearch", "/admin/api/ClassAttendanceStudentCheckInSearch"} {
		// postByPath also counts list probes under /admin/api/UserGroupSearch etc;
		// these three paths are only postDT tasks.
		if got := f.postCount(p); got != 1 {
			t.Fatalf("warm postDT %s count = %d, want 1 (cold only)", p, got)
		}
	}
	if _, err := os.Stat(detailPath(lake2, "students", "g1")); err != nil {
		t.Fatalf("warm lake missing linked detail: %v", err)
	}
	// Flip one student list row: exactly that detail refetches.
	f.mu.Lock()
	f.listRows["/admin/api/UserGroupSearch"][0]["School"] = "Alpha Changed"
	f.mu.Unlock()
	lake3 := gopath.Join(base, "job3")
	harvestAll(t, c, lake3, cache, "delta")
	if got := f.detailCount("/admin/UserGroup/Edit/g1"); got != 2 {
		t.Fatalf("g1 detail GETs = %d, want 2 (cold + changed)", got)
	}
	if got := f.detailCount("/admin/UserGroup/Edit/g2"); got != 1 {
		t.Fatalf("g2 detail GETs = %d, want 1 (unchanged)", got)
	}
	// Corrupt the g2 cache entry: treated as a miss, refetched.
	if err := os.WriteFile(cache.detailFile("students", "g2"), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	lake4 := gopath.Join(base, "job4")
	harvestAll(t, c, lake4, cache, "delta")
	if got := f.detailCount("/admin/UserGroup/Edit/g2"); got != 2 {
		t.Fatalf("g2 after corruption GETs = %d, want 2 (refetch)", got)
	}
	// Expire the campaign entry past TTL: hash-unchanged but refetched.
	cache2, err := loadLegacyCache(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	cache2.mu.Lock()
	e := cache2.m.Details[detailCacheKey("campaigns", "5")]
	e.FetchedAt = time.Now().Add(-48 * time.Hour)
	cache2.m.Details[detailCacheKey("campaigns", "5")] = e
	cache2.mu.Unlock()
	if err := cache2.save(); err != nil {
		t.Fatal(err)
	}
	lake5 := gopath.Join(base, "job5")
	harvestAll(t, c, lake5, cache2, "delta")
	if got := f.detailCount("/admin/Campaign/Edit/5"); got != 2 {
		t.Fatalf("campaign after TTL expiry GETs = %d, want 2", got)
	}
	// Full mode forces fresh details despite the warm cache.
	lake6 := gopath.Join(base, "job6")
	harvestAll(t, c, lake6, cache2, "full")
	if got := f.detailGETs.Load(); got != detailsAfterCold+1+1+1+7 {
		t.Fatalf("full-mode detail GETs = %d, want %d (all 7 refetched)", got, detailsAfterCold+10)
	}
}

// Doc 10 FR-3/INV-H6: parallel session expiry causes exactly one re-login.
func TestFastHarvestSessionExpirySingleRelogin(t *testing.T) {
	f := newFakeLegacySite(t)
	f.seedSmallLegacy()
	cfg := f.cfg()
	cfg.HarvestWorkers = 8
	c, err := newLegacyClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.login(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.resolveSessionUserID(ctx); err != nil {
		t.Fatal(err)
	}
	lake := t.TempDir()
	if err := c.harvestLists(ctx, lake, nil); err != nil {
		t.Fatal(err)
	}
	f.expireArmed.Store(true)
	if err := c.harvestDetailsMode(ctx, lake, nil, nil, "delta"); err != nil {
		t.Fatalf("details after expiry: %v", err)
	}
	if got := f.logins.Load(); got != 2 {
		t.Fatalf("logins = %d, want 2 (initial + exactly one re-login)", got)
	}
}

// Doc 10 NFR-1: 429s are retried with backoff and counted.
func TestFastHarvest429Backoff(t *testing.T) {
	f := newFakeLegacySite(t)
	f.seedSmallLegacy()
	remaining := &atomic.Int64{}
	remaining.Store(2)
	f.fail429.Store("/admin/api/UserGroupSearch", remaining)
	c, err := newLegacyClient(f.cfg())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.login(ctx); err != nil {
		t.Fatal(err)
	}
	lake := t.TempDir()
	if err := c.harvestLists(ctx, lake, nil); err != nil {
		t.Fatalf("lists with 429 injection: %v", err)
	}
	if got := c.stats.retries.Load(); got < 2 {
		t.Fatalf("retries = %d, want >=2", got)
	}
	rows, err := readLakeListRows(lake, "students")
	if err != nil || len(rows) != 2 {
		t.Fatalf("students rows = %d err=%v, want 2", len(rows), err)
	}
}

// Doc 10 phase 2: server caps page length at 2 — sequential fallback
// still harvests every row; recordsTotal asserted.
func TestFastHarvestPageCapFallback(t *testing.T) {
	f := newFakeLegacySite(t)
	f.seedSmallLegacy()
	f.capLength = 2
	students := make([]map[string]any, 0, 5)
	for i := 0; i < 5; i++ {
		students = append(students, map[string]any{"StudentGuid": fmt.Sprintf("g%d", i), "StudentID": fmt.Sprintf("W24000%d", i)})
	}
	f.listRows["/admin/api/UserGroupSearch"] = students
	c, err := newLegacyClient(f.cfg())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.login(ctx); err != nil {
		t.Fatal(err)
	}
	lake := t.TempDir()
	if err := c.harvestLists(ctx, lake, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := readLakeListRows(lake, "students")
	if err != nil || len(rows) != 5 {
		t.Fatalf("capped harvest rows = %d err=%v, want 5", len(rows), err)
	}
}

// Doc 10 FR-3: bounded parallelism — max in-flight <= workers, >1.
func TestFastHarvestBoundedParallelism(t *testing.T) {
	f := newFakeLegacySite(t)
	f.seedSmallLegacy()
	students := make([]map[string]any, 0, 24)
	for i := 0; i < 24; i++ {
		students = append(students, map[string]any{"StudentGuid": fmt.Sprintf("g%d", i), "StudentID": fmt.Sprintf("W2400%02d", i)})
	}
	f.listRows["/admin/api/UserGroupSearch"] = students
	f.latency = 15 * time.Millisecond
	cfg := f.cfg()
	cfg.HarvestWorkers = 8
	c, err := newLegacyClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.login(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.resolveSessionUserID(ctx); err != nil {
		t.Fatal(err)
	}
	lake := t.TempDir()
	if err := c.harvestLists(ctx, lake, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.harvestDetails(ctx, lake, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.maxFlight.Load(); got > 8 || got < 2 {
		t.Fatalf("max in-flight = %d, want 2..8 (bounded parallel)", got)
	}
}

// movements xlsx builder reused by the full-sync fake.
func fixtureMovementsXLSX(t *testing.T) []byte {
	t.Helper()
	b, err := xlsx.Write("Sheet1", [][]string{
		{"Date", "StudentID", "Fullname", "Nickname", "Campaign", "Course", "Description", "Points", "Adjusted"},
		{"05/01/2026 09:00:00", "W240001", "Araya Example", "", "Join Bonus", "-", "welcome", "50", "No"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Doc 10 phase 6: windowed movements merge (spike-proven semantics)
// preserves duplicate tuples, replaces only the window, and falls back
// to a full export when the cached snapshot is corrupt.
func TestMovementsWindowDeltaMerge(t *testing.T) {
	f := newFakeLegacySite(t)
	header := []string{"Date", "StudentID", "Fullname", "Nickname", "Campaign", "Course", "Description", "Points", "Adjusted"}
	mk := func(date, wcode, pts string) []string {
		return []string{date, wcode, "Araya Example", "", "Join Bonus", "-", "desc", pts, "No"}
	}
	dec15 := mk("15/12/2025 10:00:00", "W240001", "10")
	jan05 := mk("05/01/2026 10:00:00", "W240001", "20")
	jan31 := mk("31/01/2026 10:00:00", "W240001", "30")
	feb03 := mk("03/02/2026 10:00:00", "W240001", "40")
	f.movementsRows = [][]string{header, dec15, jan05, jan05, jan31, feb03}

	c, err := newLegacyClient(f.cfg())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.login(ctx); err != nil {
		t.Fatal(err)
	}
	bkk, _ := time.LoadLocation("Asia/Bangkok")
	c.bkk = bkk
	cacheDir := gopath.Join(t.TempDir(), "legacy-cache")
	cache, err := loadLegacyCache(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	readLake := func(lake string) [][]string {
		t.Helper()
		data, err := os.ReadFile(gopath.Join(lake, "movements", "movements.xlsx"))
		if err != nil {
			t.Fatal(err)
		}
		rows, err := readMovementsRows(data)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	lake1 := t.TempDir()
	delta, err := c.harvestMovementsCached(ctx, lake1, cache, time.Time{}, time.Time{}, true)
	if err != nil || delta {
		t.Fatalf("full harvest delta=%v err=%v, want false/nil", delta, err)
	}
	if got := readLake(lake1); len(got) != 6 {
		t.Fatalf("full lake rows = %d, want header+5", len(got))
	}
	// Legacy changes: Feb row points edited, new Jan row, new backdated
	// Dec row (before the window: the documented bounded-staleness case).
	feb03Edited := mk("03/02/2026 10:00:00", "W240001", "45")
	jan20 := mk("20/01/2026 10:00:00", "W240001", "25")
	dec20 := mk("20/12/2025 10:00:00", "W240001", "99")
	f.mu.Lock()
	f.movementsRows = [][]string{header, dec15, dec20, jan05, jan05, jan20, jan31, feb03Edited}
	f.mu.Unlock()

	ws := time.Date(2026, 1, 1, 0, 0, 0, 0, bkk)
	we := time.Date(2026, 2, 28, 0, 0, 0, 0, bkk)
	lake2 := t.TempDir()
	delta, err = c.harvestMovementsCached(ctx, lake2, cache, ws, we, false)
	if err != nil {
		t.Fatal(err)
	}
	if !delta {
		t.Fatal("window harvest delta=false, want true (valid cache + window)")
	}
	f.mu.Lock()
	startS, endS := f.exportStart, f.exportEnd
	f.mu.Unlock()
	if startS != "01/01/2026" || endS != "28/02/2026" {
		t.Fatalf("export window = %q..%q, want 01/01/2026..28/02/2026", startS, endS)
	}
	merged := readLake(lake2)
	wantPoints := []string{"10", "20", "20", "25", "30", "45"}
	if len(merged) != len(wantPoints)+1 {
		t.Fatalf("merged rows = %d, want header+%d: %v", len(merged), len(wantPoints), merged)
	}
	for i, p := range wantPoints {
		if merged[i+1][7] != p {
			t.Fatalf("merged row %d points=%q want %q (full: %v)", i, merged[i+1][7], p, merged)
		}
	}
	// Corrupt cache snapshot: next run falls back to a full export and
	// now sees every row including the backdated Dec one.
	if err := os.WriteFile(cache.movementsFile(), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	lake3 := t.TempDir()
	delta, err = c.harvestMovementsCached(ctx, lake3, cache, ws, we, false)
	if err != nil || delta {
		t.Fatalf("corrupt-cache harvest delta=%v err=%v, want full fallback", delta, err)
	}
	if got := readLake(lake3); len(got) != 8 {
		t.Fatalf("fallback lake rows = %d, want header+7 (all rows)", len(got))
	}
}

var _ = strings.Contains
