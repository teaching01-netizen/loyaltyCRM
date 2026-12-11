package httpapi

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// Student mutations carry the same double-submit CSRF check as staff
// mutations: the session's derived token rides in the readable
// student_csrf cookie (distinct from the staff csrf cookie, so the two
// doors sharing a browser cannot clobber each other) and must be echoed
// in X-CSRF-Token. Needs a test database like the
// service race tests; without one the test skips.

func TestStudentMutationRequiresCSRFToken(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()

	var studentID uuid.UUID
	for attempt := 0; ; attempt++ {
		wcode := fmt.Sprintf("W%06d", uuid.New().ID()%1000000)
		err := pool.QueryRow(ctx, `
			insert into students (wcode, first_name_en, last_name_en)
			values ($1, 'CSRF', 'Test') returning id`, wcode).Scan(&studentID)
		if err == nil {
			break
		}
		if attempt >= 5 {
			t.Fatalf("student: %v", err)
		}
	}
	token := "csrf-test-token-" + uuid.NewString()
	if _, err := pool.Exec(ctx, `
		insert into student_sessions (token_hash, student_id, kind, expires_at, absolute_expires_at)
		values ($1, $2, 'login', now() + interval '1 hour', now() + interval '1 day')`,
		store.HashToken(token), studentID); err != nil {
		t.Fatalf("session: %v", err)
	}

	db := store.New(pool)
	cfg := &config.Config{Env: "dev"}
	bangkok, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	capability := service.NewCapability(db.Students(), db.StudentSessions(), db.Courses(), qr.New(make([]byte, 32), 45*time.Second),
		db.Attendance(), 30*time.Minute, 180*24*time.Hour, 5*365*24*time.Hour, time.Hour, time.Now)
	ledger := service.NewLedger(db, db.Points(), db.Attendance(), db.Courses(), db.Rewards(), db.Admin(), db.Students(), db.Attendance(), service.NewEligibility(db.Points(), db.Attendance()), nil)
	pointsSvc := service.NewPoints(db, db.Points(), db.Presets(), db.Students(), bangkok, ledger)
	srv := New(Deps{
		Config:     cfg,
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		DB:         db,
		Capability: capability,
		Students:   service.NewStudent(db.Students(), db.Rewards(), db.Attendance(), pointsSvc, db.Courses(), ledger, time.Now),
		Ledger:     ledger,
		Started:    time.Now(),
	})
	router := srv.Router()

	do := func(csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/student/redeem",
			strings.NewReader(`{"reward_id": 424242}`))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(&http.Cookie{Name: studentCookie, Value: token})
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
	rec = do(wantCSRF)
	if rec.Code == http.StatusForbidden {
		t.Fatalf("mutation with CSRF header still forbidden: %s", rec.Body.String())
	}
	if rec.Code != http.StatusNotFound {
		t.Fatalf("mutation with CSRF header: got status %d, want 404 from handler (body %s)", rec.Code, rec.Body.String())
	}
}
