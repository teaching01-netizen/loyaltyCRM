package service

import (
	"context"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// RecordScan is the atomic scan door: the check-in insert and the scan
// award commit together in one Ledger transaction. These tests run
// against real Postgres like the race suites (skipped without
// TEST_DATABASE_URL): the balance row lock inside the award is exactly
// what a fake cannot prove, so nothing here is faked.

func recordScanCounts(t *testing.T, pool *pgxpool.Pool, sessionID int64, studentID uuid.UUID) (checkins, entries int) {
	t.Helper()
	ctx := context.Background()
	if err := pool.QueryRow(ctx,
		"select count(*) from checkins where session_id = $1 and student_id = $2",
		sessionID, studentID).Scan(&checkins); err != nil {
		t.Fatalf("checkin count: %v", err)
	}
	if err := pool.QueryRow(ctx,
		"select count(*) from points_ledger where student_id = $1",
		studentID).Scan(&entries); err != nil {
		t.Fatalf("ledger count: %v", err)
	}
	return checkins, entries
}

func recordScanCmd(fx raceFixture) ScanCommand {
	rotation := int32(0)
	generation := qr.DefaultGeneration // migration 0016 default for a fresh session
	return ScanCommand{
		SessionID: fx.sessionID, CourseID: fx.courseID, StudentID: fx.studentID,
		Source: "qr", Rotation: &rotation, Generation: &generation,
	}
}

// A hard failure after the check-in insert (here: the balance row is
// gone, so the award's balance lock reports NotFound) rolls the whole
// transaction back: no check-in row survives, and a rescan after repair
// lands the check-in and the award together.
func TestRecordScanHardFailureRollsBackCheckIn(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	if _, err := pool.Exec(ctx,
		"delete from point_balances where student_id = $1", fx.studentID); err != nil {
		t.Fatalf("remove balance row: %v", err)
	}
	if _, err := ledger.RecordScan(ctx, recordScanCmd(fx)); err == nil {
		t.Fatal("scan with no balance row passed; want the hard award failure")
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 0 || entries != 0 {
		t.Fatalf("rolled-back scan left rows: checkins=%d entries=%d, want 0/0", checkins, entries)
	}

	if _, err := pool.Exec(ctx,
		"insert into point_balances (student_id, balance) values ($1, 0)", fx.studentID); err != nil {
		t.Fatalf("restore balance row: %v", err)
	}
	recorded, err := ledger.RecordScan(ctx, recordScanCmd(fx))
	if err != nil {
		t.Fatalf("rescan after repair: %v", err)
	}
	if recorded.Already || recorded.Scan.Outcome != ScanAwarded {
		t.Fatalf("rescan: got %+v, want a fresh awarded scan", recorded)
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 1 || entries != 1 {
		t.Fatalf("rescan rows: checkins=%d entries=%d, want 1/1", checkins, entries)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 10 {
		t.Fatalf("balance after rescan: got %d, want the campaign's 10", got)
	}
}

// A skipped award (the campaign pays no scan award) commits the
// check-in alone: the scan stands, no Ledger entry is written, and the
// teacher can award by hand.
func TestRecordScanSkippedCommitsCheckInAlone(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	recorded, err := ledger.RecordScan(ctx, recordScanCmd(fx))
	if err != nil {
		t.Fatalf("skipped scan: %v", err)
	}
	if recorded.Already || recorded.Scan.Outcome != ScanSkipped {
		t.Fatalf("skipped scan: got %+v, want outcome skipped", recorded)
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 1 || entries != 0 {
		t.Fatalf("skipped scan rows: checkins=%d entries=%d, want 1/0", checkins, entries)
	}
}

// A refused award (the campaign limit is already spent) also commits
// the check-in alone, with the refusal named and no second entry.
func TestRecordScanRefusedCommitsCheckInAlone(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	if _, err := ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("setup award: %v", err)
	}
	recorded, err := ledger.RecordScan(ctx, recordScanCmd(fx))
	if err != nil {
		t.Fatalf("refused scan: %v", err)
	}
	if recorded.Already || recorded.Scan.Outcome != ScanRefused {
		t.Fatalf("refused scan: got %+v, want outcome refused", recorded)
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 1 || entries != 1 {
		t.Fatalf("refused scan rows: checkins=%d entries=%d, want 1/1 (setup award only)", checkins, entries)
	}
}

// A duplicate scan reports Already and writes nothing twice: one
// check-in row, one Ledger entry.
func TestRecordScanDuplicateAlreadyNoSecondEntry(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	first, err := ledger.RecordScan(ctx, recordScanCmd(fx))
	if err != nil {
		t.Fatalf("first scan: %v", err)
	}
	if first.Already || first.Scan.Outcome != ScanAwarded {
		t.Fatalf("first scan: got %+v, want a fresh awarded scan", first)
	}
	second, err := ledger.RecordScan(ctx, recordScanCmd(fx))
	if err != nil {
		t.Fatalf("duplicate scan: %v", err)
	}
	if !second.Already {
		t.Fatalf("duplicate scan: got %+v, want Already", second)
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 1 || entries != 1 {
		t.Fatalf("duplicate scan rows: checkins=%d entries=%d, want 1/1", checkins, entries)
	}
}

// The Audited seam itself: a preset created inside the closure whose
// returned audit spec cannot be written (actor id with no user row, so
// the audit foreign key refuses it) rolls the preset back with it. The
// same closure with a real actor commits preset and audit together.
// This is the TestRewardsRejectAuditIsAtomic pattern at the seam the
// sibling services now share.
func TestAuditedPresetCreateRollsBackOnAuditFailure(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	fx := newRaceFixture(t, pool, nil)
	db := store.New(pool)
	ctx := context.Background()
	reason := "Audited preset " + uuid.NewString()[:8]

	count := func() int {
		var n int
		if err := pool.QueryRow(ctx,
			"select count(*) from adjustment_presets where reason = $1", reason).Scan(&n); err != nil {
			t.Fatalf("preset count: %v", err)
		}
		return n
	}
	create := func(actorID uuid.UUID) error {
		return db.Audited(ctx, func(q store.Querier) (*store.AuditSpec, error) {
			row, err := db.Presets().Create(ctx, q, reason, 5, fx.actor.ID)
			if err != nil {
				return nil, err
			}
			return &store.AuditSpec{
				Actor: &actorID, Action: ActPresetCreate, Entity: "adjustment_preset",
				EntityID: strconv.FormatInt(row.ID, 10), Before: nil,
				After: map[string]any{"reason": reason, "points": int32(5), "preset_id": row.ID},
			}, nil
		})
	}

	bogus := uuid.New() // no such user: the audit FK must fail the act
	if err := create(bogus); err == nil {
		t.Fatal("audited preset with unwritable audit row passed; want rollback")
	}
	if got := count(); got != 0 {
		t.Fatalf("presets after failed audit: got %d, want 0 (rolled back with the audit)", got)
	}

	if err := create(fx.actor.ID); err != nil {
		t.Fatalf("audited preset with a real actor: %v", err)
	}
	if got := count(); got != 1 {
		t.Fatalf("presets after good audit: got %d, want 1", got)
	}
}
