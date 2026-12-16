package service

import (
	"context"
	"strconv"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// The ledger write module is tested through its interface, with real
// Postgres goroutines racing every writer. The patterns here mirror
// award_race_test.go: exactly-one-success under a cap is the only evidence
// a row lock works.

// recordingPublisher is the test adapter for the EventPublisher seam.
type recordingPublisher struct {
	mu     sync.Mutex
	events []CheckinEvent
}

func (r *recordingPublisher) PublishCheckin(ev CheckinEvent) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
}

func (r *recordingPublisher) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.events)
}

func (r *recordingPublisher) last() CheckinEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.events) == 0 {
		return CheckinEvent{}
	}
	return r.events[len(r.events)-1]
}

// testLedger wires a Ledger over db's repositories the way main does.
func testLedger(db *store.Store, pub EventPublisher) *Ledger {
	return NewLedger(db, db.Points(), db.Attendance(), db.Courses(), db.Rewards(), db.Admin(), db.Students(), db.Attendance(), NewEligibility(db.Points(), db.Attendance()), pub)
}

// testEligibility wires an Eligibility over db's repositories.
func testEligibility(db *store.Store) *Eligibility {
	return NewEligibility(db.Points(), db.Attendance())
}

func ledgerBalance(t *testing.T, pool *pgxpool.Pool, studentID uuid.UUID) int32 {
	t.Helper()
	var balance int32
	if err := pool.QueryRow(context.Background(),
		`select balance from point_balances where student_id = $1`, studentID).Scan(&balance); err != nil {
		t.Fatalf("balance: %v", err)
	}
	return balance
}

// ledgerDrift asserts one student's cached Balance equals the sum of their
// ledger entries. Scoped per student: the shared test database carries
// leftovers from other suites, so a global drift count proves nothing here.
func ledgerDrift(t *testing.T, pool *pgxpool.Pool, studentID uuid.UUID) {
	t.Helper()
	var drift int32
	if err := pool.QueryRow(context.Background(), `
		select b.balance - coalesce((select sum(l.points) from points_ledger l where l.student_id = b.student_id), 0)
		from point_balances b where b.student_id = $1`, studentID).Scan(&drift); err != nil {
		t.Fatalf("drift: %v", err)
	}
	if drift != 0 {
		t.Fatalf("balance drift for student: got %d, want 0", drift)
	}
}

// seedLedgerBalance gives a fixture student points the honest way: a ledger
// row plus the matching balance move, so drift stays zero.
func seedLedgerBalance(t *testing.T, pool *pgxpool.Pool, studentID uuid.UUID, amount int32, actorID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		insert into points_ledger (student_id, points, origin, description, actor_id)
		values ($1, $2, 'adjustment', 'test seed', $3)`, studentID, amount, actorID); err != nil {
		t.Fatalf("seed entry: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`update point_balances set balance = balance + $2 where student_id = $1`,
		studentID, amount); err != nil {
		t.Fatalf("seed balance: %v", err)
	}
}

func race[T any](n int, fn func() (T, error)) (successes int, results []T, errsList []error) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	resCh := make(chan T, n)
	errCh := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			v, err := fn()
			resCh <- v
			errCh <- err
		}()
	}
	close(start)
	wg.Wait()
	close(resCh)
	close(errCh)
	for v := range resCh {
		results = append(results, v)
	}
	for err := range errCh {
		errsList = append(errsList, err)
		if err == nil {
			successes++
		}
	}
	return successes, results, errsList
}

func TestLedgerAdjustRaceNeverBelowZero(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	seedLedgerBalance(t, pool, fx.studentID, 10, fx.actor.ID)

	successes, _, _ := race(8, func() (Result, error) {
		return ledger.Adjust(context.Background(), fx.studentID, -5, "race fix", fx.actor)
	})
	if successes != 2 {
		t.Fatalf("adjustments of -5 against balance 10 that passed: got %d, want 2", successes)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 0 {
		t.Fatalf("balance after race: got %d, want 0", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

func TestLedgerCorrectExactlyOnce(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)

	res, err := ledger.AwardClass(context.Background(), fx.sessionID, fx.studentID, 10, fx.actor)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	successes, _, _ := race(8, func() (Result, error) {
		return ledger.Correct(context.Background(), res.EntryID, "race undo", fx.actor)
	})
	if successes != 1 {
		t.Fatalf("corrections that passed: got %d, want exactly 1", successes)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 0 {
		t.Fatalf("balance after correction race: got %d, want 0", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

func TestLedgerAwardScanOutcomes(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	first, err := ledger.AwardScan(ctx, fx.sessionID, fx.studentID)
	if err != nil {
		t.Fatalf("first scan award: %v", err)
	}
	if first.Outcome != ScanAwarded || first.Points != 10 {
		t.Fatalf("first scan award: got outcome %q points %d, want awarded/10", first.Outcome, first.Points)
	}
	second, err := ledger.AwardScan(ctx, fx.sessionID, fx.studentID)
	if err != nil {
		t.Fatalf("second scan award must be a named refusal, not an error: %v", err)
	}
	if second.Outcome != ScanRefused || second.Code != string(errs.CodeAlreadyAwarded) {
		t.Fatalf("second scan award: got outcome %q code %q, want refused/ALREADY_AWARDED", second.Outcome, second.Code)
	}

	skipFx := newRaceFixture(t, pool, nil)
	skipped, err := ledger.AwardScan(ctx, skipFx.sessionID, skipFx.studentID)
	if err != nil {
		t.Fatalf("skipped scan award: %v", err)
	}
	if skipped.Outcome != ScanSkipped {
		t.Fatalf("unlimited campaign scan award: got outcome %q, want skipped", skipped.Outcome)
	}
	var rows int
	if err := pool.QueryRow(ctx,
		`select count(*) from points_ledger where student_id = $1`, skipFx.studentID).Scan(&rows); err != nil {
		t.Fatalf("count: %v", err)
	}
	if rows != 0 {
		t.Fatalf("skipped scan award wrote ledger rows: got %d, want 0", rows)
	}
}

func TestLedgerSpendAndRefundRace(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()
	seedLedgerBalance(t, pool, fx.studentID, 100, fx.actor.ID)

	var rewardID int64
	if err := pool.QueryRow(ctx, `
		insert into rewards (name, points, starts_on, ends_on, is_active)
		values ('Ledger race reward ' || $1, 60, current_date - 1, current_date + 30, true)
		returning id`, uuid.NewString()[:8]).Scan(&rewardID); err != nil {
		t.Fatalf("reward: %v", err)
	}

	successes, results, _ := race(2, func() (Result, error) {
		return ledger.Spend(ctx, fx.studentID, rewardID)
	})
	if successes != 1 {
		t.Fatalf("spends of 60 against balance 100 that passed: got %d, want 1", successes)
	}
	var redemptionID int64
	for _, r := range results {
		if r.RedemptionID != nil {
			redemptionID = *r.RedemptionID
		}
	}
	if redemptionID == 0 {
		t.Fatal("winning spend carried no redemption id")
	}
	var redemptions int
	if err := pool.QueryRow(ctx,
		`select count(*) from redemptions where student_id = $1`, fx.studentID).Scan(&redemptions); err != nil {
		t.Fatalf("redemptions: %v", err)
	}
	if redemptions != 1 {
		t.Fatalf("redemption rows after spend race: got %d, want 1 (no orphan from the loser)", redemptions)
	}

	successes, _, _ = race(4, func() (Result, error) {
		return ledger.Refund(ctx, fx.studentID, redemptionID)
	})
	if successes != 1 {
		t.Fatalf("refunds that passed: got %d, want exactly 1", successes)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 100 {
		t.Fatalf("balance after refund race: got %d, want 100", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

func TestLedgerFailedAuditRollsBack(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	bogus := fx.actor
	bogus.ID = uuid.New() // no such user: the audit FK must fail the act
	if _, err := ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 10, bogus); err == nil {
		t.Fatal("award with unwritable audit row passed; want rollback")
	}
	var rows int
	if err := pool.QueryRow(ctx,
		`select count(*) from points_ledger where student_id = $1`, fx.studentID).Scan(&rows); err != nil {
		t.Fatalf("count: %v", err)
	}
	if rows != 0 {
		t.Fatalf("rolled-back award left ledger rows: got %d, want 0", rows)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 0 {
		t.Fatalf("balance after rollback: got %d, want 0", got)
	}
}

// Manual awards are separate deliberate acts: each one lands and publishes.
// The campaign limit bounds the automatic (scan) award, not the teacher's
// manual participation points, which only the class cap bounds.
func TestLedgerManualAwardsPublishEach(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	rec := &recordingPublisher{}
	ledger := testLedger(store.New(pool), rec)
	ctx := context.Background()

	if _, err := ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("award: %v", err)
	}
	if _, err := ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("second manual award past the campaign limit: %v", err)
	}
	if got := rec.count(); got != 2 {
		t.Fatalf("published checkin events: got %d, want 2 (one per manual award)", got)
	}
}

func TestRewardsRejectAuditIsAtomic(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newRaceFixture(t, pool, nil)
	ctx := context.Background()

	var rewardID int64
	if err := pool.QueryRow(ctx, `
		insert into rewards (name, points, starts_on, ends_on, is_active)
		values ('Reject atomic reward ' || $1, 10, current_date - 1, current_date + 30, true)
		returning id`, uuid.NewString()[:8]).Scan(&rewardID); err != nil {
		t.Fatalf("reward: %v", err)
	}
	var redemptionID int64
	if err := pool.QueryRow(ctx, `
		insert into redemptions (student_id, reward_id, points)
		values ($1, $2, 10) returning id`, fx.studentID, rewardID).Scan(&redemptionID); err != nil {
		t.Fatalf("redemption: %v", err)
	}

	bogus := fx.actor
	bogus.ID = uuid.New() // audit FK must fail, and the status must roll back with it
	svc := NewRewards(store.New(pool), store.NewRewards(pool), testLedger(store.New(pool), nil))
	if err := svc.Reject(ctx, redemptionID, "no longer wanted", bogus); err == nil {
		t.Fatal("reject with unwritable audit row passed; want rollback")
	}

	var status string
	if err := pool.QueryRow(ctx,
		`select status from redemptions where id = $1`, redemptionID).Scan(&status); err != nil {
		t.Fatalf("status: %v", err)
	}
	if status != "awaiting" {
		t.Fatalf("redemption status after failed reject: got %q, want awaiting (no ghost audit, no flip)", status)
	}
	var audits int
	if err := pool.QueryRow(ctx,
		`select count(*) from audit_log where entity = 'redemption' and entity_id = $1`,
		strconv.FormatInt(redemptionID, 10)).Scan(&audits); err != nil {
		t.Fatalf("audits: %v", err)
	}
	if audits != 0 {
		t.Fatalf("audit rows after failed reject: got %d, want 0", audits)
	}
}

// TestLedgerAwardClassCapRace races class awards through the module
// interface directly (award_race_test.go covers the same lock through the
// Award delegate): a per-class cap of 10 with awards of 10 lets exactly one
// through, and every loser is LIMIT_REACHED, not a success or a 500.
func TestLedgerAwardClassCapRace(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `
		update courses set limit_participation_points = 10
		where id = (select course_id from attendance_sessions where id = $1)`, fx.sessionID); err != nil {
		t.Fatalf("set cap: %v", err)
	}

	successes, _, errsList := race(8, func() (Result, error) {
		return ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor)
	})
	if successes != 1 {
		t.Fatalf("class awards of 10 against a cap of 10 that passed: got %d, want exactly 1", successes)
	}
	for _, err := range errsList {
		if err == nil {
			continue
		}
		if e := errs.As(err); e.Code != errs.CodeLimitReached {
			t.Fatalf("losing award: got code %s, want LIMIT_REACHED (%v)", e.Code, err)
		}
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 10 {
		t.Fatalf("balance after cap race: got %d, want 10", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// TestLedgerAwardCampaignRace races campaign awards through the interface:
// a limit of one lets exactly one campaign award through, the amount is the
// campaign's (10), and losers are ALREADY_AWARDED.
func TestLedgerAwardCampaignRace(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	one := int32(1)
	var campaignID int64
	if err := pool.QueryRow(ctx, `
		insert into campaigns (name, kind, points, limit_per_student)
		values ('Ledger campaign ' || $1, 'normal', 10, $2) returning id`,
		uuid.NewString()[:8], &one).Scan(&campaignID); err != nil {
		t.Fatalf("campaign: %v", err)
	}

	successes, _, errsList := race(8, func() (Result, error) {
		return ledger.AwardCampaign(ctx, campaignID, fx.studentID, fx.actor)
	})
	if successes != 1 {
		t.Fatalf("campaign awards against a limit of one that passed: got %d, want exactly 1", successes)
	}
	for _, err := range errsList {
		if err == nil {
			continue
		}
		if e := errs.As(err); e.Code != errs.CodeAlreadyAwarded {
			t.Fatalf("losing campaign award: got code %s, want ALREADY_AWARDED (%v)", e.Code, err)
		}
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 10 {
		t.Fatalf("balance after campaign race: got %d, want 10", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

func TestClassAwardConcurrentRetry(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 6)
	fx := newRaceFixture(t, pool, nil)
	rec := &recordingPublisher{}
	l := testLedger(store.New(pool), rec)
	key := uuid.New()
	award := func(points int32) (Result, error) {
		return l.AwardClassWithOperation(context.Background(), fx.sessionID, fx.studentID, points, fx.actor, key)
	}
	results := make(chan Result, 5)
	for range 5 {
		go func() {
			res, err := award(5)
			if err != nil {
				t.Errorf("retry: %v", err)
			}
			results <- res
		}()
	}
	first := <-results
	for range 4 {
		if got := <-results; got.EntryID != first.EntryID || got.Balance != first.Balance {
			t.Errorf("different result: %+v vs %+v", got, first)
		}
	}
	if _, err := award(6); err == nil {
		t.Error("accepted a changed amount on a used key")
	}
	_, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID)
	if first.EntryID == 0 || entries != 1 || rec.count() != 1 {
		t.Fatalf("first=%+v entries=%d events=%d", first, entries, rec.count())
	}
}

func TestAdjustmentRetryReturnsOriginalBalance(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	fx := newRaceFixture(t, pool, nil)
	l := raceLedger(pool)
	key := uuid.New()
	adjust := func(reason string) (Result, error) {
		return l.AdjustWithOperation(context.Background(), fx.studentID, 5, reason, fx.actor, key)
	}
	first, err := adjust("Participation")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Adjust(context.Background(), fx.studentID, 3, "Other", fx.actor); err != nil {
		t.Fatal(err)
	}
	retry, err := adjust("Participation")
	if err != nil || retry.Balance != first.Balance || retry.EntryID != first.EntryID {
		t.Fatalf("first=%+v retry=%+v err=%v", first, retry, err)
	}
	if _, err := adjust("Changed"); err == nil {
		t.Fatal("accepted changed reason")
	}
}
