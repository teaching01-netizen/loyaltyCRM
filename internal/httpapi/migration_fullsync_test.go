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

// Doc 10 appendix A handler gates: full-sync is administrator-only and
// answers 503 (not a job) while legacy or the rebuild target is unset.
func TestMigrationFullSyncGates(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx := context.Background()
	mkUser := func(role string) (string, string) {
		hash, err := service.HashPassword("test-password-123")
		if err != nil {
			t.Fatal(err)
		}
		email := "fs-http-" + uuid.NewString()[:8] + "@test.local"
		var id string
		if err := pool.QueryRow(ctx, `
			insert into users (email, full_name, password_hash, role_id)
			select $1, 'FS HTTP', $2, r.id from roles r where r.name = $3 returning id::text`,
			email, hash, role).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return email, "test-password-123"
	}
	loc, _ := time.LoadLocation("Asia/Bangkok")
	cfg := &config.Config{Env: "dev", BangkokLocation: loc, SessionIdleTTL: time.Hour, SessionMaxTTL: 24 * time.Hour}
	db := store.New(pool)
	auth := service.NewAuth(store.NewUsers(pool), cfg.SessionIdleTTL, cfg.SessionMaxTTL)
	// Legacy configured (fake values, never dialled: the target check
	// fires first), rebuild target unset.
	mig := service.NewMigration(db, service.MigrationConfig{
		OldSiteBaseURL: "http://127.0.0.1:1", OldSiteUsername: "a@test.local",
		OldSitePassword: "secret", Bangkok: loc,
	})
	srv := New(Deps{
		Config: cfg, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: db, Auth: auth,
		Migration: mig, Started: time.Now(),
	})
	router := srv.Router()
	signIn := func(email, pw string) (string, string) {
		sess, err := auth.SignIn(ctx, email, pw, "127.0.0.1", "fs-test")
		if err != nil {
			t.Fatal(err)
		}
		return sess.ID, sess.CSRFToken
	}
	doFullSync := func(sid, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/migration/full-sync", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sid})
		req.Header.Set("X-CSRF-Token", csrf)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	teacherEmail, teacherPW := mkUser("Teacher")
	teacherSID, teacherCSRF := signIn(teacherEmail, teacherPW)
	if rec := doFullSync(teacherSID, teacherCSRF); rec.Code != http.StatusForbidden {
		t.Fatalf("teacher full-sync: got %d, want 403 (body %s)", rec.Code, rec.Body.String())
	}
	adminEmail, adminPW := mkUser("Administrator")
	adminSID, adminCSRF := signIn(adminEmail, adminPW)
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
