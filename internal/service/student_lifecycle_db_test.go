package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// SEC-002 DB proof: write-path hashing, cap eviction, 30d/365d lifetimes
// under a controlled clock, phone-change session revocation (and blank-
// keeps survival), attempt recording, and no phone material in the
// attempts table shape.
func TestStudentLifecycleDB(t *testing.T) {
	pool := testdb.Open(t)
	db := store.New(pool)
	ctx := context.Background()
	tag := strings.ReplaceAll(uuid.NewString()[:8], "-", "")

	var roleID int64
	if err := pool.QueryRow(ctx, `insert into roles (name, permissions) values ($1, ARRAY['home']::text[]) returning id`, "Lifecycle role "+tag).Scan(&roleID); err != nil {
		t.Fatalf("seed role: %v", err)
	}
	var actorID uuid.UUID
	if err := pool.QueryRow(ctx, `insert into users (email, full_name, password_hash, role_id) values ($1, 'Lifecycle Admin', 'x', $2) returning id`, "lifecycle-"+tag+"@test.local", roleID).Scan(&actorID); err != nil {
		t.Fatalf("seed actor: %v", err)
	}
	actor := domain.User{ID: actorID, IsActive: true}
	admin := service.NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), nil, service.TestPhoneCrypto())

	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	gen := qr.New([]byte("test-secret-test-secret-test-secret"), time.Minute)
	capability := service.NewCapability(db.Students(), db.StudentSessions(), db.Courses(), gen, db.Attendance(),
		30*time.Minute, 30*24*time.Hour, 365*24*time.Hour, time.Hour, clock, service.TestPhoneCrypto())

	wcode := fmt.Sprintf("W%06d", uuid.New().ID()%1000000)
	studentID, err := admin.Students.CreateStudent(ctx, service.StudentDraft{
		WCode: wcode, FirstNameEN: "Life", LastNameEN: "Cycle", Phone: "0810000567",
	}, actor)
	if err != nil {
		t.Fatalf("create student: %v", err)
	}
	// At rest: hash + enc present, and no plaintext anywhere in the row.
	var phoneHash, phoneEnc *string
	if err := pool.QueryRow(ctx, `select phone_hash, phone_enc from students where id = $1`, studentID).Scan(&phoneHash, &phoneEnc); err != nil {
		t.Fatal(err)
	}
	if phoneHash == nil || *phoneHash == "" || phoneEnc == nil || *phoneEnc == "" {
		t.Fatalf("hash/enc missing at rest: hash=%v enc=%v", phoneHash, phoneEnc)
	}
	if strings.Contains(*phoneHash+*phoneEnc, "0810000567") {
		t.Fatal("plaintext phone material at rest")
	}

	// Cap: six logins leave five live sessions; the first token is evicted.
	var firstToken string
	for i := 0; i < 6; i++ {
		identified, err := capability.IssueLogin(ctx, wcode, "0810000567", "203.0.113.7", "cap-test")
		if err != nil {
			t.Fatalf("login %d: %v", i, err)
		}
		if i == 0 {
			firstToken = identified.Token
		}
		lastToken := identified.Token
		_ = lastToken
	}
	if got := countStudentSessions(t, pool, studentID); got != service.MaxLoginSessions {
		t.Fatalf("login sessions after 6 logins: %d, want cap %d", got, service.MaxLoginSessions)
	}
	if _, err := capability.Resolve(ctx, firstToken); err == nil {
		t.Fatal("evicted oldest session still resolves")
	}

	// Lifetimes: idle 30d kills an unused session; sliding renews an active
	// one; the 365d absolute cap kills it regardless.
	identified, err := capability.IssueLogin(ctx, wcode, "0810000567", "203.0.113.7", "life-test")
	if err != nil {
		t.Fatal(err)
	}
	token := identified.Token
	now = now.Add(31 * 24 * time.Hour)
	if _, err := capability.Resolve(ctx, token); err == nil {
		t.Fatal("session survived 31 idle days")
	}
	now = identified.ExpiresAt.Add(-time.Hour) // effectively: fresh login below resets the clock base
	id2, err := capability.IssueLogin(ctx, wcode, "0810000567", "203.0.113.7", "life-test")
	if err != nil {
		t.Fatal(err)
	}
	created := now
	for step := 0; step < 18; step++ {
		now = now.Add(20 * 24 * time.Hour)
		if _, err := capability.Resolve(ctx, id2.Token); err != nil {
			t.Fatalf("active session died at step %d: %v", step, err)
		}
	}
	// ~360 days of activity: still inside the absolute cap.
	if now.Sub(created) > 364*24*time.Hour {
		t.Fatalf("test arithmetic drifted: %v", now.Sub(created))
	}
	now = created.Add(366 * 24 * time.Hour)
	if _, err := capability.Resolve(ctx, id2.Token); err == nil {
		t.Fatal("session survived the 365-day absolute cap")
	}

	// Phone change revokes sessions in the same transaction; blank keeps.
	now = time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	id3, err := capability.IssueLogin(ctx, wcode, "0810000567", "203.0.113.7", "revoke-test")
	if err != nil {
		t.Fatal(err)
	}
	draft := service.StudentDraft{WCode: wcode, FirstNameEN: "Life", LastNameEN: "Cycle"}
	if err := admin.Students.UpdateStudent(ctx, studentID, draft, actor); err != nil {
		t.Fatalf("blank-phone update: %v", err)
	}
	if _, err := capability.Resolve(ctx, id3.Token); err != nil {
		t.Fatalf("blank-phone update killed the session: %v", err)
	}
	draft.Phone = "0899999999"
	if err := admin.Students.UpdateStudent(ctx, studentID, draft, actor); err != nil {
		t.Fatalf("phone-change update: %v", err)
	}
	if _, err := capability.Resolve(ctx, id3.Token); err == nil {
		t.Fatal("session survived a phone change")
	}
	if _, err := capability.IssueLogin(ctx, wcode, "0810000567", "203.0.113.7", "old-phone"); err == nil {
		t.Fatal("old phone still signs in after change")
	}
	if _, err := capability.IssueLogin(ctx, wcode, "0899999999", "203.0.113.7", "new-phone"); err != nil {
		t.Fatalf("new phone should sign in: %v", err)
	}

	// Attempts: successes and failures recorded; table shape carries no
	// phone column at all.
	var okCount, failCount int
	if err := pool.QueryRow(ctx, `select count(*) filter (where succeeded), count(*) filter (where not succeeded) from student_login_attempts where wcode = $1 and door = 'login'`, wcode).Scan(&okCount, &failCount); err != nil {
		t.Fatal(err)
	}
	if okCount == 0 || failCount == 0 {
		t.Fatalf("attempts ok=%d fail=%d, want both recorded", okCount, failCount)
	}
	rows, err := pool.Query(ctx, `select column_name from information_schema.columns where table_name = 'student_login_attempts'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(col), "phone") || strings.Contains(strings.ToLower(col), "password") {
			t.Fatalf("attempts table carries credential-shaped column %q", col)
		}
	}
}

func countStudentSessions(t *testing.T, pool *pgxpool.Pool, studentID uuid.UUID) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `select count(*) from student_sessions where student_id = $1 and kind = 'login'`, studentID).Scan(&n); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	return n
}
