package store

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/domain"
)

// starts_at is stamped on first open (actual held time, matching the
// migrated legacy meaning), preserved across reopen, and ends_at on
// close. Before this, nothing in the app ever wrote starts_at.
func TestSetSessionStatusStampsActualTimes(t *testing.T) {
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
	tag := uuid.NewString()[:8]

	var actorID uuid.UUID
	if err := pool.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id)
		select $1, 'Stamp Admin', 'x', r.id from roles r where r.name = 'Administrator'
		returning id`, "stamp-"+tag+"@test.local").Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	var campID, courseID, sessionID int64
	if err := pool.QueryRow(ctx, `
		insert into campaigns (name, kind, points, limit_per_student)
		values ($1, 'attendance', 10, 1) returning id`, "Stamp camp "+tag).Scan(&campID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		insert into courses (name, starts_on, ends_on, teacher_id)
		values ($1, current_date - 1, current_date + 30, $2) returning id`,
		"Stamp course "+tag, actorID).Scan(&courseID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		insert into attendance_sessions (course_id, campaign_id, seq, name, status)
		values ($1, $2, 1, 'Stamp class 1', 'scheduled') returning id`,
		courseID, campID).Scan(&sessionID); err != nil {
		t.Fatal(err)
	}

	courses := NewCourses(pool)
	times := func() (starts, ends *time.Time) {
		var s, e *time.Time
		if err := pool.QueryRow(ctx, `select starts_at, ends_at from attendance_sessions where id = $1`, sessionID).Scan(&s, &e); err != nil {
			t.Fatal(err)
		}
		return s, e
	}

	if s, e := times(); s != nil || e != nil {
		t.Fatalf("fresh session times = %v/%v, want both null", s, e)
	}
	if err := courses.SetSessionStatus(ctx, sessionID, domain.StatusLive, actorID); err != nil {
		t.Fatal(err)
	}
	starts, ends := times()
	if starts == nil || ends != nil {
		t.Fatalf("after open starts=%v ends=%v, want starts stamped, ends null", starts, ends)
	}
	if err := courses.SetSessionStatus(ctx, sessionID, domain.StatusClosed, actorID); err != nil {
		t.Fatal(err)
	}
	starts2, ends2 := times()
	if starts2 == nil || ends2 == nil || ends2.Before(*starts2) {
		t.Fatalf("after close starts=%v ends=%v, want both stamped, ends >= starts", starts2, ends2)
	}
	// Reopen: first-open time is preserved; close again stamps a later end.
	if err := courses.SetSessionStatus(ctx, sessionID, domain.StatusLive, actorID); err != nil {
		t.Fatal(err)
	}
	starts3, _ := times()
	if starts3 == nil || !starts3.Equal(*starts) {
		t.Fatalf("after reopen starts=%v, want original %v", starts3, starts)
	}
}
