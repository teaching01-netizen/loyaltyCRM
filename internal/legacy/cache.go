package legacy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	gopath "path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Shared legacy cache lake (doc 10 FR-4, INV-H1/H2/H3): detail records and
// their list-row hashes persist under DATA_DIR/legacy-cache/ across jobs.
// One harvest job runs at a time (sync_jobs one-running index), so the
// manifest needs no cross-process lock. Writes are tmp+rename 0600; a
// torn entry is a miss, never trusted data.

type cacheEndpointEntry struct {
	RecordsTotal int       `json:"records_total"`
	RowsHash     string    `json:"rows_hash"`
	FetchedAt    time.Time `json:"fetched_at"`
}

type cacheDetailEntry struct {
	ListHash  string    `json:"list_hash"`
	SHA256    string    `json:"sha256"`
	FetchedAt time.Time `json:"fetched_at"`
}

type cacheMovementsEntry struct {
	SHA256    string    `json:"sha256"`
	FetchedAt time.Time `json:"fetched_at"`
	Rows      int       `json:"rows"`
}

type legacyCacheManifest struct {
	SchemaVersion int                           `json:"schema_version"`
	Endpoints     map[string]cacheEndpointEntry `json:"endpoints"`
	Details       map[string]cacheDetailEntry   `json:"details"`
	Movements     *cacheMovementsEntry          `json:"movements,omitempty"`
	UpdatedAt     time.Time                     `json:"updated_at"`
}

type legacyCache struct {
	dir string
	mu  sync.Mutex
	m   legacyCacheManifest
	now func() time.Time
	// log is set by job call sites after load; nil falls back to
	// slog.Default() via logger() (tests load the cache directly).
	log *slog.Logger
}

func (c *legacyCache) logger() *slog.Logger {
	if c.log != nil {
		return c.log
	}
	return slog.Default()
}

func cacheManifestPath(dir string) string { return gopath.Join(dir, "cache-manifest.json") }

func loadLegacyCache(dir string) (*legacyCache, error) {
	c := &legacyCache{dir: dir, now: time.Now, m: legacyCacheManifest{
		SchemaVersion: 1,
		Endpoints:     map[string]cacheEndpointEntry{},
		Details:       map[string]cacheDetailEntry{},
	}}
	if err := mkdirAll0700(dir); err != nil {
		return nil, err
	}
	data, err := readFileBytes(cacheManifestPath(dir))
	if err == nil {
		var m legacyCacheManifest
		if jerr := json.Unmarshal(data, &m); jerr == nil && m.SchemaVersion == 1 {
			if m.Endpoints == nil {
				m.Endpoints = map[string]cacheEndpointEntry{}
			}
			if m.Details == nil {
				m.Details = map[string]cacheDetailEntry{}
			}
			c.m = m
		}
		// An unparseable manifest is treated as empty: every entry becomes
		// a miss and is refetched (INV-H2), never an error path.
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	return c, nil
}

func (c *legacyCache) save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m.UpdatedAt = c.now().UTC()
	data, err := json.MarshalIndent(c.m, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(cacheManifestPath(c.dir), data)
}

// saveLocked persists without taking mu (caller holds it).
func (c *legacyCache) saveLocked() error {
	c.m.UpdatedAt = c.now().UTC()
	data, err := json.MarshalIndent(c.m, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(cacheManifestPath(c.dir), data)
}

func (c *legacyCache) detailFile(entity, key string) string {
	return gopath.Join(c.dir, "details", entity, key+".json")
}

func detailCacheKey(entity, key string) string { return entity + "/" + key }

// rowHash is the SHA-256 of a list row's canonical JSON (Go maps marshal
// with sorted keys). It is the changed-only probe unit (doc 10 §2).
func rowHash(row map[string]any) string {
	b, err := json.Marshal(row)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// endpointRowsHash hashes an endpoint's whole row set in key order.
func endpointRowsHash(rows []map[string]any, keyOf func(map[string]any) string) string {
	keys := make([]string, 0, len(rows))
	byKey := make(map[string]string, len(rows))
	for _, r := range rows {
		k := keyOf(r)
		keys = append(keys, k)
		byKey[k] = rowHash(r)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		fmt.Fprintf(h, "%s=%s\n", k, byKey[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// recordEndpoint caches one endpoint's totals + aggregate hash (the probe
// record of doc 10 §2; per-key hashes for details live in Details).
func (c *legacyCache) recordEndpoint(name string, total int, aggHash string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m.Endpoints[name] = cacheEndpointEntry{RecordsTotal: total, RowsHash: aggHash, FetchedAt: c.now().UTC()}
}

// lookupDetail returns the manifest entry for one detail, if any.
func (c *legacyCache) lookupDetail(entity, key string) (cacheDetailEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m.Details[detailCacheKey(entity, key)]
	return e, ok
}

// valid reports whether a cache hit may be trusted for listHash right now
// (INV-H1): entry exists, file bytes match the stored sha256 and parse as
// JSON, the stored listHash equals the current row hash, and (delta mode)
// the entry is younger than ttl. mode "full" forces a miss (FR-5).
func (c *legacyCache) valid(entity, key, listHash, mode string, ttl time.Duration) bool {
	if mode == "full" {
		return false
	}
	e, ok := c.lookupDetail(entity, key)
	if !ok || e.ListHash != listHash || listHash == "" {
		return false
	}
	if ttl > 0 && c.now().UTC().Sub(e.FetchedAt) > ttl {
		return false
	}
	data, err := readFileBytes(c.detailFile(entity, key))
	if err != nil {
		return false
	}
	if hashHex(data) != e.SHA256 {
		return false
	}
	var probe any
	return json.Unmarshal(data, &probe) == nil
}

// storeDetail writes one fetched detail record into the cache atomically
// and records its hashes, so a crash before the manifest rewrite is the
// only loss (the entry then reads as a miss next run).
func (c *legacyCache) storeDetail(entity, key, listHash string, data []byte) error {
	p := c.detailFile(entity, key)
	if err := mkdirAll0700(gopath.Dir(p)); err != nil {
		return err
	}
	if err := writeFileAtomic(p, data); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m.Details[detailCacheKey(entity, key)] = cacheDetailEntry{
		ListHash: listHash, SHA256: hashHex(data), FetchedAt: c.now().UTC(),
	}
	return nil
}

// evictDeleted removes cache entries whose keys vanished from the current
// lists, returning how many were evicted (deleted-key surfacing, doc 10 §5.1).
func (c *legacyCache) evictDeleted(current map[string]bool) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	evicted := 0
	for ck := range c.m.Details {
		if current[ck] {
			continue
		}
		parts := strings.SplitN(ck, "/", 2)
		if len(parts) == 2 {
			if err := os.Remove(c.detailFile(parts[0], parts[1])); err != nil && !errors.Is(err, os.ErrNotExist) {
				c.logger().Debug("legacy cache evict remove failed", "key", ck, "err", err)
			}
		}
		delete(c.m.Details, ck)
		evicted++
	}
	return evicted
}

// materialize links (hardlink first, copy fallback) a cached/file source
// into the job lake path, replacing any existing destination.
func materialize(src, dst string) error {
	if err := mkdirAll0700(gopath.Dir(dst)); err != nil {
		return err
	}
	if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Default().Debug("legacy cache materialize pre-remove failed", "dst", dst, "err", err)
	}
	if err := os.Link(src, dst); err == nil {
		return nil
	}
	data, err := readFileBytes(src)
	if err != nil {
		return err
	}
	return writeFileAtomic(dst, data)
}

// linkOrCopyToJobLake materializes one cache file into the job lake.
func (c *legacyCache) linkOrCopyToJobLake(entity, key, lakeDir string) error {
	return materialize(c.detailFile(entity, key), detailPath(lakeDir, entity, key))
}

// movementsFile is the cached full movements snapshot (doc 10 phase 6).
func (c *legacyCache) movementsFile() string {
	return gopath.Join(c.dir, "movements", "movements.xlsx")
}

func (c *legacyCache) lookupMovements() (cacheMovementsEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m.Movements == nil {
		return cacheMovementsEntry{}, false
	}
	return *c.m.Movements, true
}

// recordMovements stores a full-equivalent movements snapshot atomically
// and persists its manifest entry (hash verified on the next delta run).
func (c *legacyCache) recordMovements(data []byte, rows int) error {
	p := c.movementsFile()
	if err := mkdirAll0700(gopath.Dir(p)); err != nil {
		return err
	}
	if err := writeFileAtomic(p, data); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m.Movements = &cacheMovementsEntry{SHA256: hashHex(data), FetchedAt: c.now().UTC(), Rows: rows}
	return c.saveLocked()
}

// movementsCache returns the cached snapshot bytes iff the manifest entry
// exists and the file hash matches (else the delta path falls back full).
func (c *legacyCache) movementsCache() ([]byte, cacheMovementsEntry, bool) {
	ent, ok := c.lookupMovements()
	if !ok {
		return nil, ent, false
	}
	data, err := readFileBytes(c.movementsFile())
	if err != nil || hashHex(data) != ent.SHA256 {
		return nil, ent, false
	}
	return data, ent, true
}

// naturalKeyOf returns a list row's detail key for an endpoint name.
func naturalKeyOf(endpoint string, row map[string]any) string {
	switch endpoint {
	case "students":
		return strAny(row["StudentGuid"])
	case "staff":
		return strAny(row["ADMIN_ID"])
	case "rewards":
		return strAny(row["RewardID"])
	case "balances":
		return strAny(row["UserID"])
	default: // courses, campaigns, roles, attendanceCourses all key on ID
		return strAny(row["ID"])
	}
}
