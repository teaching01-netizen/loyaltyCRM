package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/errs"
)

// Doc 10 appendix A handler gates: full-sync is administrator-only and
// answers 503 (not a job) while the rebuild target is unset.
//
// Fake split: as in migration_test.go, fakeAuth carries the real
// permission strings for the PermAdministrator gate and fakeMigration
// returns the same 503 sentence the legacy implementation returns for an
// unset FULL_SYNC_TARGET_DATABASE_URL. The gate logic itself (configured
// checks, same-database guard) stays tested in the legacy suite.
func TestMigrationFullSyncGates(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Bangkok")
	cfg := &config.Config{Env: "dev", BangkokLocation: loc}
	const (
		teacherSID  = "teacher-session"
		teacherCSRF = "teacher-csrf"
		adminSID    = "admin-session"
		adminCSRF   = "admin-csrf"
	)
	srv := &Server{
		Config: cfg,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Auth: &fakeAuth{bySession: map[string]fakeAuthResult{
			teacherSID: {user: fakeTeacherUser(), csrf: teacherCSRF, stored: teacherSID},
			adminSID:   {user: fakeAdminUser(), csrf: adminCSRF, stored: adminSID},
		}},
		// Legacy configured (sync_configured true), rebuild target unset.
		Migration: &fakeMigration{
			jobsConfigured: true,
			fullSyncErr:    errs.ServiceUnavailable("Full sync is not configured on this server (FULL_SYNC_TARGET_DATABASE_URL is unset)."),
		},
		Started: time.Now(),
	}
	router := srv.Router()

	doFullSync := func(sid, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/migration/full-sync", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sid})
		req.Header.Set("X-CSRF-Token", csrf)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	if rec := doFullSync(teacherSID, teacherCSRF); rec.Code != http.StatusForbidden {
		t.Fatalf("teacher full-sync: got %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	rec := doFullSync(adminSID, adminCSRF)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("admin full-sync with unset target: got %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "FULL_SYNC_TARGET_DATABASE_URL") {
		t.Fatalf("503 body = %s, want the unset-variable sentence", rec.Body.String())
	}
	// Jobs reports rebuild_configured=false alongside sync_configured=true.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/migration/jobs", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: adminSID})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"rebuild_configured":false`) {
		t.Fatalf("jobs: got %d body %s, want rebuild_configured:false", rec.Code, rec.Body.String())
	}
}
