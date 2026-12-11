package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/testdb"
)

// TestCourseDetailProgressCountsTheTerm pins the server-side progress
// definition (multi-course spec D14): held = live/closed/past-start and not
// cancelled; upcoming = the rest that is not cancelled; attended and points
// earned come from the student's own check-ins and class ledger rows.
func TestCourseDetailProgressCountsTheTerm(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	clock := &testClock{at: now}
	svc := sessionService(t, pool, clock)

	studentID, _ := newSessionStudent(t, pool, "")
	outsiderID, _ := newSessionStudent(t, pool, "")

	var campaignID, courseID int64
	if err := pool.QueryRow(ctx, `
		insert into campaigns (name, kind, points, is_active)
		values ('Course detail test attendance', 'attendance', 10, true) returning id`).Scan(&campaignID); err != nil {
		t.Fatalf("campaign: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		insert into courses (name, starts_on, ends_on, is_active)
		values ('Course Detail Test', '2026-01-01', '2026-03-31', true) returning id`).Scan(&courseID); err != nil {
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
		{1, "closed", time.Date(2026, 1, 8, 10, 0, 0, 0, time.UTC)},     // attended, +10
		{2, "closed", time.Date(2026, 1, 9, 10, 0, 0, 0, time.UTC)},     // missed
		{3, "live", time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)},      // held, can check in
		{4, "scheduled", time.Date(2026, 1, 22, 10, 0, 0, 0, time.UTC)}, // upcoming
		{5, "cancelled", time.Date(2026, 1, 10, 10, 0, 0, 0, time.UTC)}, // neither
		{6, "scheduled", time.Date(2026, 1, 14, 10, 0, 0, 0, time.UTC)}, // past start: held, missed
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
		values ($1, 10, 'class', $2, $3, $4, 'Course detail test class points')`,
		studentID, campaignID, courseID, sessionIDs[0]); err != nil {
		t.Fatalf("ledger: %v", err)
	}

	detail, err := svc.CourseDetail(ctx, domain.Student{ID: studentID}, courseID)
	if err != nil {
		t.Fatalf("CourseDetail: %v", err)
	}
	if detail.Course.Name != "Course Detail Test" {
		t.Fatalf("course: got %q", detail.Course.Name)
	}
	if len(detail.Sessions) != 6 {
		t.Fatalf("sessions: got %d, want 6 (every status)", len(detail.Sessions))
	}
	want := CourseProgress{Attended: 1, Held: 4, PointsEarned: 10, Upcoming: 1}
	if detail.Progress != want {
		t.Fatalf("progress: got %+v, want %+v", detail.Progress, want)
	}
	if !detail.Sessions[0].CheckedIn || detail.Sessions[0].PointsEarned != 10 {
		t.Fatalf("attended session: got %+v", detail.Sessions[0])
	}
	// Scan-only (B2): eligibility is no longer a server flag — the client
	// keys the scan action off live status, so the contract here is status.
	if detail.Sessions[2].Status != string(domain.StatusLive) {
		t.Fatalf("session 2: got status %q, want live", detail.Sessions[2].Status)
	}

	// Not enrolled: the same NotFound as a course that does not exist.
	_, err = svc.CourseDetail(ctx, domain.Student{ID: outsiderID}, courseID)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeNotFound {
		t.Fatalf("outsider: got %v, want NOT_FOUND", err)
	}
	_, err = svc.CourseDetail(ctx, domain.Student{ID: studentID}, 999999999)
	if !errors.As(err, &e) || e.Code != errs.CodeNotFound {
		t.Fatalf("missing course: got %v, want NOT_FOUND", err)
	}
}
