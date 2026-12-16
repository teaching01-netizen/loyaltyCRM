package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/warwick/checkin/internal/config"
)

// TestStaticServingNoDirectoryListing pins the behavior probed live in
// cycle 6 (V13.4.3): the embedded SPA server never lists directories and
// never serves source-tree paths - traversal-shaped requests fall back to
// the SPA index. If serveApp changes, this fails loudly instead of
// silently reintroducing a listing (the default http.FileServer behavior
// this handler exists to prevent).
func TestStaticServingNoDirectoryListing(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := (&Server{Config: &config.Config{}, Log: log}).Router()
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		return rec
	}

	// /assets/ is a directory: no listing, empty 404 (the handler answers a
	// missing-asset 404 before FileServer can list the directory).
	rec := get("/assets/")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("/assets/: got %d, want 404", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("/assets/: body = %q, want empty (no directory listing)", rec.Body.String())
	}

	// /assets redirects to the canonical trailing-slash form (which then
	// 404s empty above) - never a listing page.
	rec = get("/assets")
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("/assets: got %d, want 301", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "assets/" {
		t.Fatalf("/assets Location: got %q, want assets/", loc)
	}

	// Traversal and source-tree paths serve only the SPA index: 200 HTML
	// with the app root, never file contents.
	for _, p := range []string{"/../", "/%2e%2e/", "/.git/config", "/favicon.ico"} {
		rec = get(p)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: got %d, want 200 (SPA index fallback)", p, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "<div id=\"root\">") && !strings.Contains(body, "id=\"root\"") {
			t.Errorf("%s: response is not the SPA index: %.80q", p, body)
		}
		for _, leak := range []string{"repositoryformatversion", "index of", "<pre>"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s: response leaks %q", p, leak)
			}
		}
	}
}

func TestUnmatchedRoutesOmitPrivatePathFromLogs(t *testing.T) {
	var logs strings.Builder
	router := (&Server{Config: &config.Config{}, Log: slog.New(slog.NewTextHandler(&logs, nil))}).Router()
	for _, path := range []string{"/checkin/private-marker", "/api/unknown/private-marker"} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
	}
	if logs.Len() == 0 || strings.Contains(logs.String(), "private-marker") {
		t.Fatalf("unexpected request logs: %s", logs.String())
	}
}
