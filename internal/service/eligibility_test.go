package service

import (
	"context"
	"testing"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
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

// The campaign limit is the case the roster query got wrong: it counted the
// class award but never the campaign limit, so a checked-in student on a
// limit-one attendance campaign kept an enabled stepper whose award the service
// then refused. The row and the award must answer one rule.
func TestRosterEligibilityFollowsTheCampaignLimit(t *testing.T) {
	pool := testPool(t)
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

	if _, err := svc.Award.Class(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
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
	if row.CanAward {
		t.Fatalf("the roster offers a stepper at the campaign limit: %+v", row)
	}

	_, err = svc.Award.Class(ctx, fx.sessionID, fx.studentID, 10, fx.actor)
	if e := errs.As(err); e.Code != errs.CodeAlreadyAwarded {
		t.Fatalf("the award past the limit: got %v, want ALREADY_AWARDED", err)
	}
}

// The per-class cap is the other half: the row must agree with a full class,
// and it must agree with a class that still has room.
func TestRosterEligibilityFollowsTheClassCap(t *testing.T) {
	pool := testPool(t)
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

	if _, err := svc.Award.Class(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("award: %v", err)
	}

	room, err = svc.Room.State(ctx, fx.sessionID)
	if err != nil {
		t.Fatalf("room: %v", err)
	}
	if rowFor(t, room, fx.studentID).CanAward {
		t.Fatal("the roster offers a stepper for a student at the class cap")
	}

	_, err = svc.Award.Class(ctx, fx.sessionID, fx.studentID, 1, fx.actor)
	if e := errs.As(err); e.Code != errs.CodeLimitReached {
		t.Fatalf("the award past the class cap: got %v, want LIMIT_REACHED", err)
	}
}
