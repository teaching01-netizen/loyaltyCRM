package legacy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	gopath "path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/warwick/checkin/internal/service"
)

// Doc 10 phase 4: fake content host — png ok at .png, all-404 miss,
// html non-image, and a pre-seeded ok cache entry that must not be
// probed over HTTP at all.
func TestFastHarvestMediaFakeHost(t *testing.T) {
	idPNG := "11111111-1111-4111-8111-111111111111"
	idMiss := "22222222-2222-4222-8222-222222222222"
	idHTML := "33333333-3333-4333-8333-333333333333"
	idCached := "44444444-4444-4444-8444-444444444444"
	pngBytes := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 1, 2, 3}

	var mu sync.Mutex
	requests := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests[r.URL.Path]++
		mu.Unlock()
		switch {
		case r.URL.Path == "/Images/"+idPNG+".png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngBytes)
		case r.URL.Path == "/Images/"+idHTML:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html>not an image</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	lake := t.TempDir()
	writeDetail(t, lake, "students", "g1", map[string]any{
		"fields": map[string]any{"IMAGE_FILE_ID": []any{field(idPNG, false)}},
		"images": []any{"/Images/" + idCached + ".jpg"},
	})
	writeDetail(t, lake, "courses", "9", map[string]any{
		"fields": map[string]any{"IMAGE_ID": []any{field(idMiss, false)}},
	})
	writeDetail(t, lake, "rewards", "7", map[string]any{
		"fields": map[string]any{"IMAGE_FILE_ID": []any{field(idHTML, false)}},
	})
	writeListPage(t, lake, "rewards", []map[string]any{})

	cacheDir := t.TempDir()
	cacheMedia := gopath.Join(cacheDir, "media")
	if err := os.MkdirAll(cacheMedia, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gopath.Join(cacheMedia, idCached+".bin"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	seed, _ := json.Marshal(mediaManifestEntry{ID: idCached, Status: "ok", ContentType: "image/png", Bytes: len(pngBytes)})
	if err := os.WriteFile(gopath.Join(cacheMedia, "manifest.jsonl"), append(seed, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := service.MigrationConfig{
		OldSiteBaseURL: srv.URL, OldSiteUsername: "a@test.local", OldSitePassword: "x",
		HarvestRPS: 1000, MediaWorkers: 4, MediaBaseURL: srv.URL + "/Images/",
	}
	c, err := newLegacyClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.harvestMedia(context.Background(), lake, cacheDir, nil); err != nil {
		t.Fatal(err)
	}

	manifestData, err := os.ReadFile(gopath.Join(lake, "media", "manifest.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]mediaManifestEntry{}
	for _, line := range strings.Split(string(manifestData), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var e mediaManifestEntry
		if jerr := json.Unmarshal([]byte(line), &e); jerr != nil {
			t.Fatalf("manifest line %q: %v", line, jerr)
		}
		byID[e.ID] = e
	}
	if byID[idPNG].Status != "ok" || byID[idPNG].ContentType != "image/png" {
		t.Fatalf("png entry = %+v, want ok image/png", byID[idPNG])
	}
	if byID[idMiss].Status != "not-found" {
		t.Fatalf("miss entry = %+v, want not-found", byID[idMiss])
	}
	if byID[idHTML].Status != "non-image" {
		t.Fatalf("html entry = %+v, want non-image", byID[idHTML])
	}
	if byID[idCached].Status != "ok" {
		t.Fatalf("cached entry = %+v, want ok (reused)", byID[idCached])
	}
	for _, id := range []string{idPNG, idCached} {
		if _, serr := os.Stat(gopath.Join(lake, "media", id+".bin")); serr != nil {
			t.Fatalf("job lake media %s missing: %v", id, serr)
		}
	}
	mu.Lock()
	cachedProbe := 0
	for p, n := range requests {
		if strings.Contains(p, idCached) {
			cachedProbe += n
		}
	}
	mu.Unlock()
	if cachedProbe != 0 {
		t.Fatalf("cached id probed %d times over HTTP, want 0", cachedProbe)
	}
	if got := c.stats.mediaCacheHits.Load(); got != 1 {
		t.Fatalf("media cache hits = %d, want 1", got)
	}
	if got := c.stats.mediaFetched.Load(); got != 1 {
		t.Fatalf("media fetched = %d, want 1 (png only)", got)
	}
	fmt.Println("media fake-host ok")
}
