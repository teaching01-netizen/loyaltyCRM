package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// Migration endpoints are administrator-only (doc 09 FR-1/NFR-2): an admin
// session exports a zip with no-store headers; a teacher session is refused
// before any bundle code runs. Needs TEST_DATABASE_URL like the CSRF suite.

func TestMigrationExportPermissionAndHeaders(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	defer pool.Close()
	ctx := context.Background()

	mkUser := func(role, email string) (string, string) {
		hash, err := service.HashPassword("test-password-123")
		if err != nil {
			t.Fatal(err)
		}
		var id string
		if err := pool.QueryRow(ctx, `
			insert into users (email, full_name, password_hash, role_id)
			select $1, 'Mig HTTP', $2, r.id from roles r where r.name = $3 returning id::text`,
			email, hash, role).Scan(&id); err != nil {
			t.Fatalf("user seed %s: %v", role, err)
		}
		return email, "test-password-123"
	}
	adminEmail, adminPW := mkUser("Administrator", "mig-http-admin-"+randomSuffix()+"@test.local")
	teacherEmail, teacherPW := mkUser("Teacher", "mig-http-teach-"+randomSuffix()+"@test.local")

	loc, _ := time.LoadLocation("Asia/Bangkok")
	cfg := &config.Config{Env: "dev", BangkokLocation: loc, SessionIdleTTL: time.Hour, SessionMaxTTL: 24 * time.Hour}
	db := store.New(pool)
	auth := service.NewAuth(store.NewUsers(pool), cfg.SessionIdleTTL, cfg.SessionMaxTTL)
	srv := New(Deps{
		Config: cfg, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: db, Auth: auth,
		Migration: service.NewMigration(db, service.MigrationConfig{Bangkok: loc}),
		Started:   time.Now(),
	})
	router := srv.Router()

	signIn := func(email, pw string) (sid, csrf string) {
		sess, err := auth.SignIn(ctx, email, pw, "127.0.0.1", "mig-test")
		if err != nil {
			t.Fatalf("sign in %s: %v", email, err)
		}
		return sess.ID, sess.CSRFToken
	}
	doExport := func(sid, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/migration/export", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sid})
		req.Header.Set("X-CSRF-Token", csrf)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	teacherSID, teacherCSRF := signIn(teacherEmail, teacherPW)
	rec := doExport(teacherSID, teacherCSRF)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("teacher export: got %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}

	adminSID, adminCSRF := signIn(adminEmail, adminPW)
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
	if _, _, _, err := service.ParseBundleZip(rec.Body.Bytes()); err != nil {
		t.Fatalf("exported bundle does not parse: %v", err)
	}

	// Jobs history answers and reports sync unconfigured (no OLD_SITE_* here).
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

func randomSuffix() string {
	return uuid.NewString()[:8]
}
