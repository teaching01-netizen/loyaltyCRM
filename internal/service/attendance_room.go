// The room: opening a class, its code cycle and the roster it draws.
package service

import (
	"context"
	"time"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/store"
)

// Room is the module a room screen calls. Its interface is the class, its code
// and the rows the teacher reads.
type Room struct{ deps }

type checkInOriginKey struct{}
type rotationExpectationKey struct{}

// WithRotationExpiry binds a projector refresh to the displayed rotation.
func WithRotationExpiry(ctx context.Context, expiry time.Time) context.Context {
	return context.WithValue(ctx, rotationExpectationKey{}, expiry)
}

// WithCheckInOrigin supplies the student site for QR codes issued in this request.
func WithCheckInOrigin(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, checkInOriginKey{}, origin)
}

// QRPayload is what the room screen draws.
type QRPayload struct {
	Paused             bool      `json:"paused,omitempty"`
	Rotation           int16     `json:"rotation"`
	SVG                string    `json:"svg"`
	Token              string    `json:"token"`
	IssuedAt           time.Time `json:"issued_at"`
	ExpiresAt          time.Time `json:"expires_at"`
	RotationsRemaining int       `json:"rotations_remaining"`
	CycleExhausted     bool      `json:"cycle_exhausted"`
}

// RoomView is the whole screen in one payload: session, code and roster.
type RoomView struct {
	Session domain.Session
	QR      QRPayload
	Roster  []domain.RosterEntry
}

// Open starts a class and issues the first rotation. Idempotent: opening a
// live room returns the current state instead of an error.
//
// The whole transition runs in one transaction under the session row lock
// (finding 08): the locked re-read decides wasClosed and the archived
// check, status/rotation writes commit together, and the live event is
// published only after commit -- a scan racing the open either lands
// entirely before it or re-reads the new state after it.
func (a *Room) Open(ctx context.Context, sessionID int64, actor domain.User) (RoomView, error) {
	if !actor.Can(domain.PermClassAttendance) {
		return RoomView{}, errs.Forbidden("You do not have access to this part of the system.")
	}
	publishLive := false
	err := a.db.InTx(ctx, func(q store.Querier) error {
		locked, err := a.attend.LockSession(ctx, q, sessionID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("class")
			}
			return err
		}
		// An archived course cannot run a class. The design keeps archived
		// courses visible in admin so they can be restored, but a retired
		// course must not collect attendance.
		if locked.Status == domain.StatusCancelled {
			return errs.Conflict("A cancelled class cannot be opened.")
		}
		if !locked.CourseIsActive {
			return errs.Conflict("That course is archived. Restore it before opening the room.")
		}
		if locked.Status != domain.StatusLive {
			if err := a.attend.SetSessionStatusQ(ctx, q, sessionID, domain.StatusLive, actor.ID); err != nil {
				return err
			}
			publishLive = true
		}
		if locked.Status == domain.StatusClosed {
			// A reopened class starts a fresh code cycle: bump the cycle
			// generation atomically under the lock (finding 09) so every
			// token from the old cycle -- same rotation, same second --
			// is stale forever, then drop the old rotations.
			if _, err := a.attend.BumpSessionGenerationQ(ctx, q, sessionID); err != nil {
				return err
			}
			if err := a.attend.DeleteRotationsQ(ctx, q, sessionID); err != nil {
				return err
			}
		}
		return a.attend.InsertRotationQ(ctx, q, sessionID, 0, a.now().Add(a.qr.TTL()), actor.ID)
	})
	if err != nil {
		return RoomView{}, errs.As(err)
	}
	if publishLive {
		a.hub.Publish(sessionID, "session", map[string]any{"status": "live"})
	}
	return a.State(ctx, sessionID)
}

// Close ends a class and invalidates every outstanding token. The status
// stamp commits under the session row lock (finding 08) -- the same lock a
// scan holds -- and the closed event publishes only after commit, so a
// scan in flight either committed whole before the close or refuses
// against the closed state it re-reads.
func (a *Room) Close(ctx context.Context, sessionID int64, actor domain.User) error {
	if !actor.Can(domain.PermClassAttendance) {
		return errs.Forbidden("You do not have access to this part of the system.")
	}
	err := a.db.InTx(ctx, func(q store.Querier) error {
		locked, err := a.attend.LockSession(ctx, q, sessionID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("class")
			}
			return err
		}
		if locked.Status == domain.StatusCancelled {
			return errs.Conflict("A cancelled class cannot be closed.")
		}
		if locked.QRPaused {
			if err := store.SetQRPaused(ctx, q, sessionID, false); err != nil {
				return err
			}
		}
		return a.attend.SetSessionStatusQ(ctx, q, sessionID, domain.StatusClosed, actor.ID)
	})
	if err != nil {
		return errs.As(err)
	}
	a.hub.Publish(sessionID, "session", map[string]any{
		"status":    "closed",
		"closed_by": actor.FullName,
	})
	return nil
}

// Rotate issues the next code. A cycle that has run its course refuses rather
// than rotating forever, which is how a stale session stays open after class.
// The rotation read, the exhaustion check and the insert run in one
// transaction under the session row lock (finding 08), so two concurrent
// rotates cannot both compute the same "next", and a scan in flight is not
// judged against a rotation that changed under it. The QR event publishes
// only after commit.
func (a *Room) Rotate(ctx context.Context, sessionID int64, actor domain.User) (QRPayload, error) {
	if !actor.Can(domain.PermClassAttendance) {
		return QRPayload{}, errs.Forbidden("You do not have access to this part of the system.")
	}
	var next int16
	var generation int64
	err := a.db.InTx(ctx, func(q store.Querier) error {
		locked, err := a.attend.LockSession(ctx, q, sessionID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("class")
			}
			return err
		}
		if locked.Status != domain.StatusLive {
			return errs.SessionClosed()
		}
		if locked.QRPaused {
			return errs.Conflict("QR check-in is paused. Resume it first.")
		}
		current, err := a.attend.CurrentRotationQ(ctx, q, sessionID)
		if err != nil {
			return err
		}
		if expiry, ok := ctx.Value(rotationExpectationKey{}).(time.Time); ok {
			var matches bool
			if err := q.QueryRow(ctx, `select exists(select 1 from qr_rotations where session_id=$1 and rotation=$2 and expires_at=$3)`, sessionID, current, expiry).Scan(&matches); err != nil {
				return err
			}
			if !matches {
				return errs.Conflict("The code changed. Refresh the room.")
			}
		}
		candidate := current + 1
		if int(candidate) >= a.rotations {
			return errs.QRExhausted()
		}
		next = candidate
		generation = locked.Generation
		return a.attend.InsertRotationQ(ctx, q, sessionID, next, a.now().Add(a.qr.TTL()), actor.ID)
	})
	if err != nil {
		return QRPayload{}, errs.As(err)
	}
	payload, err := a.qrPayload(ctx, sessionID, next, generation)
	if err != nil {
		return QRPayload{}, err
	}
	a.hub.Publish(sessionID, "qr", payload)
	return payload, nil
}

// Restart resets the rotation counter after the cycle ran out. The design
// makes this an explicit act: the panel shows a finished state with one button,
// never a silent blank code. Delete + reissue run in one transaction under
// the session row lock (finding 08); the QR event publishes after commit.
func (a *Room) Restart(ctx context.Context, sessionID int64, actor domain.User) (QRPayload, error) {
	if !actor.Can(domain.PermClassAttendance) {
		return QRPayload{}, errs.Forbidden("You do not have access to this part of the system.")
	}
	var generation int64
	err := a.db.InTx(ctx, func(q store.Querier) error {
		locked, err := a.attend.LockSession(ctx, q, sessionID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("class")
			}
			return err
		}
		if locked.Status != domain.StatusLive {
			return errs.SessionClosed()
		}
		if locked.QRPaused {
			if err := store.SetQRPaused(ctx, q, sessionID, false); err != nil {
				return err
			}
		}
		// Restart-with-rotation-reset starts a new cycle (finding 09):
		// bump the generation under the lock so codes from the spent
		// cycle can never validate against rotation 0 again.
		bumped, err := a.attend.BumpSessionGenerationQ(ctx, q, sessionID)
		if err != nil {
			return err
		}
		generation = bumped
		if err := a.attend.DeleteRotationsQ(ctx, q, sessionID); err != nil {
			return err
		}
		return a.attend.InsertRotationQ(ctx, q, sessionID, 0, a.now().Add(a.qr.TTL()), actor.ID)
	})
	if err != nil {
		return QRPayload{}, errs.As(err)
	}
	payload, err := a.qrPayload(ctx, sessionID, 0, generation)
	if err != nil {
		return QRPayload{}, err
	}
	a.hub.Publish(sessionID, "qr", payload)
	return payload, nil
}

// Pause ends the current cycle under the scan lock, leaving the class live.
func (a *Room) Pause(ctx context.Context, sessionID int64, actor domain.User) error {
	if !actor.Can(domain.PermClassAttendance) {
		return errs.Forbidden("You do not have access to this part of the system.")
	}
	err := a.db.InTx(ctx, func(q store.Querier) error {
		locked, err := a.attend.LockSession(ctx, q, sessionID)
		if store.IsNotFound(err) {
			return errs.NotFound("class")
		}
		if err != nil {
			return err
		}
		if locked.Status != domain.StatusLive {
			return errs.SessionClosed()
		}
		if locked.QRPaused {
			return nil
		}
		if _, err = a.attend.BumpSessionGenerationQ(ctx, q, sessionID); err != nil {
			return err
		}
		return store.SetQRPaused(ctx, q, sessionID, true)
	})
	if err != nil {
		return errs.As(err)
	}
	a.hub.Publish(sessionID, "qr", QRPayload{Paused: true})
	return nil
}

// State returns the session, its current code and the roster.
func (a *Room) State(ctx context.Context, sessionID int64) (RoomView, error) {
	session, err := a.session(ctx, sessionID)
	if err != nil {
		return RoomView{}, err
	}

	roster, err := a.attend.Roster(ctx, sessionID)
	if err != nil {
		return RoomView{}, errs.Internal(err)
	}
	roster = a.withEligibility(session, roster)

	session.CheckedIn = int32(len(checkedIn(roster)))

	// A class that is not open gets no code. Handing one out would let a teacher
	// project a code that the scan endpoint refuses, which is the one state the
	// panel must never be in.
	if !session.IsOpen() {
		return RoomView{Session: session, Roster: roster}, nil
	}

	// One snapshot statement: a restart landing between two reads must
	// never pair the new generation with the old cycle's rotation.
	rotation, generation, err := a.attend.RotationState(ctx, sessionID)
	if err != nil {
		return RoomView{}, errs.Internal(err)
	}

	if rotation == store.PausedRotation {
		return RoomView{Session: session, QR: QRPayload{Paused: true}, Roster: roster}, nil
	}
	payload, err := a.qrPayload(ctx, sessionID, rotation, generation)
	if err != nil {
		return RoomView{}, err
	}

	return RoomView{Session: session, QR: payload, Roster: roster}, nil
}

func (a *Room) qrPayload(ctx context.Context, sessionID int64, rotation int16, generation int64) (QRPayload, error) {
	now := a.now()
	if clock, ok := a.attend.(interface {
		RotationExpiry(context.Context, int64, int16, int64) (time.Time, error)
	}); ok {
		expiry, err := clock.RotationExpiry(ctx, sessionID, rotation, generation)
		if err != nil && !store.IsNotFound(err) {
			return QRPayload{}, err
		}
		if err == nil {
			now = expiry.Add(-a.qr.TTL())
		}
	}
	token := a.qr.IssueWithGeneration(sessionID, generation, rotation, now)

	origin, _ := ctx.Value(checkInOriginKey{}).(string)
	svg, err := qr.RenderSVG(origin+"/checkin/"+token, a.qrSize)
	if err != nil {
		return QRPayload{}, errs.Internal(err)
	}

	remaining := a.rotations - int(rotation) - 1
	if remaining < 0 {
		remaining = 0
	}

	return QRPayload{
		Rotation:           rotation,
		SVG:                svg,
		Token:              token,
		IssuedAt:           now,
		ExpiresAt:          now.Add(a.qr.TTL()),
		RotationsRemaining: remaining,
		CycleExhausted:     remaining == 0,
	}, nil
}

// withEligibility fills each row's CanAward from the Eligibility module. The
// roster query returns the two counts (campaign count scoped to this
// Session) and the session and student carry the rest of the facts — checked
// in, active and unexpired — so the stepper the room draws and the award the
// service accepts are the same answer to the same question. The stepper is
// the manual door in every state, so it asks the manual question; the closed
// class's checked-in requirement is the domain rule, not a second copy here.
func (a *Room) withEligibility(session domain.Session, roster []domain.RosterEntry) []domain.RosterEntry {
	now := a.now()
	out := make([]domain.RosterEntry, 0, len(roster))
	for _, e := range roster {
		e.CanAward = a.eligibility.DecideManualClassAward(
			session, e.AwardedThisSession, e.AwardedFromCampaign, 1,
			e.CheckedIn, e.Student.BlockedAt(now)).Allowed
		out = append(out, e)
	}
	return out
}

func checkedIn(roster []domain.RosterEntry) []domain.RosterEntry {
	out := make([]domain.RosterEntry, 0, len(roster))
	for _, e := range roster {
		if e.CheckedIn {
			out = append(out, e)
		}
	}
	return out
}
