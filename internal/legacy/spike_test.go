//go:build spike

package legacy

// Phase 0 spike (doc 10 §7): MEASURES the real legacy site. Gated by
// LEGACY_SPIKE=1 so normal suites never touch the network. Reads
// OLD_SITE_* from the repo-root .env (../../.env relative to this
// package directory, internal/legacy; never printed). Staged politely: probes
// first at low rps, then escalating concurrency that stops at the first
// 429/error level, then one full and one date-windowed movement export.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	gopath "path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/xlsx"
)

func spikeCreds(t *testing.T) service.MigrationConfig {
	t.Helper()
	data, err := os.ReadFile(gopath.Join("..", "..", ".env"))
	if err != nil {
		t.Skipf("no .env for spike: %v", err)
	}
	env := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			env[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	cfg := service.MigrationConfig{
		OldSiteBaseURL: env["OLD_SITE_BASE_URL"], OldSiteUsername: env["OLD_SITE_USERNAME"],
		OldSitePassword: env["OLD_SITE_PASSWORD"], HarvestWorkers: 1, HarvestRPS: 10,
		MediaWorkers: 1, CacheTTLHours: 24,
	}
	if cfg.OldSiteBaseURL == "" || cfg.OldSiteUsername == "" || cfg.OldSitePassword == "" {
		t.Skip("OLD_SITE_* incomplete in .env; spike cannot run")
	}
	return cfg
}

func spikeDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"02/01/2006 15:04:05", "02/01/2006 15:04", "02/01/2006", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t, true
		}
	}
	return xlsx.ParseDateCell(s)
}

func TestLegacySpikePhase0(t *testing.T) {
	if os.Getenv("LEGACY_SPIKE") != "1" {
		t.Skip("LEGACY_SPIKE != 1 (spike touches the real legacy site)")
	}
	cfg := spikeCreds(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	c, err := newLegacyClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	if err := c.login(ctx); err != nil {
		t.Fatalf("spike login: %v", err)
	}
	t.Logf("SPIKE login_ms=%d", time.Since(t0).Milliseconds())
	if err := c.resolveSessionUserID(ctx); err != nil {
		t.Fatalf("spike resolve: %v", err)
	}

	// ---- A. length-5000 acceptance per endpoint (sequential, rps=10) ----
	var studentGUIDs []string
	for _, name := range legacySpecOrder {
		ep := legacySpecs[name]
		start := time.Now()
		body, status, err := c.fetchPageRaw(ctx, ep, c.extraFor(ep), 1, 0, 5000)
		ms := time.Since(start).Milliseconds()
		if err != nil {
			t.Logf("SPIKE len5000 endpoint=%s status=%d err=%v ms=%d", name, status, err, ms)
			continue
		}
		var page pageResponse
		if jerr := json.Unmarshal(body, &page); jerr != nil {
			t.Logf("SPIKE len5000 endpoint=%s decode_err=%v ms=%d", name, jerr, ms)
			continue
		}
		t.Logf("SPIKE len5000 endpoint=%s recordsTotal=%d returned=%d ms=%d honors5000=%v", name, page.RecordsTotal, len(page.Data), ms, len(page.Data) >= page.RecordsTotal || page.RecordsTotal <= 5000)
		if name == "students" {
			for _, raw := range page.Data {
				var row map[string]any
				if json.Unmarshal(raw, &row) == nil {
					if g := strAny(row["StudentGuid"]); g != "" {
						studentGUIDs = append(studentGUIDs, g)
					}
				}
			}
		}
	}
	if len(studentGUIDs) == 0 {
		t.Fatalf("spike: no student guids from probe")
	}

	// Detail response headers (ETag/Last-Modified?) on one student page,
	// via the client's own http.Client so the session cookie rides along.
	{
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/admin/UserGroup/Edit/"+studentGUIDs[0], nil)
		req.Header.Set("User-Agent", legacyUserAgent)
		resp, herr := c.http.Do(req)
		if herr != nil {
			t.Logf("SPIKE detail_headers err=%v", herr)
		} else {
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			t.Logf("SPIKE detail_headers status=%d etag=%q last_modified=%q cache_control=%q content_type=%q",
				resp.StatusCode, resp.Header.Get("ETag"), resp.Header.Get("Last-Modified"), resp.Header.Get("Cache-Control"), resp.Header.Get("Content-Type"))
		}
	}

	// ---- B. ExportMovement full: timing + row stats ----------------------
	exportAndDownload := func(startDate, endDate string) (rows [][]string, postMs, dlMs int64, dlBytes int, err error) {
		form := url.Values{
			"Column": {"Date"}, "Sorting": {"asc"},
			"UserID": {""}, "CouseID": {""}, "CampaignID": {""}, "Adjust": {""},
			"StartDate": {startDate}, "EndDate": {endDate},
		}
		s := time.Now()
		body, status, perr := c.doPost(ctx, "/admin/Point/ExportMovement", form.Encode())
		postMs = time.Since(s).Milliseconds()
		if perr != nil || status != 200 || strings.TrimSpace(string(body)) != "true" {
			return nil, postMs, 0, 0, fmt.Errorf("ExportMovement status=%d body=%q err=%v", status, strings.TrimSpace(string(body)), perr)
		}
		s = time.Now()
		data, status2, perr2 := c.doGet(ctx, "/admin/Point/DownloadTransaction")
		dlMs = time.Since(s).Milliseconds()
		dlBytes = len(data)
		if perr2 != nil || status2 != 200 {
			return nil, postMs, dlMs, dlBytes, fmt.Errorf("DownloadTransaction status=%d err=%v", status2, perr2)
		}
		rows, perr3 := readMovementsRows(data)
		if perr3 != nil {
			return nil, postMs, dlMs, dlBytes, fmt.Errorf("xlsx parse: %w", perr3)
		}
		return rows, postMs, dlMs, dlBytes, nil
	}
	fullRows, postMs, dlMs, dlBytes, err := exportAndDownload("", "")
	if err != nil {
		t.Fatalf("spike full export: %v", err)
	}
	fullData := fullRows[1:]
	dupKeys := map[string]int{}
	var minD, maxD time.Time
	parsedDates := 0
	for i, r := range fullData {
		if len(r) == 0 {
			continue
		}
		if d, ok := spikeDate(r[0]); ok {
			parsedDates++
			if i == 0 || d.Before(minD) {
				minD = d
			}
			if d.After(maxD) {
				maxD = d
			}
		}
		key := strings.Join(r, "\x00")
		dupKeys[key]++
	}
	dupTuples := 0
	for _, n := range dupKeys {
		if n > 1 {
			dupTuples++
		}
	}
	t.Logf("SPIKE movements_full rows=%d bytes=%d post_ms=%d download_ms=%d dates_parsed=%d min=%s max=%s duplicate_tuples=%d",
		len(fullData), dlBytes, postMs, dlMs, parsedDates, minD.Format("2006-01-02"), maxD.Format("2006-01-02"), dupTuples)

	// ---- C. Concurrency RTT on student detail GETs -----------------------
	// Raw doGet per task (no retry masking), fixed 32 tasks per level.
	c.limiter = newRateLimiter(1000)
	const tasksN = 32
	for _, workers := range []int{1, 2, 4, 8, 16, 32} {
		var inFlight, maxFlight atomic.Int64
		var mu sync.Mutex
		var durations []time.Duration
		statusCounts := map[int]int{}
		errCount := 0
		jobs := make(chan int)
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					cur := inFlight.Add(1)
					for {
						m := maxFlight.Load()
						if cur <= m || maxFlight.CompareAndSwap(m, cur) {
							break
						}
					}
					s := time.Now()
					guid := studentGUIDs[i%len(studentGUIDs)]
					_, status, err := c.doGet(ctx, "/admin/UserGroup/Edit/"+guid)
					dur := time.Since(s)
					inFlight.Add(-1)
					mu.Lock()
					durations = append(durations, dur)
					statusCounts[status]++
					if err != nil {
						errCount++
					}
					mu.Unlock()
				}
			}()
		}
		wallStart := time.Now()
		for i := 0; i < tasksN; i++ {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
		wall := time.Since(wallStart)
		sort.Slice(durations, func(a, b int) bool { return durations[a] < durations[b] })
		var sum int64
		for _, d := range durations {
			sum += int64(d)
		}
		avg := time.Duration(0)
		p50 := time.Duration(0)
		p95 := time.Duration(0)
		if len(durations) > 0 {
			avg = time.Duration(sum / int64(len(durations)))
			p50 = durations[len(durations)/2]
			p95 = durations[int(float64(len(durations))*0.95)]
		}
		t.Logf("SPIKE rtt workers=%d tasks=%d wall_ms=%d throughput=%.1f/s avg_ms=%d p50_ms=%d p95_ms=%d max_inflight=%d err=%d statuses=%v",
			workers, tasksN, wall.Milliseconds(), float64(tasksN)/wall.Seconds(), avg.Milliseconds(), p50.Milliseconds(), p95.Milliseconds(), maxFlight.Load(), errCount, statusCounts)
		if statusCounts[429] > 0 || errCount > 2 {
			t.Logf("SPIKE stop escalation: 429/errors at workers=%d", workers)
			break
		}
	}

	// ---- D. Date-windowed export semantics (Jan 2026) --------------------
	winRows, wPostMs, wDlMs, wBytes, err := exportAndDownload("01/01/2026", "31/01/2026")
	if err != nil {
		t.Logf("SPIKE movements_window_jan2026 ERROR %v", err)
	} else {
		winData := winRows[1:]
		start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		endExcl := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
		before, after, onStart, onEnd := 0, 0, 0, 0
		winKeys := map[string]int{}
		for _, r := range winData {
			if len(r) == 0 {
				continue
			}
			winKeys[strings.Join(r, "\x00")]++
			if d, ok := spikeDate(r[0]); ok {
				if d.Before(start) {
					before++
				}
				if !d.Before(endExcl) {
					after++
				}
				if d.Format("2006-01-02") == "2026-01-01" {
					onStart++
				}
				if d.Format("2006-01-02") == "2026-01-31" {
					onEnd++
				}
			}
		}
		// Multiset compare vs full filtered to the window.
		fullWinKeys := map[string]int{}
		for _, r := range fullData {
			if len(r) == 0 {
				continue
			}
			if d, ok := spikeDate(r[0]); ok && !d.Before(start) && d.Before(endExcl) {
				fullWinKeys[strings.Join(r, "\x00")]++
			}
		}
		mismatch := 0
		for k, n := range winKeys {
			if fullWinKeys[k] != n {
				mismatch++
			}
		}
		for k := range fullWinKeys {
			if _, ok := winKeys[k]; !ok {
				mismatch++
			}
		}
		t.Logf("SPIKE movements_window_jan2026 rows=%d bytes=%d post_ms=%d download_ms=%d before_window=%d after_window=%d on_start_day=%d on_end_day=%d multiset_mismatch_keys=%d",
			len(winData), wBytes, wPostMs, wDlMs, before, after, onStart, onEnd, mismatch)
	}
	t.Logf("SPIKE DONE total_requests=%d retries=%d", c.stats.requests.Load(), c.stats.retries.Load())
}
