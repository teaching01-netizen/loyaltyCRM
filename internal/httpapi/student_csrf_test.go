package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// Student mutations carry the same double-submit CSRF check as staff
// mutations: the session's derived token rides in the readable
// student_csrf cookie (distinct from the staff csrf cookie, so the two
// doors sharing a browser cannot clobber each other) and must be echoed
// in X-CSRF-Token.
//
// Fake split: fakeCapability derives the CSRF token with the real
// StudentCSRFToken/HashToken functions (as production Resolve does) for a
// canned student, and fakeLedgerWriter refuses the redeem with a 404.
// Session storage/renewal semantics stay service-tested; permission
// strings stay covered by routes_test.go. What stays asserted here is the
// middleware wiring: no header 403s and re-issues the student cookie, the
// derived header passes through to the handler.
func TestStudentMutationRequiresCSRFToken(t *testing.T) {
	token := "csrf-test-token-" + uuid.NewString()
	student := domain.Student{
		ID:          uuid.MustParse("33333333-3333-3333-3333-333333333333"),
		WCode:       "W123456",
		FirstNameEN: "CSRF",
		LastNameEN:  "Test",
		IsActive:    true,
	}
	srv := &Server{
		Config:     &config.Config{Env: "dev"},
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Capability: &fakeCapability{student: student, kind: store.SessionLogin},
		Ledger:     &fakeLedgerWriter{redeemErr: errs.NotFound("reward")},
		Started:    time.Now(),
	}
	router := srv.Router()

	do := func(csrf string, expected ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/student/redeem",
			strings.NewReader(`{"reward_id": 424242}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: studentCookie, Value: token})
		if len(expected) > 0 {
			req.Header.Set("X-Expected-Student", expected[0])
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// No header: refused at the middleware, and the response re-issues the
	// csrf cookie so the browser recovers on the next attempt.
	rec := do("")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("mutation without CSRF header: got status %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	wantCSRF := service.StudentCSRFToken(store.HashToken(token))
	found := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == studentCSRFCookie && c.Value == wantCSRF {
			found = true
		}
		if c.Name == csrfCookie {
			t.Fatalf("student response must never set the staff csrf cookie (got %v)", c)
		}
	}
	if !found {
		t.Fatalf("403 response did not re-issue the student_csrf cookie (cookies %v)", rec.Result().Cookies())
	}

	// With the derived header the request passes the middleware and reaches
	// the handler, which then refuses the unknown reward on its merits.
	if mismatch := do(wantCSRF, uuid.NewString()); mismatch.Code != http.StatusConflict {
		t.Fatalf("account switch returned %d", mismatch.Code)
	}
	rec = do(wantCSRF, student.ID.String())
	if rec.Code == http.StatusForbidden {
		t.Fatalf("mutation with CSRF header still forbidden: %s", rec.Body.String())
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("mutation with CSRF header: got status %d, want 404 from handler (body %s)", rec.Code, rec.Body.String())
	}
}

func TestScanSessionCannotReadHistoryOrSpend(t *testing.T) {
	srv := &Server{
		Config: &config.Config{Env: "dev"}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Capability: &fakeCapability{kind: store.SessionScan}, Started: time.Now(),
	}
	router := srv.Router()
	for _, test := range []struct{ method, path string }{
		{"GET", "/student/me"}, {"GET", "/student/bag"}, {"GET", "/student/courses/1"},
		{"POST", "/student/redeem"}, {"DELETE", "/student/redemptions/1"},
		{"POST", "/checkin/token/redeem"}, {"DELETE", "/checkin/token/redemptions/1"},
	} {
		req := httptest.NewRequest(test.method, "/api/v1"+test.path, nil)
		req.AddCookie(&http.Cookie{Name: studentCookie, Value: "scan-only"})
		req.Header.Set("X-CSRF-Token", service.StudentCSRFToken(store.HashToken("scan-only")))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: want 401, got %d", test.method, test.path, rec.Code)
		}
	}
}
