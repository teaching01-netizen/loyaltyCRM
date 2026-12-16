package legacy

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"math/rand"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	gopath "path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/xlsx"
)

var storeErrSyncRunning = store.ErrSyncRunning

// Legacy sync client + harvest (doc 09 phase 4): a Go port of cmd/harvest
// (list endpoints, movements export) and scripts/harvest_details.py (HTML
// detail forms, course_js/permission extras, enrolment/session/roster
// DataTables POSTs). It writes the same lake layout the Python transform
// reads — lists/<name>/page-*.json, movements/movements.xlsx,
// details/<entity>/<key>.json — atomically (tmp+rename) and skips existing
// detail files, so an interrupted job resumes instead of restarting.
// Credentials come only from service.MigrationConfig (env); errors never carry them.

const legacyUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/156.0.0.0 Safari/537.36"

type legacyEndpoint struct {
	name        string
	path        string
	columns     []string
	extra       map[string]string
	orderColumn int
}

var legacySpecs = map[string]legacyEndpoint{
	"students": {
		name: "students", path: "/admin/api/UserGroupSearch",
		columns: []string{"StudentID", "FullName", "School", "MobilePhone", "ParentPhone", "", "TerminateStatus", "ExpireDateStr", ""},
		extra:   map[string]string{"keyword": "", "IsActive": ""},
	},
	"courses": {
		name: "courses", path: "/admin/api/SearchCourseIndex",
		columns: []string{"Name", "Cycle", "CycleStatus", "Teacher", "StatusInt", "", ""},
		extra:   map[string]string{"CouseID": "", "Status": "", "startDate": "01/01/2000", "endDate": "31/12/2099"},
	},
	"campaigns": {
		name: "campaigns", path: "/admin/api/SearchCampaignIndex",
		columns: []string{"Code", "Name", "TypeName", "Point", "Limit", "Active", "", ""},
		extra:   map[string]string{"CampaignID": "", "CampaignType": "", "CampaignStatus": ""},
	},
	"balances": {
		name: "balances", path: "/admin/api/SearchSummaryPoint",
		columns: []string{"StudentID", "Fullname", "Nickname", "CurrentPoint", ""},
		extra:   map[string]string{"UserID": ""},
	},
	"rewards": {
		name: "rewards", path: "/admin/api/RewardSearch",
		columns: []string{"Ordering", "RewardName", "RewardImage", "PointRedeem", "StartDate", "EndDate", "Status", "CurrentRedeemed", ""},
		extra:   map[string]string{"keyword": ""},
	},
	"redemptions": {
		name: "redemptions", path: "/admin/api/RewardRedemption",
		columns:     []string{"", "RedemptionID", "RedemptionDate", "StudentID", "FullName", "RewardName", "RedemptionPoint", "Status", "Reason"},
		orderColumn: 1,
		extra:       map[string]string{"UserID": "", "RewardID": "", "Status": "", "StartDate": "", "EndDate": ""},
	},
	"staff": {
		name: "staff", path: "/admin/api/AdminSearch",
		columns: []string{"ROLE_NAME", "EMAIL", "UPDATE_BY", "ADMIN_ID", ""},
		extra:   map[string]string{"keyword": ""},
	},
	"roles": {
		name: "roles", path: "/admin/api/PermisisonSearch", // their typo, their API
		columns: []string{"ROLE_NAME", "LIST_PERMISSION", "UPDATE_BY", "ID", ""},
		extra:   map[string]string{"keyword": ""},
	},
	"attendanceCourses": {
		name: "attendanceCourses", path: "/admin/api/ClassAttendanceSearch",
		columns: []string{"CourseName", "Cycle", "Enrolled"},
		extra:   map[string]string{"keyword": ""},
	},
}

var legacySpecOrder = []string{"students", "courses", "campaigns", "balances", "rewards", "redemptions", "staff", "roles", "attendanceCourses"}

// harvestStats accumulates the counters a job report carries (FR-6).
type harvestStats struct {
	requests       atomic.Int64
	retries        atomic.Int64
	cacheHits      atomic.Int64
	detailsFetched atomic.Int64
	mediaFetched   atomic.Int64
	mediaCacheHits atomic.Int64
	deletedKeys    atomic.Int64
}

func (s *harvestStats) view(elapsed time.Duration) service.HarvestStatsView {
	return service.HarvestStatsView{
		Requests: s.requests.Load(), Retries: s.retries.Load(),
		CacheHits: s.cacheHits.Load(), DetailsFetched: s.detailsFetched.Load(),
		MediaFetched: s.mediaFetched.Load(), MediaCacheHits: s.mediaCacheHits.Load(),
		DeletedKeys: s.deletedKeys.Load(), ElapsedSeconds: int64(elapsed / time.Second),
	}
}

func (s *harvestStats) summary() string {
	return fmt.Sprintf("harvest: %d requests · %d retries · %d detail fetches · %d cache hits · %d media fetches · %d media hits",
		s.requests.Load(), s.retries.Load(), s.detailsFetched.Load(), s.cacheHits.Load(),
		s.mediaFetched.Load(), s.mediaCacheHits.Load())
}

// rateLimiter is a stdlib token bucket: one per host (INV-H5), enforced in
// doPost/doGet so no code path bypasses it.
type rateLimiter struct {
	mu     sync.Mutex
	rate   float64 // tokens per second
	burst  float64
	tokens float64
	last   time.Time
	now    func() time.Time
}

func newRateLimiter(rps int) *rateLimiter {
	if rps < 1 {
		rps = 1
	}
	nowFn := time.Now
	return &rateLimiter{rate: float64(rps), burst: float64(rps), tokens: float64(rps), last: nowFn(), now: nowFn}
}

func (l *rateLimiter) wait(ctx context.Context) error {
	for {
		l.mu.Lock()
		now := l.now()
		l.tokens += now.Sub(l.last).Seconds() * l.rate
		if l.tokens > l.burst {
			l.tokens = l.burst
		}
		l.last = now
		if l.tokens >= 1 {
			l.tokens--
			l.mu.Unlock()
			return nil
		}
		deficit := 1 - l.tokens
		l.mu.Unlock()
		wait := time.Duration(deficit / l.rate * float64(time.Second))
		if wait < time.Millisecond {
			wait = time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

// backoffSleep is jittered exponential backoff for 429/5xx (NFR-1).
func backoffSleep(ctx context.Context, attempt int, stats *harvestStats) error {
	base := 250 * time.Millisecond << attempt
	if base > 8*time.Second {
		base = 8 * time.Second
	}
	jitter := time.Duration(rand.Int63n(int64(base/2) + 1))
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(base/2 + jitter):
	}
	if stats != nil {
		stats.retries.Add(1)
	}
	return nil
}

type legacyClient struct {
	base          string
	user          string
	pass          string
	http          *http.Client
	limiter       *rateLimiter
	workers       int
	mediaWorkers  int
	mediaRPSVal   int
	mediaBase     string
	bkk           *time.Location
	listPageLen   int
	sessionUserID string
	cacheTTL      time.Duration
	stats         *harvestStats
	now           func() time.Time
	owner         *Legacy
	// loginMu serializes re-login; loginGen counts successful logins so
	// N workers that all see an expired session re-login once (INV-H6).
	loginMu  sync.Mutex
	loginGen atomic.Int64
}

func newLegacyClient(cfg service.MigrationConfig) (*legacyClient, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return newLegacyClientWithHTTP(cfg, &http.Client{Timeout: 120 * time.Second, Jar: jar, CheckRedirect: SameHostRedirectPolicy})
}

func newLegacyClientWithHTTP(cfg service.MigrationConfig, hc *http.Client) (*legacyClient, error) {
	return &legacyClient{
		base:         strings.TrimRight(cfg.OldSiteBaseURL, "/"),
		user:         cfg.OldSiteUsername,
		pass:         cfg.OldSitePassword,
		http:         hc,
		limiter:      newRateLimiter(cfgRPS(cfg)),
		workers:      cfgWorkers(cfg),
		mediaWorkers: cfgMediaWorkers(cfg),
		mediaRPSVal:  cfgRPS(cfg),
		mediaBase:    cfgMediaBaseURL(cfg),
		bkk:          cfg.Bangkok,
		listPageLen:  5000,
		cacheTTL:     cfgCacheTTL(cfg),
		now:          time.Now,
		stats:        &harvestStats{},
	}, nil
}

func (c *legacyClient) cfgMediaBase() string {
	if c.mediaBase == "" {
		return defaultMediaBaseURL
	}
	return c.mediaBase
}

func (c *legacyClient) mediaRPS() int {
	if c.mediaRPSVal < 1 {
		return defaultHarvestRPS
	}
	return c.mediaRPSVal
}

// reloginOnce re-logs in only if nobody else already did since seenGen.
func (c *legacyClient) reloginOnce(ctx context.Context, seenGen int64) error {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	if c.loginGen.Load() != seenGen {
		return nil
	}
	if err := c.loginLocked(ctx); err != nil {
		return err
	}
	c.loginGen.Add(1)
	return nil
}

// login performs a fresh login under loginMu and bumps the generation.
func (c *legacyClient) login(ctx context.Context) error {
	c.loginMu.Lock()
	defer c.loginMu.Unlock()
	if err := c.loginLocked(ctx); err != nil {
		return err
	}
	c.loginGen.Add(1)
	return nil
}

func (c *legacyClient) loginLocked(ctx context.Context) error {
	form := url.Values{"email": {c.user}, "password": {c.pass}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/admin/", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", legacyUserAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("legacy login transport: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body) // drain only; the login outcome is the status/final-path check below
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Request.URL.Path, "/admin/Home") {
		return fmt.Errorf("legacy login failed: status=%d final_path=%s", resp.StatusCode, resp.Request.URL.Path)
	}
	return nil
}

func pageBody(ep legacyEndpoint, extra map[string]string, draw, start, length int) string {
	v := url.Values{}
	v.Set("draw", fmt.Sprint(draw))
	for i, col := range ep.columns {
		p := fmt.Sprintf("columns[%d]", i)
		v.Set(p+"[data]", col)
		v.Set(p+"[name]", col)
		v.Set(p+"[searchable]", "true")
		v.Set(p+"[orderable]", "true")
		v.Set(p+"[search][value]", "")
		v.Set(p+"[search][regex]", "false")
	}
	v.Set("order[0][column]", fmt.Sprint(ep.orderColumn))
	v.Set("order[0][dir]", "asc")
	v.Set("start", fmt.Sprint(start))
	v.Set("length", fmt.Sprint(length))
	v.Set("search[value]", "")
	v.Set("search[regex]", "false")
	for k, val := range extra {
		v.Set(k, val)
	}
	return v.Encode()
}

func looksLikeLoginOrError(status int, body []byte) bool {
	if status != http.StatusOK {
		return true
	}
	s := string(body)
	return strings.Contains(s, "Runtime Error") || strings.Contains(s, "name=\"password\"")
}

func (c *legacyClient) doPost(ctx context.Context, path, body string) ([]byte, int, error) {
	if err := c.limiter.wait(ctx); err != nil {
		return nil, 0, err
	}
	c.stats.requests.Add(1)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, strings.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("User-Agent", legacyUserAgent)
	req.Header.Set("Referer", c.base+"/admin/")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := ReadBounded(resp.Body, maxLegacyResponseBytes)
	return b, resp.StatusCode, err
}

func (c *legacyClient) doGet(ctx context.Context, path string) ([]byte, int, error) {
	if err := c.limiter.wait(ctx); err != nil {
		return nil, 0, err
	}
	c.stats.requests.Add(1)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", legacyUserAgent)
	req.Header.Set("Referer", c.base+"/admin/")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := ReadBounded(resp.Body, maxLegacyResponseBytes)
	return b, resp.StatusCode, err
}

func (c *legacyClient) fetchPageRaw(ctx context.Context, ep legacyEndpoint, extra map[string]string, draw, start, length int) ([]byte, int, error) {
	relogged := false
	for attempt := 0; attempt < 5; attempt++ {
		gen := c.loginGen.Load()
		body, status, err := c.doPost(ctx, ep.path, pageBody(ep, extra, draw, start, length))
		if err != nil {
			return nil, status, err
		}
		if status == http.StatusTooManyRequests || status >= 500 {
			if attempt == 4 {
				return nil, status, fmt.Errorf("endpoint %s start=%d: status=%d (after retries)", ep.name, start, status)
			}
			if berr := backoffSleep(ctx, attempt, c.stats); berr != nil {
				return nil, status, berr
			}
			continue
		}
		if looksLikeLoginOrError(status, body) {
			if relogged {
				return nil, status, fmt.Errorf("endpoint %s start=%d: status=%d (after re-login)", ep.name, start, status)
			}
			relogged = true
			if lerr := c.reloginOnce(ctx, gen); lerr != nil {
				return nil, status, fmt.Errorf("re-login: %w", lerr)
			}
			continue
		}
		return body, status, nil
	}
	return nil, 0, fmt.Errorf("endpoint %s start=%d: exhausted retries", ep.name, start)
}

func (c *legacyClient) extraFor(ep legacyEndpoint) map[string]string {
	extra := make(map[string]string, len(ep.extra)+1)
	for k, v := range ep.extra {
		extra[k] = v
	}
	if ep.name == "attendanceCourses" && c.sessionUserID != "" {
		extra["UserID"] = c.sessionUserID
	}
	return extra
}

func (c *legacyClient) resolveSessionUserID(ctx context.Context) error {
	ep := legacySpecs["staff"]
	body, _, err := c.fetchPageRaw(ctx, ep, map[string]string{"keyword": c.user}, 1, 0, 1)
	if err != nil {
		return fmt.Errorf("resolve session user: %w", err)
	}
	var page struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return err
	}
	for _, row := range page.Data {
		if id, ok := row["ADMIN_ID"].(string); ok && id != "" {
			c.sessionUserID = id
			return nil
		}
	}
	return fmt.Errorf("resolve session user: no staff row for login email")
}

// postDT fetches one DataTables page (enrollments/sessions/rosters shape).
func (c *legacyClient) postDT(ctx context.Context, path string, cols []string, extra map[string]string) (map[string]any, error) {
	ep := legacyEndpoint{name: path, path: path, columns: cols}
	body, status, err := c.fetchPageRaw(ctx, ep, extra, 1, 0, 1000)
	if err != nil {
		return nil, fmt.Errorf("POST %s http %d: %w", path, status, err)
	}
	var page map[string]any
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("POST %s decode: %w", path, err)
	}
	return page, nil
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func mkdirAll0700(dir string) error          { return os.MkdirAll(dir, 0o700) }
func readFileBytes(p string) ([]byte, error) { return os.ReadFile(p) }
func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

type pageResponse struct {
	Data            []json.RawMessage `json:"data"`
	Draw            int               `json:"draw"`
	RecordsFiltered int               `json:"recordsFiltered"`
	RecordsTotal    int               `json:"recordsTotal"`
}

func (c *legacyClient) fetchPageFile(ctx context.Context, ep legacyEndpoint, extra map[string]string, dir string, draw, start, length int) (pageResponse, error) {
	body, _, err := c.fetchPageRaw(ctx, ep, extra, draw, start, length)
	if err != nil {
		return pageResponse{}, err
	}
	var page pageResponse
	if err := json.Unmarshal(body, &page); err != nil {
		return pageResponse{}, fmt.Errorf("endpoint %s start=%d: decode: %w", ep.name, start, err)
	}
	file := gopath.Join(dir, fmt.Sprintf("page-%06d.json", start))
	if err := writeFileAtomic(file, body); err != nil {
		return pageResponse{}, err
	}
	return page, nil
}

func (c *legacyClient) harvestLists(ctx context.Context, outDir string, progress func(string)) error {
	return c.harvestListsCached(ctx, outDir, progress, nil)
}

// harvestListsCached probes every endpoint at the large page length
// (doc 10 phase 2): one request per endpoint when the server honors it,
// parallel remaining pages when the first page proves the stride, and
// plain sequential paging when the server caps the page size — the
// recordsTotal assertion runs either way, so a cap can never lose rows.
func (c *legacyClient) harvestListsCached(ctx context.Context, outDir string, progress func(string), cache *legacyCache) error {
	pageLen := c.listPageLen
	if pageLen < 1 {
		pageLen = 5000
	}
	for _, name := range legacySpecOrder {
		ep := legacySpecs[name]
		if progress != nil {
			progress("harvesting lists: " + name)
		}
		dir := gopath.Join(outDir, name)
		if err := mkdirAll0700(dir); err != nil {
			return err
		}
		extra := c.extraFor(ep)
		first, err := c.fetchPageFile(ctx, ep, extra, dir, 1, 0, pageLen)
		if err != nil {
			return err
		}
		total := first.RecordsTotal
		stride := len(first.Data)
		got := stride
		if total > 0 && stride > 0 && stride < pageLen {
			// Server capped the page: walk sequentially at the real stride.
			start := stride
			for got < total {
				if err := ctx.Err(); err != nil {
					return err
				}
				page, err := c.fetchPageFile(ctx, ep, extra, dir, start/stride+1, start, pageLen)
				if err != nil {
					return err
				}
				if len(page.Data) == 0 {
					break
				}
				start += len(page.Data)
				got += len(page.Data)
			}
		} else if total > got && got == pageLen {
			// Stride proven: fetch the remaining pages in parallel.
			var starts []int
			for s := pageLen; s < total; s += pageLen {
				starts = append(starts, s)
			}
			listProgress := progress
			if progress != nil {
				listProgress = func(string) { progress("harvesting lists") }
			}
			if err := runParallel(ctx, c.workers, starts, listProgress, func(ctx context.Context, start int) error {
				_, err := c.fetchPageFile(ctx, ep, extra, dir, start/pageLen+1, start, pageLen)
				return err
			}); err != nil {
				return err
			}
			got = total
		}
		if total > 0 && got < total {
			return fmt.Errorf("endpoint %s: harvested %d of %d rows", ep.name, got, total)
		}
		if cache != nil {
			rows, rerr := readLakeListRows(outDir, name)
			if rerr != nil {
				return rerr
			}
			agg := endpointRowsHash(rows, func(r map[string]any) string { return naturalKeyOf(name, r) })
			cache.recordEndpoint(name, total, agg)
		}
	}
	return nil
}

// readMovementsRows parses a movements xlsx (bytes) into raw cell rows,
// header first, dense by cell position like loadMovements. The generic
// xlsx.Read caps sheets at 20k rows (school uploads); the real movements
// export is ~28.5k rows, so the merge/spike path reads it here instead.
func readMovementsRows(data []byte) ([][]string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("movements xlsx: %w", err)
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	read := func(name string) ([]byte, bool) {
		f, ok := files[name]
		if !ok {
			return nil, false
		}
		rc, err := f.Open()
		if err != nil {
			return nil, false
		}
		defer rc.Close()
		b, err := ReadBounded(rc, maxArchiveEntryBytes)
		return b, err == nil
	}
	var shared []string
	if raw, ok := read("xl/sharedStrings.xml"); ok {
		var doc struct {
			Items []struct {
				Texts []string `xml:"t"`
			} `xml:"si"`
		}
		if err := xml.Unmarshal(raw, &doc); err == nil {
			for _, it := range doc.Items {
				shared = append(shared, strings.Join(it.Texts, ""))
			}
		}
	}
	raw, ok := read("xl/worksheets/sheet1.xml")
	if !ok {
		for name := range files {
			if strings.HasPrefix(name, "xl/worksheets/") && strings.HasSuffix(name, ".xml") {
				raw, ok = read(name)
				break
			}
		}
		if !ok {
			return nil, fmt.Errorf("movements xlsx: no worksheet")
		}
	}
	type cell struct {
		Ref string   `xml:"r,attr"`
		T   string   `xml:"t,attr"`
		V   string   `xml:"v"`
		Is  []string `xml:"is>t"`
	}
	type xrow struct {
		Cells []cell `xml:"c"`
	}
	var doc struct {
		Rows []xrow `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("movements xlsx: %w", err)
	}
	out := make([][]string, 0, len(doc.Rows))
	for _, xr := range doc.Rows {
		row := make([]string, 9)
		for i, c := range xr.Cells {
			if i >= 9 {
				break
			}
			v := c.V
			switch c.T {
			case "s":
				if n, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && n >= 0 && n < len(shared) {
					v = shared[n]
				}
			case "inlineStr":
				v = strings.Join(c.Is, "")
			}
			row[i] = v
		}
		out = append(out, row)
	}
	return out, nil
}

// movementRowDate parses a movements Date cell (text dd/mm/yyyy... or
// Excel serial) in Bangkok wall clock, for the window merge.
func movementRowDate(cell string, bkk *time.Location) (time.Time, bool) {
	if bkk == nil {
		bkk = time.UTC
	}
	s := strings.TrimSpace(cell)
	if s == "" {
		return time.Time{}, false
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
		base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
		naive := base.Add(time.Duration(f * float64(24*time.Hour)))
		return time.Date(naive.Year(), naive.Month(), naive.Day(), naive.Hour(), naive.Minute(), naive.Second(), naive.Nanosecond(), bkk), true
	}
	for _, layout := range []string{"02/01/2006 15:04:05", "02/01/2006 15:04", "02/01/2006", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, bkk); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
func (c *legacyClient) harvestMovements(ctx context.Context, outDir string) error {
	_, err := c.harvestMovementsCached(ctx, outDir, nil, time.Time{}, time.Time{}, true)
	return err
}

// exportMovementsBytes runs ExportMovement (dates dd/mm/yyyy, empty =
// all) and downloads the generated xlsx. Spike 2026-12-11: window
// exports are inclusive whole days and an exact multiset subset of the
// full export; full generation takes ~2.6s server-side.
func (c *legacyClient) exportMovementsBytes(ctx context.Context, startDate, endDate string) ([]byte, error) {
	form := url.Values{
		"Column": {"Date"}, "Sorting": {"asc"},
		"UserID": {""}, "CouseID": {""}, "CampaignID": {""}, "Adjust": {""},
		"StartDate": {startDate}, "EndDate": {endDate},
	}
	body, status, err := c.doPost(ctx, "/admin/Point/ExportMovement", form.Encode())
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK || strings.TrimSpace(string(body)) != "true" {
		return nil, fmt.Errorf("ExportMovement: status=%d (expected true)", status)
	}
	xlsxBytes, status, err := c.doGet(ctx, "/admin/Point/DownloadTransaction")
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK || len(xlsxBytes) < 4 || string(xlsxBytes[:2]) != "PK" {
		return nil, fmt.Errorf("DownloadTransaction: status=%d bytes=%d (not an xlsx zip)", status, len(xlsxBytes))
	}
	return xlsxBytes, nil
}

// mergeMovementWindows splices a date-windowed export into the cached
// full snapshot: rows before the window keep their cached bytes, rows
// in [start,endExcl) are replaced wholesale by the window export, rows
// at/after endExcl keep cached bytes. No tuple dedupe (the real file
// holds 157 duplicate tuples; replace-window preserves legitimate
// duplicates). Any unparseable date or out-of-window window row is an
// error -> caller falls back to a full export.
func mergeMovementWindows(cached, window [][]string, start, endExcl time.Time, bkk *time.Location) ([][]string, error) {
	if len(cached) == 0 || len(window) == 0 {
		return nil, fmt.Errorf("empty movements rows")
	}
	if strings.Join(cached[0], "\x00") != strings.Join(window[0], "\x00") {
		return nil, fmt.Errorf("movements header mismatch")
	}
	out := make([][]string, 0, len(cached)+len(window))
	out = append(out, cached[0])
	var post [][]string
	cachedInWindow := 0
	for _, r := range cached[1:] {
		if len(r) == 0 {
			continue
		}
		d, ok := movementRowDate(r[0], bkk)
		if !ok {
			return nil, fmt.Errorf("cached movements: unparseable date %q", r[0])
		}
		switch {
		case d.Before(start):
			out = append(out, r)
		case d.Before(endExcl):
			cachedInWindow++
		default:
			post = append(post, r)
		}
	}
	if len(window) == 1 && cachedInWindow > 0 {
		return nil, fmt.Errorf("window export empty but cache holds %d in-window rows", cachedInWindow)
	}
	for _, r := range window[1:] {
		if len(r) == 0 {
			continue
		}
		d, ok := movementRowDate(r[0], bkk)
		if !ok {
			return nil, fmt.Errorf("window movements: unparseable date %q", r[0])
		}
		if d.Before(start) || !d.Before(endExcl) {
			return nil, fmt.Errorf("window movements: row date %s outside window", d.Format("2006-01-02"))
		}
		out = append(out, r)
	}
	out = append(out, post...)
	return out, nil
}

// harvestMovementsCached fetches movements into the job lake (doc 10
// phase 6): a full export when forced or no valid cache snapshot, else
// a date-windowed export merged into the cached snapshot. Either way
// the result becomes the new cached snapshot. Returns deltaUsed.
func (c *legacyClient) harvestMovementsCached(ctx context.Context, outDir string, cache *legacyCache, windowStart, windowEnd time.Time, forceFull bool) (bool, error) {
	dir := gopath.Join(outDir, "movements")
	if err := mkdirAll0700(dir); err != nil {
		return false, err
	}
	lakeFile := gopath.Join(dir, "movements.xlsx")
	bkk := c.bkk
	full := func() (bool, error) {
		data, err := c.exportMovementsBytes(ctx, "", "")
		if err != nil {
			return false, err
		}
		rows, perr := readMovementsRows(data)
		if perr != nil {
			return false, perr
		}
		if err := writeFileAtomic(lakeFile, data); err != nil {
			return false, err
		}
		if cache != nil {
			if err := cache.recordMovements(data, len(rows)-1); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	if forceFull || cache == nil || windowStart.IsZero() || windowEnd.Before(windowStart) {
		return full()
	}
	cachedData, _, ok := cache.movementsCache()
	if !ok {
		return full()
	}
	cachedRows, perr := readMovementsRows(cachedData)
	if perr != nil {
		return full()
	}
	endExcl := windowEnd.AddDate(0, 0, 1)
	winData, err := c.exportMovementsBytes(ctx, windowStart.Format("02/01/2006"), windowEnd.Format("02/01/2006"))
	if err != nil {
		return full()
	}
	winRows, perr := readMovementsRows(winData)
	if perr != nil {
		return full()
	}
	merged, merr := mergeMovementWindows(cachedRows, winRows, windowStart, endExcl, bkk)
	if merr != nil {
		return full()
	}
	mergedBytes, werr := xlsx.Write("Sheet1", merged)
	if werr != nil {
		return full()
	}
	if err := writeFileAtomic(lakeFile, mergedBytes); err != nil {
		return false, err
	}
	if err := cache.recordMovements(mergedBytes, len(merged)-1); err != nil {
		return false, err
	}
	return true, nil
}

// readLakeListRows reads a list endpoint's paged JSON from the lake.
func readLakeListRows(lakeDir, name string) ([]map[string]any, error) {
	files, err := gopath.Glob(gopath.Join(lakeDir, name, "page-*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []map[string]any
	for _, f := range files {
		data, err := readFileBytes(f)
		if err != nil {
			return nil, err
		}
		var page struct {
			Data []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(data, &page); err != nil {
			return nil, fmt.Errorf("lake %s: %w", f, err)
		}
		out = append(out, page.Data...)
	}
	return out, nil
}

// --- HTML detail forms ---------------------------------------------------------

type formOption struct {
	Value    string `json:"value"`
	Selected bool   `json:"selected"`
	Text     string `json:"text"`
}

type formField struct {
	Type    string       `json:"type"`
	Value   *string      `json:"value,omitempty"`
	Checked *bool        `json:"checked,omitempty"`
	Options []formOption `json:"options,omitempty"`
}

var (
	tagRe    = regexp.MustCompile(`(?is)<(input|textarea|select)\b([^>]*)>`)
	optionRe = regexp.MustCompile(`(?is)<option\b([^>]*)>(.*?)</option>`)
	imgRe    = regexp.MustCompile(`(?is)<img\b[^>]*\bsrc="([^"]*)"`)
	attrRe   = regexp.MustCompile(`([\w-]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'))?`)
	stripTag = regexp.MustCompile(`(?s)<[^>]*>`)
)

func parseAttrs(s string) (map[string]string, map[string]bool) {
	vals := map[string]string{}
	present := map[string]bool{}
	for _, m := range attrRe.FindAllStringSubmatch(s, -1) {
		name := strings.ToLower(m[1])
		present[name] = true
		v := m[2]
		if v == "" {
			v = m[3]
		}
		vals[name] = html.UnescapeString(v)
	}
	return vals, present
}

func cleanText(s string) string {
	return strings.TrimSpace(html.UnescapeString(stripTag.ReplaceAllString(s, "")))
}

// parseHTMLForm mirrors the Python FormParser: name -> [{type,value,checked}
// or {type: "select", options:[...]}].
func parseHTMLForm(body string) (map[string][]formField, []string) {
	fields := map[string][]formField{}
	locs := tagRe.FindAllStringSubmatchIndex(body, -1)
	lower := strings.ToLower(body)
	for _, loc := range locs {
		tag := strings.ToLower(body[loc[2]:loc[3]])
		attrs, present := parseAttrs(body[loc[4]:loc[5]])
		name := attrs["name"]
		switch tag {
		case "input":
			if name == "" {
				continue
			}
			v := attrs["value"]
			checked := present["checked"]
			fields[name] = append(fields[name], formField{Type: orDefault(attrs["type"], "text"), Value: &v, Checked: &checked})
		case "textarea":
			if name == "" {
				continue
			}
			end := strings.Index(lower[loc[1]:], "</textarea>")
			content := ""
			if end >= 0 {
				content = body[loc[1] : loc[1]+end]
			}
			content = html.UnescapeString(content)
			fields[name] = append(fields[name], formField{Type: "textarea", Value: &content})
		case "select":
			if name == "" {
				name = attrs["id"]
			}
			if name == "" {
				continue
			}
			end := strings.Index(lower[loc[1]:], "</select>")
			seg := ""
			if end >= 0 {
				seg = body[loc[1] : loc[1]+end]
			}
			f := formField{Type: "select", Options: []formOption{}}
			for _, om := range optionRe.FindAllStringSubmatch(seg, -1) {
				oa, op := parseAttrs(om[1])
				f.Options = append(f.Options, formOption{Value: oa["value"], Selected: op["selected"]})
			}
			// texts need the inner content; second pass keeps alignment simple
			i := 0
			for _, om := range optionRe.FindAllStringSubmatchIndex(seg, -1) {
				f.Options[i].Text = cleanText(seg[om[4]:om[5]])
				i++
			}
			fields[name] = append(fields[name], f)
		}
	}
	var images []string
	for _, m := range imgRe.FindAllStringSubmatch(body, -1) {
		src := m[1]
		if strings.Contains(src, "theme") || strings.Contains(src, "Logo") || strings.Contains(src, "favicon") || strings.Contains(src, "imgs/Warwick") {
			continue
		}
		images = append(images, src)
	}
	if images == nil {
		images = []string{}
	}
	return fields, images
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

var (
	permInputRe = regexp.MustCompile(`(?is)<input[^>]*name="ListPermission"[^>]*>`)
	permValRe   = regexp.MustCompile(`value="(\d+)"`)
	permLabRe   = regexp.MustCompile(`(?is)<span>([^<]*)</span>`)
	teacherJSRe = regexp.MustCompile(`TEACHER_ID"\)\.data\('select2'\)\.trigger\('select',\s*\{\s*data:\s*\{\s*"id":\s*'([^']+)'`)
	courseJSRe  = func(name string) *regexp.Regexp {
		return regexp.MustCompile(`(?s)var\s+` + name + `\s*=\s*(\[.*?\]);`)
	}
)

// runParallel runs fn over items with at most workers in flight; the first
// error cancels the rest (INV-H4: a failed task never reaches transform).
func runParallel[T any](ctx context.Context, workers int, items []T, progress func(string), fn func(ctx context.Context, item T) error) error {
	if workers < 1 {
		workers = 1
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	jobs := make(chan T)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range jobs {
				if err := fn(ctx, item); err != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					cancel()
					return
				}
				if progress != nil {
					progress("harvesting")
				}
			}
		}()
	}
send:
	for _, item := range items {
		select {
		case <-ctx.Done():
			break send
		case jobs <- item:
		}
	}
	close(jobs)
	wg.Wait()
	return firstErr
}

// fetchDetailRecordBytes GETs one HTML detail form and renders the lake
// record JSON (doc 09 shape), with single-flight re-login on expiry.
func (c *legacyClient) fetchDetailRecordBytes(ctx context.Context, path string, extra func(html string) map[string]any) ([]byte, error) {
	for attempt := 0; attempt < 3; attempt++ {
		gen := c.loginGen.Load()
		b, status, err := c.doGet(ctx, path)
		if err != nil {
			return nil, err
		}
		if status == http.StatusTooManyRequests || status >= 500 {
			if attempt >= 2 {
				return nil, fmt.Errorf("GET %s http %d", path, status)
			}
			if berr := backoffSleep(ctx, attempt, c.stats); berr != nil {
				return nil, berr
			}
			continue
		}
		if status != 200 {
			return nil, fmt.Errorf("GET %s http %d", path, status)
		}
		htmlBody := string(b)
		if strings.Contains(htmlBody, "Runtime Error") {
			if attempt >= 2 {
				return nil, fmt.Errorf("GET %s: runtime error after re-login", path)
			}
			if lerr := c.reloginOnce(ctx, gen); lerr != nil {
				return nil, lerr
			}
			continue
		}
		fields, images := parseHTMLForm(htmlBody)
		rec := map[string]any{
			"source":      path,
			"fetched_at":  c.now().UTC().Format(time.RFC3339),
			"html_sha256": hashHex(b),
			"fields":      fields,
			"images":      images,
		}
		if extra != nil {
			for k, v := range extra(htmlBody) {
				rec[k] = v
			}
		}
		return json.Marshal(rec)
	}
	return nil, fmt.Errorf("GET %s: exhausted retries", path)
}

func detailPath(lakeDir, entity, key string) string {
	return gopath.Join(lakeDir, "details", entity, key+".json")
}

func (c *legacyClient) detailRecord(ctx context.Context, lakeDir, entity, key, path string, extra func(html string) map[string]any) error {
	p := detailPath(lakeDir, entity, key)
	if fileExists(p) {
		return nil
	}
	data, err := c.fetchDetailRecordBytes(ctx, path, extra)
	if err != nil {
		return err
	}
	if err := mkdirAll0700(gopath.Dir(p)); err != nil {
		return err
	}
	return writeFileAtomic(p, data)
}

// deliverDetail is the changed-only gate (FR-2/INV-H1): a valid cache hit
// is linked into the job lake with no HTTP; a miss fetches, stores to the
// cache, then links. cache==nil keeps the legacy lake-skip behaviour.
func (c *legacyClient) deliverDetail(ctx context.Context, lakeDir, entity, key, listHash, mode string, cache *legacyCache, ttl time.Duration, fetch func(ctx context.Context) ([]byte, error)) error {
	dest := detailPath(lakeDir, entity, key)
	if cache != nil {
		if cache.valid(entity, key, listHash, mode, ttl) {
			c.stats.cacheHits.Add(1)
			return cache.linkOrCopyToJobLake(entity, key, lakeDir)
		}
	} else if fileExists(dest) {
		return nil
	}
	data, err := fetch(ctx)
	if err != nil {
		return err
	}
	c.stats.detailsFetched.Add(1)
	if cache != nil {
		if err := cache.storeDetail(entity, key, listHash, data); err != nil {
			return err
		}
		return cache.linkOrCopyToJobLake(entity, key, lakeDir)
	}
	if err := mkdirAll0700(gopath.Dir(dest)); err != nil {
		return err
	}
	return writeFileAtomic(dest, data)
}

func (c *legacyClient) harvestDetails(ctx context.Context, lakeDir string, progress func(string)) error {
	return c.harvestDetailsMode(ctx, lakeDir, progress, nil, "delta")
}

// harvestDetailsMode harvests every detail/postDT entity in parallel
// behind the rate limiter (doc 10 FR-2/3/5). mode "delta" trusts valid
// cache hits; mode "full" forces fresh detail fetches and reuses media.
func (c *legacyClient) harvestDetailsMode(ctx context.Context, lakeDir string, progress func(string), cache *legacyCache, mode string) error {
	ttl := cacheTTLDefault
	if cache != nil {
		ttl = c.cacheTTL
	}
	current := map[string]bool{}
	mark := func(entity, key string) {
		if key != "" {
			current[detailCacheKey(entity, key)] = true
		}
	}

	// Students
	students, err := readLakeListRows(lakeDir, "students")
	if err != nil {
		return err
	}
	var stuTasks []detailTaskT
	for _, r := range students {
		guid := strAny(r["StudentGuid"])
		if guid == "" {
			continue
		}
		mark("students", guid)
		stuTasks = append(stuTasks, detailTaskT{entity: "students", key: guid, listHash: rowHash(r), path: "/admin/UserGroup/Edit/" + guid})
	}
	if err := c.runDetailTasks(ctx, lakeDir, stuTasks, mode, cache, ttl, progress); err != nil {
		return err
	}
	// Staff
	staff, err := readLakeListRows(lakeDir, "staff")
	if err != nil {
		return err
	}
	var staffTasks []detailTaskT
	for _, r := range staff {
		guid := strAny(r["ADMIN_ID"])
		if guid == "" {
			continue
		}
		mark("staff", guid)
		staffTasks = append(staffTasks, detailTaskT{entity: "staff", key: guid, listHash: rowHash(r), path: "/admin/Administrator/Edit/" + guid})
	}
	if err := c.runDetailTasks(ctx, lakeDir, staffTasks, mode, cache, ttl, progress); err != nil {
		return err
	}
	// Roles
	roles, err := readLakeListRows(lakeDir, "roles")
	if err != nil {
		return err
	}
	var roleTasks []detailTaskT
	for _, r := range roles {
		rid := strAny(r["ID"])
		if rid == "" {
			continue
		}
		mark("roles", rid)
		roleTasks = append(roleTasks, detailTaskT{entity: "roles", key: rid, listHash: rowHash(r), path: "/admin/RolePermission/Edit/" + rid, extra: rolePermissionsExtra})
	}
	if err := c.runDetailTasks(ctx, lakeDir, roleTasks, mode, cache, ttl, progress); err != nil {
		return err
	}
	// Rewards
	rewards, err := readLakeListRows(lakeDir, "rewards")
	if err != nil {
		return err
	}
	var rewardTasks []detailTaskT
	for _, r := range rewards {
		rid := strAny(r["RewardID"])
		if rid == "" {
			continue
		}
		mark("rewards", rid)
		rewardTasks = append(rewardTasks, detailTaskT{entity: "rewards", key: rid, listHash: rowHash(r), path: "/admin/Reward/Edit/" + rid})
	}
	if err := c.runDetailTasks(ctx, lakeDir, rewardTasks, mode, cache, ttl, progress); err != nil {
		return err
	}
	// Campaigns
	campaigns, err := readLakeListRows(lakeDir, "campaigns")
	if err != nil {
		return err
	}
	var campTasks []detailTaskT
	for _, r := range campaigns {
		cid := strAny(r["ID"])
		if cid == "" {
			continue
		}
		mark("campaigns", cid)
		campTasks = append(campTasks, detailTaskT{entity: "campaigns", key: cid, listHash: rowHash(r), path: "/admin/Campaign/Edit/" + cid})
	}
	if err := c.runDetailTasks(ctx, lakeDir, campTasks, mode, cache, ttl, progress); err != nil {
		return err
	}
	// Courses
	courses, err := readLakeListRows(lakeDir, "courses")
	if err != nil {
		return err
	}
	var courseTasks []detailTaskT
	courseHash := map[string]string{}
	for _, r := range courses {
		cid := strAny(r["ID"])
		if cid == "" {
			continue
		}
		mark("courses", cid)
		courseHash[cid] = rowHash(r)
		courseTasks = append(courseTasks, detailTaskT{entity: "courses", key: cid, listHash: rowHash(r), path: "/admin/Course/Edit/" + cid, extra: courseJSExtra})
	}
	if err := c.runDetailTasks(ctx, lakeDir, courseTasks, mode, cache, ttl, progress); err != nil {
		return err
	}
	// Enrollments (per course) — parallel postDT tasks
	var enrollTasks []detailTaskT
	for _, r := range courses {
		cid := strAny(r["ID"])
		if cid == "" {
			continue
		}
		mark("enrollments", cid)
		enrollTasks = append(enrollTasks, detailTaskT{entity: "enrollments", key: cid, listHash: courseHash[cid], postPath: "/admin/api/SearchEnrollment", postExtra: map[string]string{"CouseID": cid, "UserID": ""}, postCols: []string{"Name", "AdminName", "Date", ""}})
	}
	if err := c.runDetailTasks(ctx, lakeDir, enrollTasks, mode, cache, ttl, progress); err != nil {
		return err
	}
	// Sessions (per attendance course), then rosters (depend on session ids)
	attCourses, err := readLakeListRows(lakeDir, "attendanceCourses")
	if err != nil {
		return err
	}
	var sessionTasks []detailTaskT
	for _, r := range attCourses {
		cid := strAny(r["ID"])
		if cid == "" {
			continue
		}
		mark("sessions", cid)
		sessionTasks = append(sessionTasks, detailTaskT{entity: "sessions", key: cid, listHash: rowHash(r), postPath: "/admin/api/ClassAttendanceDetailSearch", postExtra: map[string]string{"CouseID": cid, "keyword": ""}, postCols: []string{"dName", ""}})
	}
	if err := c.runDetailTasks(ctx, lakeDir, sessionTasks, mode, cache, ttl, progress); err != nil {
		return err
	}
	var sessionRows []map[string]any
	for _, r := range attCourses {
		cid := strAny(r["ID"])
		if cid == "" {
			continue
		}
		data, err := readFileBytes(detailPath(lakeDir, "sessions", cid))
		if err != nil {
			continue
		}
		var saved struct {
			Rows []map[string]any `json:"rows"`
		}
		if json.Unmarshal(data, &saved) == nil {
			for _, srow := range saved.Rows {
				cp := map[string]any{}
				for k, v := range srow {
					cp[k] = v
				}
				cp["course_id"] = anyFromStr(cid)
				sessionRows = append(sessionRows, cp)
			}
		}
	}
	var rosterTasks []detailTaskT
	for _, srow := range sessionRows {
		did := strAny(srow["dID"])
		if did == "" {
			continue
		}
		mark("rosters", did)
		srowCopy := srow
		rosterTasks = append(rosterTasks, detailTaskT{entity: "rosters", key: did, listHash: rowHash(srowCopy), rosterRow: srowCopy, postPath: "/admin/api/ClassAttendanceStudentCheckInSearch", postExtra: map[string]string{"CourseCampaignID": did, "keyword": ""}, postCols: []string{"StudentImg", "StudentName", "StudentNickName", "StudentSchool", "StudentCheckIn", "StudentPPoint", "StudentGivePoint"}})
	}
	if err := c.runDetailTasks(ctx, lakeDir, rosterTasks, mode, cache, ttl, progress); err != nil {
		return err
	}
	if cache != nil {
		n := cache.evictDeleted(current)
		c.stats.deletedKeys.Add(int64(n))
		if err := cache.save(); err != nil {
			return err
		}
	}
	return nil
}

// detailTaskT is one HTML-detail or postDT harvest unit (doc 10 §5.4:
// independent tasks run in parallel within each phase).
type detailTaskT struct {
	entity, key string
	listHash    string
	path        string
	extra       func(string) map[string]any
	postPath    string
	postExtra   map[string]string
	postCols    []string
	rosterRow   map[string]any
}

func (c *legacyClient) runDetailTasks(ctx context.Context, lakeDir string, tasks []detailTaskT, mode string, cache *legacyCache, ttl time.Duration, progress func(string)) error {
	labelled := progress
	if progress != nil {
		labelled = func(string) { progress("harvesting details") }
	}
	return runParallel(ctx, c.workers, tasks, labelled, func(ctx context.Context, t detailTaskT) error {
		return c.deliverDetail(ctx, lakeDir, t.entity, t.key, t.listHash, mode, cache, ttl, func(ctx context.Context) ([]byte, error) {
			if t.postPath != "" {
				return c.fetchPostDTRecord(ctx, t)
			}
			return c.fetchDetailRecordBytes(ctx, t.path, t.extra)
		})
	})
}

// fetchPostDTRecord renders one enrolments/sessions/rosters lake record.
func (c *legacyClient) fetchPostDTRecord(ctx context.Context, t detailTaskT) ([]byte, error) {
	page, err := c.postDT(ctx, t.postPath, t.postCols, t.postExtra)
	if err != nil {
		return nil, err
	}
	cidN, _ := strconv.Atoi(t.key)
	switch t.entity {
	case "enrollments":
		src := "POST /admin/api/SearchEnrollment CouseID=" + t.key
		return json.Marshal(map[string]any{"source": src, "course_id": cidN, "recordsTotal": page["recordsTotal"], "rows": page["data"]})
	case "sessions":
		src := "POST api/ClassAttendanceDetailSearch CouseID=" + t.key
		return json.Marshal(map[string]any{"source": src, "course_id": cidN, "recordsTotal": page["recordsTotal"], "rows": page["data"]})
	default: // rosters
		did := t.key
		src := "POST api/ClassAttendanceStudentCheckInSearch CourseCampaignID=" + did
		var cidVal any
		if t.rosterRow != nil {
			cidVal = t.rosterRow["course_id"]
		}
		return json.Marshal(map[string]any{"source": src, "course_id": cidVal, "session": withCourseID(t.rosterRow), "recordsTotal": page["recordsTotal"], "rows": page["data"]})
	}
}

func rolePermissionsExtra(htmlBody string) map[string]any {
	perms := []map[string]any{}
	for _, loc := range permInputRe.FindAllStringIndex(htmlBody, -1) {
		tag := htmlBody[loc[0]:loc[1]]
		var val any
		if m := permValRe.FindStringSubmatch(tag); m != nil {
			n, _ := strconv.Atoi(m[1])
			val = n
		}
		label := ""
		if m := permLabRe.FindStringSubmatch(htmlBody[loc[1]:min(len(htmlBody), loc[1]+200)]); m != nil {
			label = strings.TrimSpace(m[1])
		}
		perms = append(perms, map[string]any{"value": val, "checked": strings.Contains(tag, "checked"), "label": label})
	}
	return map[string]any{"permissions": perms}
}

func courseJSExtra(htmlBody string) map[string]any {
	out := map[string]any{}
	m := teacherJSRe.FindStringSubmatch(htmlBody)
	var teacher any
	if m != nil {
		teacher = m[1]
	}
	out["teacher_id_js"] = teacher
	inner := map[string]any{}
	for _, vn := range []string{"enroll", "Attend", "other"} {
		vals := []any{}
		if mm := courseJSRe(vn).FindStringSubmatch(htmlBody); mm != nil {
			var parsed []any
			if err := json.Unmarshal([]byte(mm[1]), &parsed); err == nil {
				vals = parsed
			}
		}
		inner[vn] = vals
	}
	out["course_js"] = map[string]any{
		"teacher_id_js": teacher,
		"enroll":        inner["enroll"],
		"Attend":        inner["Attend"],
		"other":         inner["other"],
	}
	return out
}

const cacheTTLDefault = 24 * time.Hour

func withCourseID(srow map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range srow {
		out[k] = v
	}
	return out
}

func anyFromStr(s string) any {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return s
}

func strAny(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		if t {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(t)
	}
}

// --- sync orchestration --------------------------------------------------------

func (m *Legacy) StartSync(ctx context.Context, actorID uuid.UUID) (int64, error) {
	if !m.SyncConfigured() {
		return 0, errs.ServiceUnavailable("Legacy sync is not configured on this server (OLD_SITE_* env is unset).")
	}
	lakeDir := m.syncLakeDir(uuid.NewString())
	jobID, owner, err := m.db.CreateSyncJobOwned(ctx, "sync", &actorID, lakeDir)
	if err != nil {
		if err == storeErrSyncRunning {
			return 0, errs.Conflict("A sync is already running.")
		}
		return 0, errs.Internal(err)
	}
	started := m.now().UTC()
	go m.runSyncJob(jobID, owner, lakeDir, started)
	return jobID, nil
}

func (m *Legacy) runSyncJob(jobID int64, owner, lakeDir string, started time.Time) {
	r := &jobRunner{m: m, kind: "sync", jobID: jobID, owner: owner, timeout: 30 * time.Minute, panicPrefix: "sync panicked"}
	r.run(func(ctx context.Context) {
		fail := func(stage string, err error) { r.fail(ctx, stage, err) }
		progress := func(stage string) { r.progress(ctx, stage) }
		client, err := m.newClient()
		if err != nil {
			fail("starting", err)
			return
		}
		if err := mkdirAll0700(lakeDir); err != nil {
			fail("starting", err)
			return
		}
		progress("logging in")
		if err := client.login(ctx); err != nil {
			fail("logging in", err)
			return
		}
		if err := client.resolveSessionUserID(ctx); err != nil {
			fail("resolving session", err)
			return
		}
		// Shared cache lake (doc 10 FR-4): details persist across jobs, so a
		// warm delta run downloads only changed rows.
		cache, err := loadLegacyCache(m.legacyCacheDir())
		if err != nil {
			fail("starting", err)
			return
		}
		cache.log = m.logger()
		progress("harvesting lists")
		if err := client.harvestListsCached(ctx, lakeDir, progress, cache); err != nil {
			fail("harvesting lists", err)
			return
		}
		// Best-effort: the cache is re-derivable from the legacy site, so a
		// failed save costs the next run extra downloads, not correctness.
		if err := cache.save(); err != nil {
			m.logger().Warn("legacy cache save failed; continuing (cache is re-derivable)", "err", err)
		}
		progress("harvesting movements")
		// Movements window-delta (doc 10 phase 6, spike-proven): fetch only
		// [snapshot-48h .. today] and splice into the cached full snapshot;
		// any doubt falls back to the full export inside the client.
		movWindowStart, movWindowEnd, forceMovFull := time.Time{}, time.Time{}, true
		if ent, ok := cache.lookupMovements(); ok {
			snap := ent.FetchedAt
			if wmAt, _, werr := m.db.Watermark(ctx); werr == nil && wmAt != nil && wmAt.Before(snap) {
				snap = *wmAt
			}
			bkk := m.cfg.Bangkok
			if bkk == nil {
				bkk = time.UTC
			}
			ws := snap.Add(-48 * time.Hour).In(bkk)
			movWindowStart = time.Date(ws.Year(), ws.Month(), ws.Day(), 0, 0, 0, 0, bkk)
			we := started.In(bkk)
			movWindowEnd = time.Date(we.Year(), we.Month(), we.Day(), 0, 0, 0, 0, bkk)
			if !movWindowEnd.Before(movWindowStart) {
				forceMovFull = false
			}
		}
		movementsDelta, err := client.harvestMovementsCached(ctx, lakeDir, cache, movWindowStart, movWindowEnd, forceMovFull)
		if err != nil {
			fail("harvesting movements", err)
			return
		}
		progress("harvesting details")
		if err := client.harvestDetailsMode(ctx, lakeDir, progress, cache, "delta"); err != nil {
			fail("harvesting details", err)
			return
		}
		progress("transforming")
		manifestHash, err := m.transformLake(ctx, lakeDir, m.cfg.Bangkok)
		if err != nil {
			fail("transforming", err)
			return
		}
		progress("diffing")
		uploadID := uuid.New()
		parseNotes, err := stageDerivedDir(ctx, m.db, uploadID, gopath.Join(lakeDir, "derived"), m.phones)
		if err != nil {
			fail("diffing", err)
			return
		}
		report, err := m.diffReport(ctx, uploadID, parseNotes)
		// Best-effort cleanup of the throwaway diff staging rows: the job
		// outcome below does not depend on it (uploadID is per-job).
		if err := m.db.DeleteStaged(ctx, uploadID); err != nil {
			m.logger().Warn("failed to delete staged diff rows after diffReport", "upload_id", uploadID.String(), "err", err)
		}
		if err != nil {
			fail("diffing", err)
			return
		}
		hv := client.stats.view(time.Since(started))
		summary := client.stats.summary()
		if movementsDelta {
			summary += " · movements window-delta"
		}
		syncReport := service.SyncReportView{Entities: report.Entities, Quarantine: report.Quarantine, Summary: summary, Harvest: &hv}
		// The watermark bounds the next delta sync: if it cannot be recorded
		// the job must fail, not complete (a completed row without a
		// watermark would silently re-delta from a stale point). It is set
		// before the completed-row write so fail() can still mark the job.
		// S19 publication fencing: a replaced owner's watermark must never
		// land. Re-check the lease immediately before recording it.
		if owner != "" {
			live, lerr := m.db.SyncJobLeaseLive(ctx, jobID, owner)
			if lerr != nil {
				fail("recording watermark", fmt.Errorf("check sync lease: %w", lerr))
				return
			}
			if !live {
				fail("recording watermark", fmt.Errorf("%w: sync job %d", store.ErrSyncJobFenced, jobID))
				return
			}
		}
		if err := m.db.SetWatermark(ctx, started, manifestHash); err != nil {
			fail("recording watermark", fmt.Errorf("set watermark: %w", err))
			return
		}
		// Audit the completed run (actor read back from the job row) before
		// marking completed, so an audit failure fails the job instead of
		// leaving an unaudited completion.
		job, jerr := m.db.GetSyncJob(ctx, jobID)
		if jerr != nil {
			fail("auditing", fmt.Errorf("read sync job for audit: %w", jerr))
			return
		}
		if job.ActorID != nil {
			if err := m.db.InTx(ctx, func(tx store.Querier) error {
				if owner != "" {
					live, lerr := m.db.SyncJobLeaseLive(ctx, jobID, owner)
					if lerr != nil {
						return fmt.Errorf("check sync lease: %w", lerr)
					}
					if !live {
						return fmt.Errorf("%w: sync job %d", store.ErrSyncJobFenced, jobID)
					}
				}
				return noteAudit(ctx, tx, job.ActorID, service.ActMigrationSync, "migration", fmt.Sprint(jobID), nil,
					map[string]any{"lake_dir": lakeDir, "manifest_hash": manifestHash})
			}); err != nil {
				fail("auditing", fmt.Errorf("write sync audit: %w", err))
				return
			}
		}
		if err := m.db.UpdateSyncJobOwned(ctx, jobID, owner, "completed", "completed", syncReport, "", true); err != nil {
			fail("diffing", err)
			return
		}
		m.logger().Info("legacy sync job completed", "job_id", jobID, "entities", len(report.Entities), "quarantine", len(report.Quarantine))
	})
}

// GetSyncJob reads one sync job for the page's poll.
func (m *Legacy) GetSyncJob(ctx context.Context, id int64) (service.SyncJobView, error) {
	job, err := m.db.GetSyncJob(ctx, id)
	if err != nil {
		return service.SyncJobView{}, errs.NotFound("sync job")
	}
	view := service.SyncJobView{
		ID: job.ID, Kind: job.Kind, Status: job.Status, Stage: job.Stage,
		StartedAt: job.StartedAt, FinishedAt: job.FinishedAt, Error: job.Error, LakeDir: job.LakeDir,
	}
	if len(job.Report) > 0 {
		var rep service.SyncReportView
		if err := json.Unmarshal(job.Report, &rep); err == nil {
			view.Report = &rep
		}
	}
	return view, nil
}

// ApplySync applies a completed sync's safe entities (doc 09 phase 6):
// students/courses/campaigns/enrollments/sessions/check-ins/course_campaigns
// upserted from the job's transformed lake; ledger, redemptions, rewards,
// users and roles are never touched by a sync apply.
func (m *Legacy) ApplySync(ctx context.Context, jobID int64, actorID uuid.UUID) (service.ApplyResultView, error) {
	job, err := m.db.GetSyncJob(ctx, jobID)
	if err != nil {
		return service.ApplyResultView{}, errs.NotFound("sync job")
	}
	if job.Kind != "sync" || job.Status != "completed" {
		return service.ApplyResultView{}, errs.Conflict("Only a completed sync can be applied.")
	}
	uploadID := uuid.New()
	if _, err := stageDerivedDir(ctx, m.db, uploadID, gopath.Join(job.LakeDir, "derived"), m.phones); err != nil {
		return service.ApplyResultView{}, errs.Internal(err)
	}
	watermark, _, err := m.db.Watermark(ctx)
	if err != nil {
		return service.ApplyResultView{}, errs.Internal(err)
	}
	results, err := m.db.ApplyBundle(ctx, uploadID, watermark, true)
	if err != nil {
		return service.ApplyResultView{}, errs.Internal(err)
	}
	return m.finishApply(ctx, uploadID, results, actorID, false, service.ActMigrationSyncApply)
}

func truncateStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
