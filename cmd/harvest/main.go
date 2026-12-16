// Command harvest pulls read-only data from the old Warwick site (ASP.NET MVC
// behind Cloudflare) into an immutable raw lake on disk. It replays the
// site's own DataTables server-side POST endpoints (/admin/api/*Search) and
// the point-movement export; it never calls any mutating endpoint
// (Delete/ChangeStatus/AddStudent/...).
//
// Credentials come from .env (OLD_SITE_*), parsed directly (no dependency:
// this tool must run anywhere the lake must be reproduced). The lake
// (default ./harvest-lake) holds student and staff PII: it is gitignored
// and must be treated as sensitive.
//
// Usage:
//
//	harvest -endpoint students            # full paginated harvest
//	harvest -endpoint students -probe     # length=1, print recordsTotal only
//	harvest -endpoint all                 # every list endpoint + movements
//	harvest -endpoint movements           # bulk movement export (xlsx) only
package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/warwick/checkin/internal/cmdutil"
	"github.com/warwick/checkin/internal/legacy"
)

const userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/156.0.0.0 Safari/537.36"

// endpoint is one DataTables server-side list on the old site. Columns are
// the data names in DOM order, captured from the page's inline DataTable
// config; the server 500s without an exact columns[] model, so these are
// part of the contract, not decoration. Extra holds the custom filters the
// page adds in its ajax data function.
type endpoint struct {
	name    string
	path    string
	columns []string
	extra   map[string]string
	// orderColumn is the DataTables index to sort by. Redemptions orders
	// by column 1: column 0 is the checkbox (data null) and sorting by it
	// 500s server-side ("An error has occurred.").
	orderColumn int
}

// specs holds every list endpoint verified against the live site. Expected
// recordsTotal at first capture (2026-12-11): students 2696, courses 702
// (wide date range; the UI default window 01/01/2026-31/12/2026 shows 205),
// campaigns 216, balances 2696, rewards 44, redemptions 4296, staff 86,
// roles 3, attendanceCourses 53. Movements (28541) come via export below.
var specs = map[string]endpoint{
	"students": {
		name: "students", path: "/admin/api/UserGroupSearch",
		columns: []string{"StudentID", "FullName", "School", "MobilePhone", "ParentPhone", "", "TerminateStatus", "ExpireDateStr", ""},
		extra:   map[string]string{"keyword": "", "IsActive": ""},
	},
	"courses": {
		name: "courses", path: "/admin/api/SearchCourseIndex",
		columns: []string{"Name", "Cycle", "CycleStatus", "Teacher", "StatusInt", "", ""},
		// Wide range = all-time (702). Empty dates return 0 rows; the UI
		// defaults to the current calendar year, which would drop history.
		extra: map[string]string{"CouseID": "", "Status": "", "startDate": "01/01/2000", "endDate": "31/12/2099"},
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
		// UserID is injected at harvest time with the logged-in admin's own
		// GUID (resolved from the staff list by login email); empty or a
		// student's GUID returns HTTP 500 "An error has occurred."
		extra: map[string]string{"keyword": ""},
	},
}

type pageResponse struct {
	Data            []json.RawMessage `json:"data"`
	Draw            int               `json:"draw"`
	RecordsFiltered int               `json:"recordsFiltered"`
	RecordsTotal    int               `json:"recordsTotal"`
}

type manifestEntry struct {
	Endpoint     string    `json:"endpoint"`
	PageStart    int       `json:"page_start"`
	PageLength   int       `json:"page_length"`
	Rows         int       `json:"rows"`
	RecordsTotal int       `json:"records_total"`
	HTTPStatus   int       `json:"http_status"`
	Bytes        int       `json:"bytes"`
	SHA256       string    `json:"sha256"`
	File         string    `json:"file"`
	FetchedAt    time.Time `json:"fetched_at"`
}

type harvester struct {
	base          string
	user          string
	pass          string
	http          *http.Client
	delay         time.Duration
	sessionUserID string // logged-in admin GUID, for ClassAttendanceSearch
}

func newHarvester() (*harvester, error) {
	base, user, pass := cmdutil.LegacyEnv()
	if base == "" || user == "" || pass == "" {
		return nil, fmt.Errorf("OLD_SITE_BASE_URL/USERNAME/PASSWORD must be set (see .env.example)")
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &harvester{
		base: base, user: user, pass: pass,
		http: &http.Client{Timeout: 120 * time.Second, Jar: jar, CheckRedirect: legacy.SameHostRedirectPolicy},
	}, nil
}

// login replays the /admin/ form POST (email+password). Success is a
// redirect chain ending at /admin/Home; anything else is a failed login.
// The password is never logged.
func (h *harvester) login() error {
	form := url.Values{"email": {h.user}, "password": {h.pass}}
	req, err := http.NewRequest(http.MethodPost, h.base+"/admin/", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)
	resp, err := h.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Request.URL.Path, "/admin/Home") {
		return fmt.Errorf("login failed: status=%d final_path=%s", resp.StatusCode, resp.Request.URL.Path)
	}
	return nil
}

// resolveSessionUserID finds the logged-in account's own GUID in the staff
// list (keyword = login email). ClassAttendanceSearch 500s without it.
func (h *harvester) resolveSessionUserID() error {
	ep := specs["staff"]
	extra := map[string]string{"keyword": h.user}
	body, _, err := h.fetchPageRaw(ep, extra, 1, 0, 1)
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
			h.sessionUserID = id
			return nil
		}
	}
	return fmt.Errorf("resolve session user: no staff row for login email")
}

// pageBody builds the DataTables server-side request body for one page.
func pageBody(ep endpoint, extra map[string]string, draw, start, length int) string {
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

// looksLikeLoginOrError catches the old app's failure modes: an expired
// session renders the login form, and an unauthenticated hit crashes with
// the ASP.NET Runtime Error page. Either means: re-login and retry once.
func looksLikeLoginOrError(status int, body []byte) bool {
	if status != http.StatusOK {
		return true
	}
	s := string(body)
	return strings.Contains(s, "Runtime Error") || strings.Contains(s, "name=\"password\"")
}

func (h *harvester) doPost(path, body string) ([]byte, int, error) {
	req, err := http.NewRequest(http.MethodPost, h.base+path, strings.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", h.base+"/admin/")
	resp, err := h.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := legacy.ReadBounded(resp.Body, 64<<20)
	return b, resp.StatusCode, err
}

func (h *harvester) doGet(path string) ([]byte, int, error) {
	req, err := http.NewRequest(http.MethodGet, h.base+path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", h.base+"/admin/")
	resp, err := h.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := legacy.ReadBounded(resp.Body, 64<<20)
	return b, resp.StatusCode, err
}

// fetchPageRaw fetches one page with one re-login retry on failure.
func (h *harvester) fetchPageRaw(ep endpoint, extra map[string]string, draw, start, length int) ([]byte, int, error) {
	for attempt := 0; attempt < 2; attempt++ {
		if h.delay > 0 && attempt > 0 {
			time.Sleep(h.delay)
		} else if h.delay > 0 {
			time.Sleep(h.delay)
		}
		body, status, err := h.doPost(ep.path, pageBody(ep, extra, draw, start, length))
		if err != nil {
			return nil, status, err
		}
		if looksLikeLoginOrError(status, body) {
			if attempt == 0 {
				if lerr := h.login(); lerr != nil {
					return nil, status, fmt.Errorf("re-login: %w", lerr)
				}
				continue
			}
			return nil, status, fmt.Errorf("endpoint %s start=%d: status=%d body=%q (after re-login)", ep.name, start, status, strings.TrimSpace(string(body[:min(len(body), 200)])))
		}
		return body, status, nil
	}
	return nil, 0, fmt.Errorf("unreachable")
}

func (h *harvester) extraFor(ep endpoint) map[string]string {
	extra := make(map[string]string, len(ep.extra)+1)
	for k, v := range ep.extra {
		extra[k] = v
	}
	if ep.name == "attendanceCourses" && h.sessionUserID != "" {
		extra["UserID"] = h.sessionUserID
	}
	return extra
}

func writeManifest(dir string, entry manifestEntry) error {
	p := filepath.Join(dir, "manifest.jsonl")
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	line, _ := json.Marshal(entry)
	_, err = f.Write(append(line, '\n'))
	return err
}

func (h *harvester) harvest(ep endpoint, outDir string, length int) error {
	dir := filepath.Join(outDir, ep.name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	extra := h.extraFor(ep)
	draw, start, totalRows := 1, 0, 0
	for {
		body, status, err := h.fetchPageRaw(ep, extra, draw, start, length)
		if err != nil {
			return err
		}
		var page pageResponse
		if err := json.Unmarshal(body, &page); err != nil {
			return fmt.Errorf("endpoint %s start=%d: decode: %w", ep.name, start, err)
		}
		file := filepath.Join(dir, fmt.Sprintf("page-%06d.json", start))
		if err := os.WriteFile(file, body, 0o600); err != nil {
			return err
		}
		sum := sha256.Sum256(body)
		entry := manifestEntry{
			Endpoint: ep.name, PageStart: start, PageLength: length,
			Rows: len(page.Data), RecordsTotal: page.RecordsTotal,
			HTTPStatus: status, Bytes: len(body),
			SHA256: hex.EncodeToString(sum[:]), File: filepath.Base(file),
			FetchedAt: time.Now().UTC(),
		}
		if err := writeManifest(dir, entry); err != nil {
			return err
		}
		totalRows += len(page.Data)
		slog.Info("page", "endpoint", ep.name, "start", start, "rows", len(page.Data), "total", page.RecordsTotal)
		if len(page.Data) == 0 || totalRows >= page.RecordsTotal {
			break
		}
		start += len(page.Data)
		draw++
	}
	slog.Info("done", "endpoint", ep.name, "rows", totalRows, "records_total_reached", true)
	return nil
}

// countXLSXDataRows counts worksheet rows minus the header in an .xlsx
// (zip of XML). Only sheet1 is used by the old site's exporter.
func countXLSXDataRows(xlsx []byte) (int, error) {
	zr, err := zip.NewReader(bytes.NewReader(xlsx), int64(len(xlsx)))
	if err != nil {
		return 0, err
	}
	for _, f := range zr.File {
		if f.Name != "xl/worksheets/sheet1.xml" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return 0, err
		}
		defer rc.Close()
		data, err := legacy.ReadBounded(rc, 256<<20)
		if err != nil {
			return 0, err
		}
		n := bytes.Count(data, []byte("<row"))
		if n > 0 {
			return n - 1, nil // minus header
		}
		return 0, nil
	}
	return 0, fmt.Errorf("sheet1.xml not found")
}

// harvestMovements uses the site's own bulk export: POST ExportMovement
// (writes a server-side temp file, returns "true"), then GET the download.
// Paging SearchPointIndex instead would need ~115 pages and its date-only
// ordering duplicates rows at page boundaries (verified: 1 dup per 500).
func (h *harvester) harvestMovements(outDir string) error {
	dir := filepath.Join(outDir, "movements")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	form := url.Values{
		"Column": {"Date"}, "Sorting": {"asc"},
		"UserID": {""}, "CouseID": {""}, "CampaignID": {""}, "Adjust": {""},
		"StartDate": {""}, "EndDate": {""},
	}
	body, status, err := h.doPost("/admin/Point/ExportMovement", form.Encode())
	if err != nil {
		return err
	}
	if status != http.StatusOK || strings.TrimSpace(string(body)) != "true" {
		return fmt.Errorf("ExportMovement: status=%d body=%q", status, strings.TrimSpace(string(body[:min(len(body), 200)])))
	}
	xlsx, status, err := h.doGet("/admin/Point/DownloadTransaction")
	if err != nil {
		return err
	}
	if status != http.StatusOK || len(xlsx) < 4 || string(xlsx[:2]) != "PK" {
		return fmt.Errorf("DownloadTransaction: status=%d bytes=%d (not an xlsx zip)", status, len(xlsx))
	}
	rows, err := countXLSXDataRows(xlsx)
	if err != nil {
		return fmt.Errorf("count xlsx rows: %w", err)
	}
	file := filepath.Join(dir, "movements.xlsx")
	if err := os.WriteFile(file, xlsx, 0o600); err != nil {
		return err
	}
	sum := sha256.Sum256(xlsx)
	entry := manifestEntry{
		Endpoint: "movements", PageStart: 0, PageLength: 0,
		Rows: rows, RecordsTotal: rows, HTTPStatus: status, Bytes: len(xlsx),
		SHA256: hex.EncodeToString(sum[:]), File: filepath.Base(file),
		FetchedAt: time.Now().UTC(),
	}
	if err := writeManifest(dir, entry); err != nil {
		return err
	}
	slog.Info("done movements", "rows", rows, "bytes", len(xlsx))
	return nil
}

func (h *harvester) probe(ep endpoint) error {
	body, _, err := h.fetchPageRaw(ep, h.extraFor(ep), 1, 0, 1)
	if err != nil {
		return err
	}
	var page pageResponse
	if err := json.Unmarshal(body, &page); err != nil {
		return err
	}
	slog.Info("probe", "endpoint", ep.name, "records_total", page.RecordsTotal)
	return nil
}

// loadDotEnv parses KEY=VALUE lines from path into the environment for keys
// not already set. Comments and blank lines are ignored; quotes are not
// interpreted (our .env values need none). Missing file is not an error —
// the OLD_SITE_* check in newHarvester reports what is actually missing.
func loadDotEnv(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if _, present := os.LookupEnv(k); !present {
			_ = os.Setenv(k, strings.TrimSpace(v))
		}
	}
}

func main() {
	if err := run(); err != nil {
		slog.Error("harvest failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	loadDotEnv(".env") // best-effort; real env vars win
	endpointFlag := flag.String("endpoint", "students", "spec name, 'movements', or 'all'")
	lengthFlag := flag.Int("length", 250, "DataTables page length")
	delayMS := flag.Int("delay-ms", 350, "minimum delay between requests")
	outDir := flag.String("out", "harvest-lake", "raw lake output directory")
	probeFlag := flag.Bool("probe", false, "fetch one length=1 page per endpoint and print recordsTotal only")
	flag.Parse()

	h, err := newHarvester()
	if err != nil {
		return err
	}
	h.delay = time.Duration(*delayMS) * time.Millisecond
	if err := h.login(); err != nil {
		return err
	}
	slog.Info("logged in")

	// ClassAttendanceSearch needs the logged-in admin's GUID; resolve lazily
	// only when that endpoint is in play (avoids a request on every run).
	needsSessionUser := *endpointFlag == "attendanceCourses" || *endpointFlag == "all"
	if needsSessionUser {
		if err := h.resolveSessionUserID(); err != nil {
			return err
		}
	}

	if *endpointFlag == "movements" {
		if *probeFlag {
			// Probe via the paged API total, without downloading the file.
			ep := endpoint{name: "movements", path: "/admin/api/SearchPointIndex",
				columns: []string{"Date", "StudentID", "Fullname", "Nickname", "Campaign", "Course", "Description", "Points", "Adjusted"}}
			extra := map[string]string{"UserID": "", "CouseID": "", "CampaignID": "", "Adjust": "", "StartDate": "", "EndDate": ""}
			body, _, err := h.fetchPageRaw(ep, extra, 1, 0, 1)
			if err != nil {
				return err
			}
			var page pageResponse
			if err := json.Unmarshal(body, &page); err != nil {
				return err
			}
			slog.Info("probe", "endpoint", "movements", "records_total", page.RecordsTotal, "via", "SearchPointIndex probe")
			return nil
		}
		if err := h.harvestMovements(*outDir); err != nil {
			return err
		}
		return nil
	}

	var eps []endpoint
	if *endpointFlag == "all" {
		for _, ep := range specs {
			eps = append(eps, ep)
		}
	} else {
		ep, ok := specs[*endpointFlag]
		if !ok {
			return fmt.Errorf("unknown endpoint %q (specs: students, courses, campaigns, balances, rewards, redemptions, staff, roles, attendanceCourses, movements, all)", *endpointFlag)
		}
		eps = []endpoint{ep}
	}

	for _, ep := range eps {
		if *probeFlag {
			if err := h.probe(ep); err != nil {
				return fmt.Errorf("probe %s: %w", ep.name, err)
			}
			continue
		}
		if err := h.harvest(ep, *outDir, *lengthFlag); err != nil {
			return err
		}
	}
	if *endpointFlag == "all" && !*probeFlag {
		if err := h.harvestMovements(*outDir); err != nil {
			return err
		}
	}
	return nil
}
