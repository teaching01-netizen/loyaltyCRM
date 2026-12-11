package service

import (
	"context"
	"testing"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// rowFor finds one student's row in the room.
func rowFor(t *testing.T, room RoomView, studentID interface{ String() string }) domain.RosterEntry {
	t.Helper()
	for _, e := range room.Roster {
		if e.Student.ID.String() == studentID.String() {
			return e
		}
	}
	t.Fatalf("student %s is not on the roster", studentID)
	return domain.RosterEntry{}
}

// The manual stepper is not bounded by the campaign limit: that limit
// caps the automatic award a scan earns, while points a teacher gives
// deliberately answer to the per-class participation cap. The roster and
// the manual award path ask the same (manual) question, so an enabled
// stepper is still an award the service accepts.
func TestRosterManualAwardIgnoresCampaignLimit(t *testing.T) {
	pool := testdb.Open(t)
	one := int32(1)
	svc := newRaceAttendance(pool)
	fx := newRaceFixture(t, pool, &one)
	ctx := context.Background()

	room, err := svc.Room.State(ctx, fx.sessionID)
	if err != nil {
		t.Fatalf("room: %v", err)
	}
	if row := rowFor(t, room, fx.studentID); !row.CanAward {
		t.Fatalf("a student with no campaign award must be eligible: %+v", row)
	}

	if _, err := raceLedger(pool).AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("first award: %v", err)
	}

	room, err = svc.Room.State(ctx, fx.sessionID)
	if err != nil {
		t.Fatalf("room: %v", err)
	}
	row := rowFor(t, room, fx.studentID)
	if row.AwardedFromCampaign != 1 {
		t.Fatalf("the campaign count: got %d, want 1", row.AwardedFromCampaign)
	}
	if !row.CanAward {
		t.Fatalf("the manual stepper must stay enabled past the campaign limit (no class cap set): %+v", row)
	}

	if _, err := raceLedger(pool).AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("manual award past the campaign limit: %v", err)
	}
}

// The per-class cap is the other half: the row must agree with a full class,
// and it must agree with a class that still has room.
func TestRosterEligibilityFollowsTheClassCap(t *testing.T) {
	pool := testdb.Open(t)
	svc := newRaceAttendance(pool)
	fx := newRaceFixture(t, pool, nil)
	ctx := context.Background()

	ten := int32(10)
	if _, err := pool.Exec(ctx, `
		update courses set limit_participation_points = $2
		where id = (select course_id from attendance_sessions where id = $1)`,
		fx.sessionID, ten); err != nil {
		t.Fatalf("class cap: %v", err)
	}

	room, err := svc.Room.State(ctx, fx.sessionID)
	if err != nil {
		t.Fatalf("room: %v", err)
	}
	if !rowFor(t, room, fx.studentID).CanAward {
		t.Fatal("a student with no class points must be eligible")
	}

	if _, err := raceLedger(pool).AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("award: %v", err)
	}

	room, err = svc.Room.State(ctx, fx.sessionID)
	if err != nil {
		t.Fatalf("room: %v", err)
	}
	if rowFor(t, room, fx.studentID).CanAward {
		t.Fatal("the roster offers a stepper for a student at the class cap")
	}

	_, err = raceLedger(pool).AwardClass(ctx, fx.sessionID, fx.studentID, 1, fx.actor)
	if e := errs.As(err); e.Code != errs.CodeLimitReached {
		t.Fatalf("the award past the class cap: got %v, want LIMIT_REACHED", err)
	}
}

// Asked directly, the Eligibility module must give the roster's answer. The
// agreement property lives in the module now; this test crosses its interface
// instead of trusting callers to assemble the same counts.
func TestEligibilityModuleAgreesWithRoster(t *testing.T) {
	pool := testdb.Open(t)
	one := int32(1)
	svc := newRaceAttendance(pool)
	fx := newRaceFixture(t, pool, &one)
	ctx := context.Background()
	elig := testEligibility(store.New(pool))

	session, err := store.NewCourses(pool).CourseSessionsForAward(ctx, pool, fx.sessionID)
	if err != nil {
		t.Fatalf("session: %v", err)
	}

	assertAgreement := func(wantAllowed bool) {
		t.Helper()
		thisSession, fromCampaign, err := elig.CountsForClassAward(ctx, pool, session, fx.studentID)
		if err != nil {
			t.Fatalf("counts: %v", err)
		}
		decision := elig.DecideManualClassAward(session, thisSession, fromCampaign, 1)
		room, err := svc.Room.State(ctx, fx.sessionID)
		if err != nil {
			t.Fatalf("room: %v", err)
		}
		if row := rowFor(t, room, fx.studentID); row.CanAward != decision.Allowed {
			t.Fatalf("roster %v disagrees with module %+v (counts %d/%d)", row.CanAward, decision, thisSession, fromCampaign)
		}
		if decision.Allowed != wantAllowed {
			t.Fatalf("decision: got %+v, want allowed=%v", decision, wantAllowed)
		}
	}

	assertAgreement(true)
	if _, err := raceLedger(pool).AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("award: %v", err)
	}
	// Manual door: the campaign limit (one) is spent by the award above,
	// but with no class cap the manual question still answers yes, and the
	// roster agrees with it.
	assertAgreement(true)
}

// The Campaign limit for a class award is per Session: exhausting it in one
// class does not block the next class of the same course and Campaign, and
// exhausting it there blocks again. This is the scan door's rule
// (DecideClassAward); the manual door is bounded by the class cap instead
// (see TestRosterManualAwardIgnoresCampaignLimit).
func TestCampaignLimitIsPerSession(t *testing.T) {
	pool := testdb.Open(t)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ctx := context.Background()
	elig := testEligibility(store.New(pool))

	if _, err := raceLedger(pool).AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("first award: %v", err)
	}

	var sessionB int64
	if err := pool.QueryRow(ctx, `
		insert into attendance_sessions (course_id, campaign_id, seq, name, status)
		values ($1, $2, 2, 'Race class B', 'live') returning id`,
		fx.courseID, fx.campaignID).Scan(&sessionB); err != nil {
		t.Fatalf("session B: %v", err)
	}

	sessA, err := store.NewCourses(pool).CourseSessionsForAward(ctx, pool, fx.sessionID)
	if err != nil {
		t.Fatalf("session A: %v", err)
	}
	thisA, fromA, err := elig.CountsForClassAward(ctx, pool, sessA, fx.studentID)
	if err != nil {
		t.Fatalf("counts A: %v", err)
	}
	if d := elig.DecideClassAward(sessA, thisA, fromA, 10); d.Allowed || d.Code != "ALREADY_AWARDED" {
		t.Fatalf("scan decision in exhausted session A: got %+v, want ALREADY_AWARDED", d)
	}

	sessB, err := store.NewCourses(pool).CourseSessionsForAward(ctx, pool, sessionB)
	if err != nil {
		t.Fatalf("session B load: %v", err)
	}
	thisB, fromB, err := elig.CountsForClassAward(ctx, pool, sessB, fx.studentID)
	if err != nil {
		t.Fatalf("counts B: %v", err)
	}
	if d := elig.DecideClassAward(sessB, thisB, fromB, 10); !d.Allowed {
		t.Fatalf("scan decision in fresh session B: got %+v, want allowed (limit resets per session)", d)
	}
}

// A Correction reverses Balance but does not reopen eligibility: the
// corrected award still counts toward the Campaign limit.
func TestCorrectionDoesNotReopenEligibility(t *testing.T) {
	pool := testdb.Open(t)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ctx := context.Background()
	db := store.New(pool)
	ledger := testLedger(db, nil)
	elig := testEligibility(db)

	res, err := ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	if res.Balance != 10 {
		t.Fatalf("balance after award: got %d, want 10", res.Balance)
	}

	if _, err := ledger.Correct(ctx, res.EntryID, "test correction", fx.actor); err != nil {
		t.Fatalf("correct: %v", err)
	}
	var balance int32
	if err := pool.QueryRow(ctx, `select balance from point_balances where student_id = $1`, fx.studentID).Scan(&balance); err != nil {
		t.Fatalf("balance row: %v", err)
	}
	if balance != 0 {
		t.Fatalf("balance after correction: got %d, want 0", balance)
	}

	session, err := store.NewCourses(pool).CourseSessionsForAward(ctx, pool, fx.sessionID)
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	thisSession, fromCampaign, err := elig.CountsForClassAward(ctx, pool, session, fx.studentID)
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if fromCampaign != 1 {
		t.Fatalf("campaign count after correction: got %d, want 1", fromCampaign)
	}
	if decision := elig.DecideClassAward(session, thisSession, fromCampaign, 10); decision.Allowed || decision.Code != "ALREADY_AWARDED" {
		t.Fatalf("decision after correction: got %+v, want ALREADY_AWARDED", decision)
	}

	// The manual door is bounded by the class cap, not the campaign limit,
	// so the teacher can award again after a correction; the scan door
	// (asserted above) still counts the corrected award.
	if _, err := ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("manual re-award after correction: %v", err)
	}
}
