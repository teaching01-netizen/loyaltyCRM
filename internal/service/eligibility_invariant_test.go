package service

import (
	"context"
	"testing"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/testdb"
)

// Eligibility is one rule on every surface that shows it (GLOSSARY): for
// every combination of class state, check-in and account state, the roster's
// can_award and the award write path must agree. This test crosses the two
// real surfaces on a database rather than trusting either side's copy of the
// rule. It would fail before the rule moved into domain.EvaluateAward on two
// cells: a closed class offered no stepper for a student who never checked in
// while the write path accepted the award, and an expired student's row said
// can_award while the write path refused it.
func TestRosterAndAwardAgreeOnEligibility(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	ctx := context.Background()

	statuses := []domain.SessionStatus{domain.StatusLive, domain.StatusClosed, domain.StatusScheduled}
	for _, status := range statuses {
		for _, checkedIn := range []bool{false, true} {
			for _, expired := range []bool{false, true} {
				name := string(status)
				if checkedIn {
					name += "/checked-in"
				} else {
					name += "/no-check-in"
				}
				if expired {
					name += "/expired"
				} else {
					name += "/active"
				}
				t.Run(name, func(t *testing.T) {
					fx := newRaceFixture(t, pool, nil)
					if _, err := pool.Exec(ctx, `update attendance_sessions set status = $2 where id = $1`, fx.sessionID, string(status)); err != nil {
						t.Fatalf("set status: %v", err)
					}
					if expired {
						if _, err := pool.Exec(ctx, `update students set expires_at = now() - interval '1 hour' where id = $1`, fx.studentID); err != nil {
							t.Fatalf("expire student: %v", err)
						}
					}
					if checkedIn {
						if _, err := pool.Exec(ctx, `
							insert into checkins (session_id, student_id, source, actor_id, note)
							values ($1, $2, 'manual', $3, 'eligibility matrix fixture')`,
							fx.sessionID, fx.studentID, fx.actor.ID); err != nil {
							t.Fatalf("check in: %v", err)
						}
					}

					room := newRaceAttendance(pool).Room
					view, err := room.State(ctx, fx.sessionID)
					if err != nil {
						t.Fatalf("room state: %v", err)
					}
					row := rowFor(t, view, fx.studentID)

					_, awardErr := raceLedger(pool).AwardClass(ctx, fx.sessionID, fx.studentID, 1, fx.actor)
					if row.CanAward != (awardErr == nil) {
						t.Fatalf("roster says can_award=%v but the award returned %v", row.CanAward, awardErr)
					}

					// Pin the refusal's code too, so "agree" cannot mean
					// "both refuse for the wrong reason".
					want := ""
					switch {
					case status != domain.StatusLive && status != domain.StatusClosed:
						want = string(errs.CodeSessionClosed)
					case expired:
						want = string(errs.CodeNotEnrolled)
					case status == domain.StatusClosed && !checkedIn:
						want = string(errs.CodeNotCheckedIn)
					}
					if want == "" {
						if awardErr != nil {
							t.Fatalf("eligible student refused: %v", awardErr)
						}
						return
					}
					if awardErr == nil {
						t.Fatalf("want %s, award succeeded", want)
					}
					if got := string(errs.As(awardErr).Code); got != want {
						t.Fatalf("refusal code: got %s (%v), want %s", got, awardErr, want)
					}
				})
			}
		}
	}
}
