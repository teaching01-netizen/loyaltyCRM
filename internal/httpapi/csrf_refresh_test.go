package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// Regression: the student door shares the "csrf" cookie name and overwrites
// it with a student token. Staff mutations then 403 forever (even after a
// reload, which never rewrote the cookie). requireSession now refreshes the
// cookie from the DB session token on every authenticated request, so a
// plain GET heals it and the next POST passes requireCSRF.
func TestStaffCSRFCookieRefreshesFromSession(t *testing.T) {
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
	hash, err := service.HashPassword("test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	email := "csrf-refresh-" + uuid.NewString()[:8] + "@test.local"
	var id string
	if err := pool.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id)
		select $1, 'CSRF Refresh', $2, r.id from roles r where r.name = 'Administrator' returning id::text`,
		email, hash).Scan(&id); err != nil {
		t.Fatal(err)
	}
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
	sess, err := auth.SignIn(ctx, email, "test-password-123", "127.0.0.1", "csrf-test")
	if err != nil {
		t.Fatal(err)
	}
	// Authenticated GET carrying a stale (student-door) csrf cookie.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess.ID})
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
	if refreshed != sess.CSRFToken {
		t.Fatalf("refreshed csrf cookie = %q, want session token %q", refreshed, sess.CSRFToken)
	}
	// And a mutation echoing the refreshed cookie now passes requireCSRF
	// (jobs is a GET; use the full-sync gate POST, which must reach the
	// handler and answer 503-unconfigured rather than 403-CSRF).
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/migration/full-sync", nil)
	req2.AddCookie(&http.Cookie{Name: sessionCookie, Value: sess.ID})
	req2.AddCookie(&http.Cookie{Name: csrfCookie, Value: refreshed})
	req2.Header.Set("X-CSRF-Token", refreshed)
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code == http.StatusForbidden {
		t.Fatalf("POST with refreshed cookie: got 403, want handler reached (body %s)", rec2.Body.String())
	}
}
