package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// TestRewardsQueueDateRange exercises the store Queue SQL with from/to
// bounds against a real database. The HTTP layer is unit-pinned elsewhere;
// this pins the parameter binding end to end (a numbering slip here once
// shipped as a live 500: could not determine data type of parameter $5).
func TestRewardsQueueDateRange(t *testing.T) {
	pool := testdb.Open(t)
	fx := newRaceFixture(t, pool, nil)
	ctx := context.Background()

	var rewardID int64
	if err := pool.QueryRow(ctx, `
		insert into rewards (name, points, starts_on, ends_on, is_active)
		values ('Queue date-range reward ' || $1, 10, current_date - 1, current_date + 30, true)
		returning id`, uuid.NewString()[:8]).Scan(&rewardID); err != nil {
		t.Fatalf("reward: %v", err)
	}
	var redemptionID int64
	if err := pool.QueryRow(ctx, `
		insert into redemptions (student_id, reward_id, points)
		values ($1, $2, 10) returning id`, fx.studentID, rewardID).Scan(&redemptionID); err != nil {
		t.Fatalf("redemption: %v", err)
	}

	svc := NewRewards(store.New(pool), store.NewRewards(pool), testLedger(store.New(pool), nil))
	contains := func(rows []QueueRow) bool {
		for _, r := range rows {
			if r.ID == redemptionID {
				return true
			}
		}
		return false
	}

	// Unfiltered call (nil bounds) must work. The queue is shared with every
	// other row in the test database (test runs accumulate; the ledger is
	// append-only), so membership below is asserted through the reward
	// filter: asserting the seeded row on the global first page made this
	// test fail once fifty earlier awaiting rows existed.
	if _, err := svc.Queue(ctx, QueueFilter{Limit: 50}); err != nil {
		t.Fatalf("queue unfiltered: %v", err)
	}

	rows, err := svc.Queue(ctx, QueueFilter{RewardID: &rewardID, Limit: 50})
	if err != nil {
		t.Fatalf("queue by reward: %v", err)
	}
	if !contains(rows) {
		t.Fatal("reward-filtered queue missed the seeded redemption")
	}

	// A range covering now includes it; a range starting tomorrow excludes it.
	now := time.Now()
	from, to := now.Add(-time.Hour), now.Add(time.Hour)
	rows, err = svc.Queue(ctx, QueueFilter{RewardID: &rewardID, From: &from, To: &to, Limit: 50})
	if err != nil {
		t.Fatalf("queue in-range: %v", err)
	}
	if !contains(rows) {
		t.Fatal("in-range queue missed the seeded redemption")
	}

	tomorrow := now.Add(24 * time.Hour)
	rows, err = svc.Queue(ctx, QueueFilter{RewardID: &rewardID, From: &tomorrow, Limit: 50})
	if err != nil {
		t.Fatalf("queue future-range: %v", err)
	}
	if contains(rows) {
		t.Fatal("future-range queue included a redemption from today")
	}
}

// TestRewardsQueueInvalidCursorIsValidation pins the integration mapping for
// finding 12: a numeric cursor naming no redemption is a client error
// (VALIDATION on the "after" field), never an INTERNAL 500. Callers restart
// from the first page.
func TestRewardsQueueInvalidCursorIsValidation(t *testing.T) {
	pool := testdb.Open(t)
	svc := NewRewards(store.New(pool), store.NewRewards(pool), testLedger(store.New(pool), nil))
	bogus := int64(-4242424242)
	_, err := svc.Queue(context.Background(), QueueFilter{AfterID: &bogus, Limit: 50})
	if err == nil {
		t.Fatal("invalid cursor: want error, got nil")
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("invalid cursor: want *errs.Error, got %T (%v)", err, err)
	}
	if e.Code != errs.CodeValidation {
		t.Fatalf("invalid cursor: code = %q, want %q (err %v)", e.Code, errs.CodeValidation, err)
	}
	if e.Fields["after"] == "" {
		t.Fatalf("invalid cursor: want an after field message, got %v", e.Fields)
	}
}
