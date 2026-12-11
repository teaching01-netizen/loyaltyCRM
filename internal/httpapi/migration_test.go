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
	"github.com/warwick/checkin/internal/legacy"
)

// Migration endpoints are administrator-only (doc 09 FR-1/NFR-2): an admin
// session exports a zip with no-store headers; a teacher session is refused
// before any bundle code runs.
//
// Fake split: fakeAuth carries canned users whose Roles hold the real
// permission strings, so requirePermission's PermAdministrator gate is
// asserted here; the database role->permission mapping stays tested in
// the service/store suites. fakeMigration returns a real (empty) bundle
// zip built by legacy.BuildBundleZip, so the exported bytes still parse
// under legacy.ParseBundleZip; bundle contents stay legacy-tested.
func TestMigrationExportPermissionAndHeaders(t *testing.T) {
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
		Migration: &fakeMigration{},
		Started:   time.Now(),
	}
	router := srv.Router()

	doExport := func(sid, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/migration/export", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sid})
		req.Header.Set("X-CSRF-Token", csrf)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	rec := doExport(teacherSID, teacherCSRF)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("teacher export: got %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}

	rec = doExport(adminSID, adminCSRF)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin export: got %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/zip" {
		t.Fatalf("content-type = %q, want application/zip", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "warwick-data-") {
		t.Fatalf("content-disposition = %q, want attachment warwick-data-*.zip", cd)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("cache-control = %q, want no-store (bundle carries PII)", cc)
	}
	if _, _, _, err := legacy.ParseBundleZip(rec.Body.Bytes()); err != nil {
		t.Fatalf("exported bundle does not parse: %v", err)
	}

	// Jobs history answers and reports sync unconfigured.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/migration/jobs", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: adminSID})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("jobs: got %d (body %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"sync_configured":false`) {
		t.Fatalf("jobs body = %s, want sync_configured:false", rec.Body.String())
	}
}
