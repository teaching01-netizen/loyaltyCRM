package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/testdb"
)

// TestHomeCoursesAggregateTheTerm pins the Home per-course summary to the
// same progress definition CourseDetail uses (spec v2 §7.1-3): held =
// live/closed/past-start not cancelled; cancelled excluded from counts
// and dots; next is the earliest live-or-upcoming session.
func TestHomeCoursesAggregateTheTerm(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	clock := &testClock{at: now}
	svc := sessionService(t, pool, clock)

	studentID, _ := newSessionStudent(t, pool, "")

	var campaignID, courseID int64
	if err := pool.QueryRow(ctx, `
		insert into campaigns (name, kind, points, is_active)
		values ('Home courses test attendance', 'attendance', 10, true) returning id`).Scan(&campaignID); err != nil {
		t.Fatalf("campaign: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		insert into courses (name, starts_on, ends_on, is_active)
		values ('Home Courses Test', '2026-01-01', '2026-03-31', true) returning id`).Scan(&courseID); err != nil {
		t.Fatalf("course: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		insert into enrollments (course_id, student_id) values ($1, $2)`,
		courseID, studentID); err != nil {
		t.Fatalf("enrol: %v", err)
	}

	sessions := []struct {
		seq    int16
		status string
		starts time.Time
	}{
		{1, "closed", time.Date(2026, 1, 8, 10, 0, 0, 0, time.UTC)},
		{2, "closed", time.Date(2026, 1, 9, 10, 0, 0, 0, time.UTC)},
		{3, "live", time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)},
		{4, "scheduled", time.Date(2026, 1, 22, 10, 0, 0, 0, time.UTC)},
		{5, "cancelled", time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)},
		{6, "scheduled", time.Date(2026, 1, 14, 10, 0, 0, 0, time.UTC)},
	}
	sessionIDs := make([]int64, len(sessions))
	for i, sess := range sessions {
		if err := pool.QueryRow(ctx, `
			insert into attendance_sessions (course_id, campaign_id, seq, name, starts_at, status)
			values ($1, $2, $3, $4, $5, $6) returning id`,
			courseID, campaignID, sess.seq, fmt.Sprintf("Meeting %d", sess.seq), sess.starts, sess.status).Scan(&sessionIDs[i]); err != nil {
			t.Fatalf("session %d: %v", sess.seq, err)
		}
	}
	if _, err := pool.Exec(ctx, `
		insert into checkins (session_id, student_id, source) values ($1, $2, 'qr')`,
		sessionIDs[0], studentID); err != nil {
		t.Fatalf("check-in: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		insert into points_ledger (student_id, points, origin, campaign_id, course_id, session_id, description)
		values ($1, 10, 'class', $2, $3, $4, 'Home courses test class points')`,
		studentID, campaignID, courseID, sessionIDs[0]); err != nil {
		t.Fatalf("ledger: %v", err)
	}

	home, err := svc.Home(ctx, domain.Student{ID: studentID})
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	var got *HomeCourse
	for i := range home.Courses {
		if home.Courses[i].CourseID == courseID {
			got = &home.Courses[i]
		}
	}
	if got == nil {
		t.Fatalf("courses: got %+v, want course %d present", home.Courses, courseID)
	}
	want := CourseProgress{Attended: 1, Held: 4, PointsEarned: 10, Upcoming: 1}
	if got.Attended != want.Attended || got.Held != want.Held || got.Upcoming != want.Upcoming || got.PointsEarned != want.PointsEarned {
		t.Fatalf("progress: got attended=%d held=%d upcoming=%d points=%d, want %+v",
			got.Attended, got.Held, got.Upcoming, got.PointsEarned, want)
	}
	wantStates := []string{"attended", "missed", "live", "upcoming", "missed"}
	if len(got.Attendance) != len(wantStates) {
		t.Fatalf("attendance: got %+v, want states %v", got.Attendance, wantStates)
	}
	for i, wantState := range wantStates {
		if got.Attendance[i].State != wantState {
			t.Fatalf("attendance[%d]: got %+v, want state %q", i, got.Attendance[i], wantState)
		}
	}
	if got.Next == nil || got.Next.SessionID != sessionIDs[2] || got.Next.Status != "live" {
		t.Fatalf("next: got %+v, want live session %d", got.Next, sessionIDs[2])
	}
}
