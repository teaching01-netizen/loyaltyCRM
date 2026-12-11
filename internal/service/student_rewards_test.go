package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/testdb"
)

// TestRewardsPerClassPoints pins the catalogue's class-distance value:
// a scanned session's own campaign points win exactly; at home the
// enrolled courses must agree on one attendance value, otherwise the
// catalogue answers 0 (unknown) so the UI names points instead of
// inventing a class count. It also pins the bag image_url round-trip.
func TestRewardsPerClassPoints(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	clock := &testClock{at: now}
	svc := sessionService(t, pool, clock)

	ag := uuid.NewString()[:8]
	maker := func(name string, points int) (campaignID int64) {
		if err := pool.QueryRow(ctx, `
			insert into campaigns (name, kind, points, is_active)
			values ($1, 'attendance', $2, true) returning id`, name+ag, points).Scan(&campaignID); err != nil {
			t.Fatalf("campaign %s: %v", name, err)
		}
		return campaignID
	}
	courseWith := func(name string, campaignID int64) int64 {
		var courseID int64
		if err := pool.QueryRow(ctx, `
			insert into courses (name, starts_on, ends_on, is_active)
			values ($1, '2026-01-01', '2026-03-31', true) returning id`, name+ag).Scan(&courseID); err != nil {
			t.Fatalf("course %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, `
			insert into course_campaigns (course_id, campaign_id, purpose)
			values ($1, $2, 'attendance')`, courseID, campaignID); err != nil {
			t.Fatalf("link %s: %v", name, err)
		}
		return courseID
	}
	enrol := func(courseID int64, studentID uuid.UUID) {
		if _, err := pool.Exec(ctx, `insert into enrollments (course_id, student_id) values ($1, $2)`, courseID, studentID); err != nil {
			t.Fatalf("enrol: %v", err)
		}
	}

	campaignA := maker("Per-class A", 10)
	campaignB := maker("Per-class B", 20)
	courseA := courseWith("Per-class Course A", campaignA)
	courseB := courseWith("Per-class Course B", campaignB)

	singleID, _ := newSessionStudent(t, pool, "") // only course A: 10 everywhere
	bothID, _ := newSessionStudent(t, pool, "")   // A + B: courses disagree
	enrol(courseA, singleID)
	enrol(courseA, bothID)
	enrol(courseB, bothID)

	var sessionA int64
	if err := pool.QueryRow(ctx, `
		insert into attendance_sessions (course_id, campaign_id, seq, name, status)
		values ($1, $2, 1, 'Per-class session', 'live') returning id`, courseA, campaignA).Scan(&sessionA); err != nil {
		t.Fatalf("session: %v", err)
	}

	catSingle, err := svc.Rewards(ctx, domain.Student{ID: singleID}, 0)
	if err != nil {
		t.Fatalf("Rewards(single): %v", err)
	}
	if catSingle.PerClassPoints != 10 {
		t.Fatalf("single-course PerClassPoints: got %d, want 10", catSingle.PerClassPoints)
	}

	catBoth, err := svc.Rewards(ctx, domain.Student{ID: bothID}, 0)
	if err != nil {
		t.Fatalf("Rewards(both): %v", err)
	}
	if catBoth.PerClassPoints != 0 {
		t.Fatalf("disagreeing courses PerClassPoints: got %d, want 0 (unknown)", catBoth.PerClassPoints)
	}

	catScan, err := svc.Rewards(ctx, domain.Student{ID: bothID}, sessionA)
	if err != nil {
		t.Fatalf("Rewards(scan): %v", err)
	}
	if catScan.PerClassPoints != 10 {
		t.Fatalf("scan session PerClassPoints: got %d, want session campaign 10", catScan.PerClassPoints)
	}

	// The bag carries the reward image the catalogue slot uses.
	var rewardID int64
	if err := pool.QueryRow(ctx, `
		insert into rewards (name, points, starts_on, ends_on, is_active, image_url)
		values ($1, 10, '2026-01-01', '2026-12-31', true, '/media/per-class.png') returning id`, "Per-class reward"+ag).Scan(&rewardID); err != nil {
		t.Fatalf("reward: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		insert into redemptions (student_id, reward_id, points) values ($1, $2, 10)`,
		singleID, rewardID); err != nil {
		t.Fatalf("redemption: %v", err)
	}
	profile, err := svc.Me(ctx, domain.Student{ID: singleID}, "", nil)
	if err != nil {
		t.Fatalf("Me: %v", err)
	}
	if len(profile.Bag) != 1 || profile.Bag[0].RewardImageURL != "/media/per-class.png" {
		t.Fatalf("bag image: got %+v, want one row with /media/per-class.png", profile.Bag)
	}
}
