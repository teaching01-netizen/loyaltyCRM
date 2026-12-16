package service

import (
	"context"
	"testing"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// TestAwardClassAfterClose pins the manual door after the class ends: a
// teacher can still give participation points from the kept roster, the
// campaign limit (one, already spent by the first award) does not bind
// the manual award, and the per-class participation cap still does. A
// student who never checked in is refused first: attendance is what the
// kept roster awards for, and the roster's stepper says the same. The
// scan door's refusal on a closed class is pinned in the domain rules
// tests (EvaluateAward without Manual). DB-backed: skips without
// TEST_DATABASE_URL.
func TestAwardClassAfterClose(t *testing.T) {
	pool := testdb.Open(t)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one) // attendance campaign, limit 1 per student
	ctx := context.Background()
	a := newRaceAttendance(pool)
	ledger := testLedger(store.New(pool), nil)

	if _, err := pool.Exec(ctx, `update attendance_sessions set status='closed' where id=$1`, fx.sessionID); err != nil {
		t.Fatalf("close session: %v", err)
	}

	// Closed and never checked in: the award is refused, exactly as the
	// roster's can_award says.
	_, err := ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 1, fx.actor)
	if e := errs.As(err); e.Code != errs.CodeNotCheckedIn {
		t.Fatalf("award after close without a check-in: got %v, want NOT_CHECKED_IN", err)
	}

	// A manual check-in records attendance; the kept roster can award now.
	if err := a.CheckIn.Manual(ctx, fx.sessionID, fx.studentID, "present, marked after class", fx.actor); err != nil {
		t.Fatalf("manual check-in after close: %v", err)
	}

	res, err := ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 1, fx.actor)
	if err != nil {
		t.Fatalf("award after close: %v", err)
	}
	if res.Balance != 1 {
		t.Fatalf("balance = %d, want 1", res.Balance)
	}

	// The campaign limit is spent, but it bounds the automatic award, not
	// the teacher's manual participation points.
	res, err = ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 1, fx.actor)
	if err != nil {
		t.Fatalf("second manual award after close: %v", err)
	}
	if res.Balance != 2 {
		t.Fatalf("balance = %d, want 2", res.Balance)
	}

	// The per-class participation cap still binds after close.
	if _, err := pool.Exec(ctx, `update courses set limit_participation_points = 2 where id = $1`, fx.courseID); err != nil {
		t.Fatalf("set class cap: %v", err)
	}
	_, err = ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 1, fx.actor)
	if e := errs.As(err); e.Code != errs.CodeLimitReached {
		t.Fatalf("award past the class cap: got %v, want LIMIT_REACHED", err)
	}
}
