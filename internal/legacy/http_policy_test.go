package legacy

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// SEC-010: redirects stay on the original host (no https downgrade), bodies
// are bounded, and traversal-shaped media ids never reach the wire.
func TestSameHostRedirectPolicy(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "other")
	}))
	defer other.Close()
	home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cross":
			http.Redirect(w, r, other.URL+"/target", http.StatusFound)
		case "/same":
			http.Redirect(w, r, "/target", http.StatusFound)
		default:
			fmt.Fprint(w, "home")
		}
	}))
	defer home.Close()
	client := &http.Client{CheckRedirect: SameHostRedirectPolicy}

	resp, err := client.Get(home.URL + "/cross")
	if err == nil {
		resp.Body.Close()
		t.Fatalf("cross-host redirect followed: status=%d", resp.StatusCode)
	}
	if !strings.Contains(err.Error(), "refused") {
		t.Fatalf("cross-host error: %v, want refusal", err)
	}
	resp, err = client.Get(home.URL + "/same")
	if err != nil {
		t.Fatalf("same-host redirect: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("same-host status: %d", resp.StatusCode)
	}
}

func TestSameHostRedirectRefusesDowngrade(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "x") }))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Same host:port, downgraded scheme — the downgrade branch.
		http.Redirect(w, r, "http://"+r.Host+"/downgrade", http.StatusFound)
	}))
	defer secure.Close()
	client := secure.Client()
	client.CheckRedirect = SameHostRedirectPolicy
	resp, err := client.Get(secure.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("downgrade redirect followed: %d", resp.StatusCode)
	}
	if !strings.Contains(err.Error(), "downgrades") {
		t.Fatalf("downgrade error: %v", err)
	}
}

func TestReadBounded(t *testing.T) {
	if _, err := ReadBounded(strings.NewReader(strings.Repeat("a", 100)), 10); err == nil {
		t.Fatal("oversized body accepted")
	}
	b, err := ReadBounded(strings.NewReader(strings.Repeat("a", 10)), 10)
	if err != nil || len(b) != 10 {
		t.Fatalf("exact-cap body: len=%d err=%v", len(b), err)
	}
}

func TestMediaProbeRejectsTraversalIDs(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 'P', 'N', 'G', 1, 2, 3})
	}))
	defer srv.Close()
	h := &mediaHarvester{
		base:       srv.URL + "/Images/",
		client:     &http.Client{CheckRedirect: SameHostRedirectPolicy},
		limiter:    newRateLimiter(1000),
		stats:      &harvestStats{},
		manifestMu: &sync.Mutex{},
		now:        time.Now,
	}
	for _, bad := range []string{"../../secret", "..%2fsecret", "a/b", "a\\b", "", ".hidden"} {
		if _, _, _, found, err := h.probe(context.Background(), bad); err == nil || found {
			t.Errorf("probe %q: found=%v err=%v, want refusal", bad, found, err)
		}
	}
	if hits.Load() != 0 {
		t.Fatalf("traversal probes reached the server %d times", hits.Load())
	}
	// A well-formed id probes normally.
	data, _, _, found, err := h.probe(context.Background(), "abc-123_XYZ")
	if err != nil || !found || len(data) == 0 {
		t.Fatalf("valid probe: found=%v err=%v len=%d", found, err, len(data))
	}
}
