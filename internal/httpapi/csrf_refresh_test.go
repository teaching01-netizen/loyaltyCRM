package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/errs"
)

// Regression: the student door shares the "csrf" cookie name and overwrites
// it with a student token. Staff mutations then 403 forever (even after a
// reload, which never rewrote the cookie). requireSession now refreshes the
// cookie from the DB session token on every authenticated request, so a
// plain GET heals it and the next POST passes requireCSRF.
//
// Fake split: fakeAuth returns a canned user+csrf for a canned session id;
// the real password/session behaviour is service-tested, and permission
// strings remain covered by routes_test.go. What stays asserted here is
// the wiring: Authenticate's csrf is re-issued on every response, and a
// mutation echoing it passes requireCSRF to reach the handler (the
// migration fake's 503, not a 403).
func TestStaffCSRFCookieRefreshesFromSession(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Bangkok")
	cfg := &config.Config{Env: "dev", BangkokLocation: loc}
	const (
		sid  = "fake-session-id"
		csrf = "session-csrf-token"
	)
	srv := &Server{
		Config: cfg,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Auth: &fakeAuth{bySession: map[string]fakeAuthResult{
			sid: {user: fakeAdminUser(), csrf: csrf, stored: sid},
		}},
		Migration: &fakeMigration{fullSyncErr: errs.ServiceUnavailable("Full sync is not configured on this server (FULL_SYNC_TARGET_DATABASE_URL is unset).")},
		Started:   time.Now(),
	}
	router := srv.Router()

	// Authenticated GET carrying a stale (student-door) csrf cookie.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sid})
	req.AddCookie(&http.Cookie{Name: csrfCookie, Value: "stale-student-token"})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /auth/me: got %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	refreshed := ""
	for _, c := range rec.Result().Cookies() {
		if c.Name == csrfCookie {
			refreshed = c.Value
		}
	}
	if refreshed != csrf {
		t.Fatalf("refreshed csrf cookie = %q, want session token %q", refreshed, csrf)
	}
	// And a mutation echoing the refreshed cookie now passes requireCSRF
	// (the full-sync gate POST reaches the handler and answers
	// 503-unconfigured rather than 403-CSRF).
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/migration/full-sync", nil)
	req2.AddCookie(&http.Cookie{Name: sessionCookie, Value: sid})
	req2.AddCookie(&http.Cookie{Name: csrfCookie, Value: refreshed})
	req2.Header.Set("X-CSRF-Token", refreshed)
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code == http.StatusForbidden {
		t.Fatalf("POST with refreshed cookie: got 403, want handler reached (body %s)", rec2.Body.String())
	}
	if rec2.Code != http.StatusServiceUnavailable {
		t.Fatalf("POST with refreshed cookie: got %d, want 503 from handler (body %s)", rec2.Code, rec2.Body.String())
	}
}
