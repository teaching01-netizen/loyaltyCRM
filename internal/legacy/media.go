package legacy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	neturl "net/url"
	"os"
	gopath "path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Parallel media harvest (doc 10 phase 4): a Go port of
// scripts/harvest_media.py. Referenced image ids are collected from the
// job lake's detail records (students IMAGE_FILE_ID, courses IMAGE_ID /
// IMAGE_FILE_ID, rewards IMAGE_FILE_ID + list RewardImage, any detail
// images[] URL), probed against the content host in the Python order
// (no-ext, jpg, jpeg, png, gif, webp), and written to the shared cache
// lake (media/{id}.bin + manifest.jsonl) before being linked into the
// job lake, so transform/load see the exact Python lake shapes.
// Ok-manifest entries are reused with no HTTP (FR-2/FR-5).

var mediaUUIDRe = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

var mediaExts = []string{"", ".jpg", ".jpeg", ".png", ".gif", ".webp"}

type mediaManifestEntry struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	URL         string `json:"url,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	Bytes       int    `json:"bytes,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
	Source      string `json:"source,omitempty"`
	FetchedAt   string `json:"fetched_at,omitempty"`
}

// collectMediaIDs mirrors harvest_media.py collect_ids over a job lake.
func collectMediaIDs(lakeDir string) (map[string]string, error) {
	ids := map[string]string{}
	add := func(id, src string) {
		id = strings.TrimSpace(id)
		if id != "" && mediaUUIDRe.MatchString(id) && len(id) == 36 {
			ids[strings.ToLower(id)] = src
		}
	}
	scanDetails := func(entity string, fields []string) error {
		files, err := gopath.Glob(gopath.Join(lakeDir, "details", entity, "*.json"))
		if err != nil {
			return err
		}
		for _, f := range files {
			data, err := readFileBytes(f)
			if err != nil {
				return err
			}
			var rec struct {
				Fields map[string][]struct {
					Value *string `json:"value"`
				} `json:"fields"`
				Images []string `json:"images"`
			}
			if json.Unmarshal(data, &rec) != nil {
				continue
			}
			lower := map[string][]struct {
				Value *string `json:"value"`
			}{}
			for k, v := range rec.Fields {
				lower[strings.ToLower(k)] = v
			}
			for _, fld := range fields {
				for _, e := range lower[strings.ToLower(fld)] {
					if e.Value != nil {
						add(*e.Value, entity+" detail "+fld)
					}
				}
			}
			for _, u := range rec.Images {
				if m := mediaUUIDRe.FindString(u); m != "" {
					add(m, entity+" detail img")
				}
			}
		}
		return nil
	}
	if err := scanDetails("students", []string{"IMAGE_FILE_ID"}); err != nil {
		return nil, err
	}
	if err := scanDetails("courses", []string{"IMAGE_ID", "IMAGE_FILE_ID"}); err != nil {
		return nil, err
	}
	if err := scanDetails("rewards", []string{"IMAGE_FILE_ID"}); err != nil {
		return nil, err
	}
	rewardRows, err := readLakeListRows(lakeDir, "rewards")
	if err != nil {
		return nil, err
	}
	for _, r := range rewardRows {
		v := strAny(r["RewardImage"])
		if m := mediaUUIDRe.FindString(v); m != "" {
			add(m, "rewards list RewardImage")
		} else if strings.TrimSpace(v) != "" {
			// Raw (non-uuid) values were probed verbatim by the Python;
			// keep them only if they look like a bare id token.
			if v == strings.TrimSpace(v) && !strings.Contains(v, " ") {
				add(v, "rewards list RewardImage(raw)")
			}
		}
	}
	return ids, nil
}

func sniffLegacyImage(data []byte, contentType string) bool {
	if strings.HasPrefix(contentType, "image/") {
		return true
	}
	if len(data) >= 2 && data[0] == 0xff && data[1] == 0xd8 {
		return true
	}
	if len(data) >= 4 && data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G' {
		return true
	}
	if len(data) >= 4 && string(data[:4]) == "GIF8" {
		return true
	}
	return false
}

type mediaHarvester struct {
	base       string
	client     *http.Client
	limiter    *rateLimiter
	stats      *harvestStats
	manifestMu *sync.Mutex
	now        func() time.Time
}

// probe fetches one id probing extensions in Python order. A 404 moves
// to the next extension; 429/5xx retry the same URL with backoff.
func (h *mediaHarvester) probe(ctx context.Context, id string) (data []byte, url string, contentType string, found bool, err error) {
	// SEC-010: legacy-supplied ids never enter a URL unvalidated — a
	// traversal-shaped id is refused before any request is made.
	if !mediaIDPattern.MatchString(id) {
		return nil, "", "", false, fmt.Errorf("media probe: invalid media id %q", id)
	}
	for _, ext := range mediaExts {
		u := strings.TrimRight(h.base, "/") + "/" + neturl.PathEscape(id+ext)
		for attempt := 0; attempt < 3; attempt++ {
			if lerr := h.limiter.wait(ctx); lerr != nil {
				return nil, "", "", false, lerr
			}
			h.stats.requests.Add(1)
			req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
			if rerr != nil {
				return nil, "", "", false, rerr
			}
			req.Header.Set("User-Agent", legacyUserAgent)
			resp, herr := h.client.Do(req)
			if herr != nil {
				if attempt == 2 {
					return nil, "", "", false, herr
				}
				if berr := backoffSleep(ctx, attempt, h.stats); berr != nil {
					return nil, "", "", false, berr
				}
				continue
			}
			b, rerr2 := ReadBounded(resp.Body, maxLegacyMediaBytes)
			resp.Body.Close()
			if rerr2 != nil {
				return nil, "", "", false, rerr2
			}
			if resp.StatusCode == http.StatusNotFound {
				break // next extension
			}
			if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
				if attempt == 2 {
					break
				}
				if berr := backoffSleep(ctx, attempt, h.stats); berr != nil {
					return nil, "", "", false, berr
				}
				continue
			}
			if resp.StatusCode != http.StatusOK {
				break
			}
			return b, u, resp.Header.Get("Content-Type"), true, nil
		}
	}
	return nil, "", "", false, nil
}

// harvestMedia downloads every referenced media id not already ok in
// the cache, links hits into the job lake, and writes the job-lake
// manifest.jsonl in the Python shapes LoadMediaDir consumes.
func (c *legacyClient) harvestMedia(ctx context.Context, lakeDir string, cacheDir string, progress func(string)) error {
	ids, err := collectMediaIDs(lakeDir)
	if err != nil {
		return err
	}
	cacheMediaDir := gopath.Join(cacheDir, "media")
	if err := mkdirAll0700(cacheMediaDir); err != nil {
		return err
	}
	jobMediaDir := gopath.Join(lakeDir, "media")
	if err := mkdirAll0700(jobMediaDir); err != nil {
		return err
	}
	// Existing ok entries (cache manifest): id -> entry. Reuse = no HTTP.
	okEntries := map[string]mediaManifestEntry{}
	if data, rerr := readFileBytes(gopath.Join(cacheMediaDir, "manifest.jsonl")); rerr == nil {
		for _, line := range strings.Split(string(data), "\n") {
			var e mediaManifestEntry
			if json.Unmarshal([]byte(line), &e) == nil && e.Status == "ok" && e.ID != "" {
				okEntries[strings.ToLower(e.ID)] = e
			}
		}
	}
	sortedIDs := make([]string, 0, len(ids))
	for id := range ids {
		sortedIDs = append(sortedIDs, id)
	}
	sort.Strings(sortedIDs)

	h := &mediaHarvester{
		base:       c.cfgMediaBase(),
		client:     c.http,
		limiter:    newRateLimiter(c.mediaRPS()),
		stats:      c.stats,
		manifestMu: &sync.Mutex{},
		now:        c.now,
	}
	if c.owner != nil {
		h.manifestMu = &c.owner.mediaManifestMu
	}
	type result struct {
		id    string
		entry mediaManifestEntry
	}
	results := make(chan result, 64)
	var wg sync.WaitGroup
	var errMu sync.Mutex
	var firstErr error
	jobs := make(chan string)
	workers := c.mediaWorkers
	if workers < 1 {
		workers = defaultMediaWorkers
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				res, ferr := h.fetchOne(ctx, id, ids[id], cacheMediaDir, okEntries)
				if ferr != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = ferr
					}
					errMu.Unlock()
					return
				}
				results <- res
			}
		}()
	}
	go func() {
		for _, id := range sortedIDs {
			jobs <- id
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	jobManifest, err := os.Create(gopath.Join(jobMediaDir, "manifest.jsonl.tmp"))
	if err != nil {
		return err
	}
	defer jobManifest.Close()
	defer os.Remove(gopath.Join(jobMediaDir, "manifest.jsonl.tmp"))
	enc := json.NewEncoder(jobManifest)
	for r := range results {
		if r.entry.Status == "ok" {
			src := gopath.Join(cacheMediaDir, strings.ToLower(r.id)+".bin")
			dst := gopath.Join(jobMediaDir, strings.ToLower(r.id)+".bin")
			if lerr := materialize(src, dst); lerr != nil {
				return lerr
			}
		}
		if werr := enc.Encode(r.entry); werr != nil {
			return werr
		}
		if progress != nil {
			progress("harvesting media")
		}
	}
	if firstErr != nil {
		return firstErr
	}
	if err := jobManifest.Close(); err != nil {
		return err
	}
	return os.Rename(gopath.Join(jobMediaDir, "manifest.jsonl.tmp"), gopath.Join(jobMediaDir, "manifest.jsonl"))
}

func (h *mediaHarvester) fetchOne(ctx context.Context, id, src, cacheMediaDir string, okEntries map[string]mediaManifestEntry) (struct {
	id    string
	entry mediaManifestEntry
}, error) {
	type res = struct {
		id    string
		entry mediaManifestEntry
	}
	if e, ok := okEntries[strings.ToLower(id)]; ok {
		if _, serr := os.Stat(gopath.Join(cacheMediaDir, strings.ToLower(id)+".bin")); serr == nil {
			h.stats.mediaCacheHits.Add(1)
			e.Source = src
			return res{id: id, entry: e}, nil
		}
	}
	data, url, ctype, found, err := h.probe(ctx, id)
	if err != nil {
		return res{}, err
	}
	if !found {
		return res{id: id, entry: mediaManifestEntry{ID: id, Status: "not-found", Source: src}}, nil
	}
	if !sniffLegacyImage(data, ctype) {
		return res{id: id, entry: mediaManifestEntry{ID: id, Status: "non-image", ContentType: ctype, URL: url, Bytes: len(data), Source: src}}, nil
	}
	dest := gopath.Join(cacheMediaDir, strings.ToLower(id)+".bin")
	if err := writeFileAtomic(dest, data); err != nil {
		return res{}, err
	}
	// Append to the cache manifest under the harvester mutex (the
	// owning Legacy's mediaManifestMu when the client came from one):
	// fetchOne runs in workers, so appends are serialized there.
	if err := h.appendMediaCacheManifest(cacheMediaDir, mediaManifestEntry{
		ID: id, Status: "ok", URL: url, ContentType: ctype, Bytes: len(data),
		SHA256: sha256Hex(data), Source: src, FetchedAt: h.now().UTC().Format(time.RFC3339),
	}); err != nil {
		return res{}, err
	}
	h.stats.mediaFetched.Add(1)
	return res{id: id, entry: mediaManifestEntry{
		ID: id, Status: "ok", URL: url, ContentType: ctype, Bytes: len(data),
		SHA256: sha256Hex(data), Source: src, FetchedAt: h.now().UTC().Format(time.RFC3339),
	}}, nil
}

func (h *mediaHarvester) appendMediaCacheManifest(cacheMediaDir string, e mediaManifestEntry) error {
	h.manifestMu.Lock()
	defer h.manifestMu.Unlock()
	f, err := os.OpenFile(gopath.Join(cacheMediaDir, "manifest.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(e)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
