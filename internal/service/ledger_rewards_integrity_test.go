package service

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

func testdbOpenIntegrity(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return testdb.OpenWithMaxConns(t, 24)
}

// Finding 02 (duplicate redemption), finding 04 (generic Correct reversing
// a spend) and finding 07 (rejection refunding points, RESOLVED by policy
// decision — see TestRewardsRejectRefundsPoints07). These tests run against
// a real Postgres (TEST_DATABASE_URL); without it testdb skips them.

func integrityReward(t *testing.T, pool *pgxpool.Pool, points int32) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `
		insert into rewards (name, points, starts_on, ends_on, is_active)
		values ('Integrity reward ' || $1, $2, current_date - 1, current_date + 30, true)
		returning id`, uuid.NewString()[:8], points).Scan(&id); err != nil {
		t.Fatalf("reward: %v", err)
	}
	return id
}

func integrityRedemptionStatus(t *testing.T, pool *pgxpool.Pool, id int64) string {
	t.Helper()
	var status string
	if err := pool.QueryRow(context.Background(),
		`select status from redemptions where id = $1`, id).Scan(&status); err != nil {
		t.Fatalf("redemption status: %v", err)
	}
	return status
}

func integrityCount(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("count (%s): %v", query, err)
	}
	return n
}

func wantConflict(t *testing.T, err error, what string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: got success, want a CONFLICT refusal", what)
	}
	if e := errs.As(err); e.Code != errs.CodeConflict {
		t.Fatalf("%s: got code %s (%v), want CONFLICT", what, e.Code, err)
	}
}

// Finding 02: two concurrent 60pt spends of the SAME reward against 200pts
// must land exactly one redemption and one debit (140 left). The catalogue
// already hides a reward the student has in awaiting/delivered; Spend itself
// must enforce the same rule under the balance lock, not trust the UI.
func TestLedgerSpendDuplicateRaceOnePerReward(t *testing.T) {
	pool := testdbOpenIntegrity(t)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()
	seedLedgerBalance(t, pool, fx.studentID, 200, fx.actor.ID)
	rewardID := integrityReward(t, pool, 60)

	successes, _, errsList := race(2, func() (Result, error) {
		return ledger.Spend(ctx, fx.studentID, rewardID)
	})
	if successes != 1 {
		t.Fatalf("concurrent spends of the same reward that passed: got %d, want exactly 1 (errs=%v)", successes, errsList)
	}
	for _, err := range errsList {
		if err != nil {
			wantConflict(t, err, "losing concurrent spend")
		}
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 140 {
		t.Fatalf("balance after duplicate-spend race: got %d, want 140 (exactly one 60pt debit)", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from redemptions where student_id = $1 and reward_id = $2`,
		fx.studentID, rewardID); got != 1 {
		t.Fatalf("redemption rows: got %d, want 1", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1 and reward_id = $2 and origin = 'redemption' and points < 0`,
		fx.studentID, rewardID); got != 1 {
		t.Fatalf("spend ledger rows: got %d, want 1", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// Finding 02 (sequential awaiting + delivered): a second spend is refused
// while the first redemption is awaiting, and still refused after delivery.
func TestLedgerSpendBlockedWhileAwaitingAndAfterDeliver(t *testing.T) {
	pool := testdbOpenIntegrity(t)
	fx := newRaceFixture(t, pool, nil)
	db := store.New(pool)
	ledger := testLedger(db, nil)
	rewardsSvc := NewRewards(db, db.Rewards(), ledger)
	ctx := context.Background()
	seedLedgerBalance(t, pool, fx.studentID, 200, fx.actor.ID)
	rewardID := integrityReward(t, pool, 60)

	first, err := ledger.Spend(ctx, fx.studentID, rewardID)
	if err != nil {
		t.Fatalf("first spend: %v", err)
	}
	_, err = ledger.Spend(ctx, fx.studentID, rewardID)
	wantConflict(t, err, "second spend while awaiting")
	if got := ledgerBalance(t, pool, fx.studentID); got != 140 {
		t.Fatalf("balance after refused duplicate (awaiting): got %d, want 140", got)
	}

	out, err := rewardsSvc.Deliver(ctx, []int64{*first.RedemptionID}, fx.actor, uuid.New())
	if err != nil || len(out.Done) != 1 {
		t.Fatalf("deliver: out=%+v err=%v, want one delivered", out, err)
	}
	_, err = ledger.Spend(ctx, fx.studentID, rewardID)
	wantConflict(t, err, "spend after delivered")
	if got := ledgerBalance(t, pool, fx.studentID); got != 140 {
		t.Fatalf("balance after refused duplicate (delivered): got %d, want 140", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from redemptions where student_id = $1 and reward_id = $2`,
		fx.studentID, rewardID); got != 1 {
		t.Fatalf("redemption rows: got %d, want 1", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// Finding 02 (cancelled retry): a cancelled redemption does NOT block a fresh
// spend — the catalogue predicate is awaiting/delivered only, and the cancel
// already refunded the first spend, so the retry is a new, paid redemption.
func TestLedgerSpendRetryAfterCancelRefund(t *testing.T) {
	pool := testdbOpenIntegrity(t)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()
	seedLedgerBalance(t, pool, fx.studentID, 200, fx.actor.ID)
	rewardID := integrityReward(t, pool, 60)

	first, err := ledger.Spend(ctx, fx.studentID, rewardID)
	if err != nil {
		t.Fatalf("first spend: %v", err)
	}
	if _, err := ledger.Refund(ctx, fx.studentID, *first.RedemptionID); err != nil {
		t.Fatalf("refund/cancel: %v", err)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 200 {
		t.Fatalf("balance after cancel refund: got %d, want 200", got)
	}

	second, err := ledger.Spend(ctx, fx.studentID, rewardID)
	if err != nil {
		t.Fatalf("retry spend after cancel: %v", err)
	}
	if second.RedemptionID == nil || *second.RedemptionID == *first.RedemptionID {
		t.Fatalf("retry spend: got redemption %v, want a fresh redemption id", second.RedemptionID)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 140 {
		t.Fatalf("balance after retry spend: got %d, want 140", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// Finding 04: generic Correct must never reverse a redemption spend. Refunds
// happen only through the redemption state transition (Refund: awaiting ->
// cancelled). A Correct that credits the student while the redemption stays
// awaiting/delivered hands back points for a reward still owed (or already
// handed over).
func TestLedgerCorrectRejectsRedemptionSpend(t *testing.T) {
	pool := testdbOpenIntegrity(t)
	fx := newRaceFixture(t, pool, nil)
	db := store.New(pool)
	ledger := testLedger(db, nil)
	rewardsSvc := NewRewards(db, db.Rewards(), ledger)
	ctx := context.Background()
	seedLedgerBalance(t, pool, fx.studentID, 200, fx.actor.ID)
	rewardID := integrityReward(t, pool, 60)

	spent, err := ledger.Spend(ctx, fx.studentID, rewardID)
	if err != nil {
		t.Fatalf("spend: %v", err)
	}
	ledgerBefore := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1`, fx.studentID)

	// Awaiting: Correct(spend) is refused and changes nothing.
	_, err = ledger.Correct(ctx, spent.EntryID, "staff undo spend", fx.actor)
	wantConflict(t, err, "Correct(spend) while awaiting")
	if got := ledgerBalance(t, pool, fx.studentID); got != 140 {
		t.Fatalf("balance after refused Correct (awaiting): got %d, want 140", got)
	}
	if got := integrityRedemptionStatus(t, pool, *spent.RedemptionID); got != "awaiting" {
		t.Fatalf("redemption status after refused Correct (awaiting): got %q, want awaiting", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1`, fx.studentID); got != ledgerBefore {
		t.Fatalf("ledger rows after refused Correct (awaiting): got %d, want %d (unchanged)", got, ledgerBefore)
	}

	// Delivered: still refused, still no change.
	if out, err := rewardsSvc.Deliver(ctx, []int64{*spent.RedemptionID}, fx.actor, uuid.New()); err != nil || len(out.Done) != 1 {
		t.Fatalf("deliver: out=%+v err=%v", out, err)
	}
	_, err = ledger.Correct(ctx, spent.EntryID, "staff undo spend", fx.actor)
	wantConflict(t, err, "Correct(spend) after delivered")
	if got := ledgerBalance(t, pool, fx.studentID); got != 140 {
		t.Fatalf("balance after refused Correct (delivered): got %d, want 140", got)
	}
	if got := integrityRedemptionStatus(t, pool, *spent.RedemptionID); got != "delivered" {
		t.Fatalf("redemption status after refused Correct (delivered): got %q, want delivered", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1`, fx.studentID); got != ledgerBefore {
		t.Fatalf("ledger rows after refused Correct (delivered): got %d, want %d (unchanged)", got, ledgerBefore)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// Finding 04 (already-corrected + legacy origin): a spend already corrected by
// a Refund stays refused by Correct (CONFLICT, nothing changes), as does a
// legacy redemption-origin spend row that predates redemption_id links.
func TestLedgerCorrectRejectsRedemptionSpendAlreadyCorrectedAndLegacy(t *testing.T) {
	pool := testdbOpenIntegrity(t)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()
	seedLedgerBalance(t, pool, fx.studentID, 200, fx.actor.ID)
	rewardID := integrityReward(t, pool, 60)

	spent, err := ledger.Spend(ctx, fx.studentID, rewardID)
	if err != nil {
		t.Fatalf("spend: %v", err)
	}
	if _, err := ledger.Refund(ctx, fx.studentID, *spent.RedemptionID); err != nil {
		t.Fatalf("refund: %v", err)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 200 {
		t.Fatalf("balance after refund: got %d, want 200", got)
	}
	ledgerBefore := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1`, fx.studentID)

	_, err = ledger.Correct(ctx, spent.EntryID, "undo spend again", fx.actor)
	wantConflict(t, err, "Correct(spend) already corrected by refund")
	if got := ledgerBalance(t, pool, fx.studentID); got != 200 {
		t.Fatalf("balance after refused Correct (already corrected): got %d, want 200", got)
	}
	if got := integrityRedemptionStatus(t, pool, *spent.RedemptionID); got != "cancelled" {
		t.Fatalf("redemption status: got %q, want cancelled (unchanged)", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1`, fx.studentID); got != ledgerBefore {
		t.Fatalf("ledger rows: got %d, want %d (unchanged)", got, ledgerBefore)
	}

	// Legacy: redemption-origin spend with no redemption_id link (rows written
	// before migration 0008). Correct must refuse by origin too.
	var legacyID int64
	if err := pool.QueryRow(ctx, `
		insert into points_ledger (student_id, points, origin, reward_id, description)
		values ($1, -60, 'redemption', $2, 'Redeemed: legacy') returning id`,
		fx.studentID, rewardID).Scan(&legacyID); err != nil {
		t.Fatalf("legacy spend row: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`update point_balances set balance = balance - 60 where student_id = $1`, fx.studentID); err != nil {
		t.Fatalf("legacy balance move: %v", err)
	}
	_, err = ledger.Correct(ctx, legacyID, "undo legacy spend", fx.actor)
	wantConflict(t, err, "Correct(legacy redemption-origin spend)")
	if got := ledgerBalance(t, pool, fx.studentID); got != 140 {
		t.Fatalf("balance after refused Correct (legacy): got %d, want 140", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// Finding 04 is scoped to redemption spends: correcting an ordinary class
// award must keep working exactly as before.
func TestLedgerCorrectOrdinaryAwardStillWorks(t *testing.T) {
	pool := testdbOpenIntegrity(t)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	res, err := ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	corrected, err := ledger.Correct(ctx, res.EntryID, "ordinary undo", fx.actor)
	if err != nil {
		t.Fatalf("Correct(ordinary award): %v", err)
	}
	if corrected.Points != -10 {
		t.Fatalf("correction points: got %d, want -10", corrected.Points)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 0 {
		t.Fatalf("balance after ordinary correction: got %d, want 0", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// Finding 04 (concurrent decisions): Correct racing the student's Refund must
// never win the refund — either Refund lands (cancelled, one correction) and
// Correct is refused, or Correct is refused outright and Refund lands after.
// Correct racing Deliver must never credit points: Deliver lands, Correct is
// refused, balance stays debited.
func TestLedgerCorrectRedemptionSpendConcurrentDecisions(t *testing.T) {
	pool := testdbOpenIntegrity(t)
	ctx := context.Background()

	// Correct vs Refund.
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	seedLedgerBalance(t, pool, fx.studentID, 200, fx.actor.ID)
	rewardID := integrityReward(t, pool, 60)
	spent, err := ledger.Spend(ctx, fx.studentID, rewardID)
	if err != nil {
		t.Fatalf("spend: %v", err)
	}
	var wg sync.WaitGroup
	var correctErr, refundErr error
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, correctErr = ledger.Correct(ctx, spent.EntryID, "race undo spend", fx.actor)
	}()
	go func() {
		defer wg.Done()
		<-start
		_, refundErr = ledger.Refund(ctx, fx.studentID, *spent.RedemptionID)
	}()
	close(start)
	wg.Wait()
	if refundErr != nil {
		t.Fatalf("concurrent Refund: %v, want success (Correct must never win the refund)", refundErr)
	}
	wantConflict(t, correctErr, "Correct racing Refund")
	if got := ledgerBalance(t, pool, fx.studentID); got != 200 {
		t.Fatalf("balance after Correct-vs-Refund race: got %d, want 200 (refunded exactly once)", got)
	}
	if got := integrityRedemptionStatus(t, pool, *spent.RedemptionID); got != "cancelled" {
		t.Fatalf("status after Correct-vs-Refund race: got %q, want cancelled", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1 and corrects_entry_id = $2`,
		fx.studentID, spent.EntryID); got != 1 {
		t.Fatalf("corrections of the spend: got %d, want exactly 1 (the Refund)", got)
	}
	ledgerDrift(t, pool, fx.studentID)

	// Correct vs Deliver.
	fx2 := newRaceFixture(t, pool, nil)
	db2 := store.New(pool)
	ledger2 := testLedger(db2, nil)
	rewardsSvc2 := NewRewards(db2, db2.Rewards(), ledger2)
	seedLedgerBalance(t, pool, fx2.studentID, 200, fx2.actor.ID)
	rewardID2 := integrityReward(t, pool, 60)
	spent2, err := ledger2.Spend(ctx, fx2.studentID, rewardID2)
	if err != nil {
		t.Fatalf("spend2: %v", err)
	}
	var correctErr2 error
	var deliverErr error
	var deliverDone int
	start2 := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start2
		_, correctErr2 = ledger2.Correct(ctx, spent2.EntryID, "race undo spend", fx2.actor)
	}()
	go func() {
		defer wg.Done()
		<-start2
		out, err := rewardsSvc2.Deliver(ctx, []int64{*spent2.RedemptionID}, fx2.actor, uuid.New())
		deliverErr = err
		deliverDone = len(out.Done)
	}()
	close(start2)
	wg.Wait()
	if deliverErr != nil || deliverDone != 1 {
		t.Fatalf("concurrent Deliver: done=%d err=%v, want one delivered", deliverDone, deliverErr)
	}
	wantConflict(t, correctErr2, "Correct racing Deliver")
	if got := ledgerBalance(t, pool, fx2.studentID); got != 140 {
		t.Fatalf("balance after Correct-vs-Deliver race: got %d, want 140 (no Correct credit)", got)
	}
	if got := integrityRedemptionStatus(t, pool, *spent2.RedemptionID); got != "delivered" {
		t.Fatalf("status after Correct-vs-Deliver race: got %q, want delivered", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1 and corrects_entry_id = $2`,
		fx2.studentID, spent2.EntryID); got != 0 {
		t.Fatalf("corrections of the spend: got %d, want 0", got)
	}
	ledgerDrift(t, pool, fx2.studentID)
}

// Finding 07 — RESOLVED by policy decision (12 Dec 2026): staff rejection
// REFUNDS the spent points. A rejected redemption delivered nothing, so the
// charge is reversed exactly once through the redemption transition itself:
// one correction entry linked to the original spend, for the original
// amount, in the same transaction as the status flip. This replaces the
// earlier characterization test that pinned points being retained.
func TestRewardsRejectRefundsPoints07(t *testing.T) {
	pool := testdbOpenIntegrity(t)
	fx := newRaceFixture(t, pool, nil)
	db := store.New(pool)
	ledger := testLedger(db, nil)
	rewardsSvc := NewRewards(db, db.Rewards(), ledger)
	ctx := context.Background()
	seedLedgerBalance(t, pool, fx.studentID, 100, fx.actor.ID)
	rewardID := integrityReward(t, pool, 60)

	spent, err := ledger.Spend(ctx, fx.studentID, rewardID)
	if err != nil {
		t.Fatalf("spend: %v", err)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 40 {
		t.Fatalf("balance after spend: got %d, want 40", got)
	}
	ledgerBefore := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1`, fx.studentID)

	if err := rewardsSvc.Reject(ctx, *spent.RedemptionID, "no longer wanted", fx.actor); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if got := integrityRedemptionStatus(t, pool, *spent.RedemptionID); got != "rejected" {
		t.Fatalf("status after reject: got %q, want rejected", got)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 100 {
		t.Fatalf("balance after reject: got %d, want 100 (full refund)", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1`, fx.studentID); got != ledgerBefore+1 {
		t.Fatalf("ledger rows after reject: got %d, want %d (exactly one refund entry)", got, ledgerBefore+1)
	}
	if got := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1 and corrects_entry_id = $2 and points = 60`,
		fx.studentID, spent.EntryID); got != 1 {
		t.Fatalf("refund corrections of the spend: got %d, want exactly 1 of +60", got)
	}
	ledgerDrift(t, pool, fx.studentID)

	wantConflict(t, rewardsSvc.Reject(ctx, *spent.RedemptionID, "reject again", fx.actor), "second Reject")
	if got := ledgerBalance(t, pool, fx.studentID); got != 100 {
		t.Fatalf("balance after second reject: got %d, want 100 (no double refund)", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1 and corrects_entry_id = $2`,
		fx.studentID, spent.EntryID); got != 1 {
		t.Fatalf("corrections after second reject: got %d, want still 1", got)
	}

	_, err = ledger.Correct(ctx, spent.EntryID, "refund rejected spend", fx.actor)
	wantConflict(t, err, "Correct(spend) after reject")
	if got := ledgerBalance(t, pool, fx.studentID); got != 100 {
		t.Fatalf("balance after refused Correct post-reject: got %d, want 100", got)
	}

	again, err := ledger.Spend(ctx, fx.studentID, rewardID)
	if err != nil {
		t.Fatalf("re-spend after reject: %v", err)
	}
	if again.RedemptionID == nil || *again.RedemptionID == *spent.RedemptionID {
		t.Fatalf("re-spend: want a fresh redemption, got %v", again.RedemptionID)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 40 {
		t.Fatalf("balance after re-spend: got %d, want 40", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// Finding 07 (concurrent decisions): exactly one terminal decision wins.
// Reject racing the student's cancel (Refund) refunds exactly once under
// either winner's status. Reject racing Deliver lands in exactly one of
// {rejected+refunded, delivered+debited} — never both, never neither.
func TestRewardsRejectConcurrentDecisions07(t *testing.T) {
	pool := testdbOpenIntegrity(t)
	ctx := context.Background()

	fx := newRaceFixture(t, pool, nil)
	db := store.New(pool)
	ledger := testLedger(db, nil)
	rewardsSvc := NewRewards(db, db.Rewards(), ledger)
	seedLedgerBalance(t, pool, fx.studentID, 200, fx.actor.ID)
	rewardID := integrityReward(t, pool, 60)
	spent, err := ledger.Spend(ctx, fx.studentID, rewardID)
	if err != nil {
		t.Fatalf("spend: %v", err)
	}
	var wg sync.WaitGroup
	var rejectErr, refundErr error
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		rejectErr = rewardsSvc.Reject(ctx, *spent.RedemptionID, "race reject", fx.actor)
	}()
	go func() {
		defer wg.Done()
		<-start
		_, refundErr = ledger.Refund(ctx, fx.studentID, *spent.RedemptionID)
	}()
	close(start)
	wg.Wait()
	wins := 0
	if rejectErr == nil {
		wins++
	}
	if refundErr == nil {
		wins++
	}
	if wins != 1 {
		t.Fatalf("Reject-vs-Refund race: %d winners (rejectErr=%v refundErr=%v), want exactly 1", wins, rejectErr, refundErr)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 200 {
		t.Fatalf("balance after Reject-vs-Refund race: got %d, want 200 (refunded exactly once)", got)
	}
	if got := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1 and corrects_entry_id = $2`,
		fx.studentID, spent.EntryID); got != 1 {
		t.Fatalf("corrections after Reject-vs-Refund race: got %d, want exactly 1", got)
	}
	status := integrityRedemptionStatus(t, pool, *spent.RedemptionID)
	if rejectErr == nil && status != "rejected" {
		t.Fatalf("Reject won but status = %q, want rejected", status)
	}
	if refundErr == nil && status != "cancelled" {
		t.Fatalf("Refund won but status = %q, want cancelled", status)
	}
	ledgerDrift(t, pool, fx.studentID)

	fx2 := newRaceFixture(t, pool, nil)
	db2 := store.New(pool)
	ledger2 := testLedger(db2, nil)
	rewardsSvc2 := NewRewards(db2, db2.Rewards(), ledger2)
	seedLedgerBalance(t, pool, fx2.studentID, 200, fx2.actor.ID)
	rewardID2 := integrityReward(t, pool, 60)
	spent2, err := ledger2.Spend(ctx, fx2.studentID, rewardID2)
	if err != nil {
		t.Fatalf("spend2: %v", err)
	}
	var rejectErr2, deliverErr error
	var deliverDone int
	start2 := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start2
		rejectErr2 = rewardsSvc2.Reject(ctx, *spent2.RedemptionID, "race reject", fx2.actor)
	}()
	go func() {
		defer wg.Done()
		<-start2
		out, err := rewardsSvc2.Deliver(ctx, []int64{*spent2.RedemptionID}, fx2.actor, uuid.New())
		deliverErr = err
		deliverDone = len(out.Done)
	}()
	close(start2)
	wg.Wait()
	if deliverErr != nil {
		t.Fatalf("concurrent Deliver: %v", deliverErr)
	}
	wins = deliverDone
	if rejectErr2 == nil {
		wins++
	}
	if wins != 1 {
		t.Fatalf("Reject-vs-Deliver race: %d winners (rejectErr=%v deliverDone=%d), want exactly 1", wins, rejectErr2, deliverDone)
	}
	status2 := integrityRedemptionStatus(t, pool, *spent2.RedemptionID)
	corrections := integrityCount(t, pool,
		`select count(*) from points_ledger where student_id = $1 and corrects_entry_id = $2`,
		fx2.studentID, spent2.EntryID)
	balance2 := ledgerBalance(t, pool, fx2.studentID)
	switch {
	case rejectErr2 == nil:
		if status2 != "rejected" || balance2 != 200 || corrections != 1 {
			t.Fatalf("Reject won: status=%q balance=%d corrections=%d, want rejected/200/1", status2, balance2, corrections)
		}
	default:
		if status2 != "delivered" || balance2 != 140 || corrections != 0 {
			t.Fatalf("Deliver won: status=%q balance=%d corrections=%d, want delivered/140/0", status2, balance2, corrections)
		}
	}
	ledgerDrift(t, pool, fx2.studentID)
}
