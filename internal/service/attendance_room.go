// The room: opening a class, its code cycle and the roster it draws.
package service

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
)

// Room is the module a room screen calls. Its interface is the class, its code
// and the rows the teacher reads.
type Room struct{ deps }

// QRPayload is what the room screen draws.
type QRPayload struct {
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
func (a *Room) Open(ctx context.Context, sessionID int64, actor domain.User) (RoomView, error) {
	session, err := a.session(ctx, sessionID)
	if err != nil {
		return RoomView{}, err
	}
	// A closed class can be opened again (the room screen offers exactly
	// that); refusing here strands the teacher with no way back in.
	wasClosed := session.Status == domain.StatusClosed

	// An archived course cannot run a class. The design keeps archived courses
	// visible in admin so they can be restored, but a retired course must not
	// collect attendance.
	active, err := a.courses.CourseIsActive(ctx, sessionID)
	if err != nil {
		return RoomView{}, errs.Internal(err)
	}
	if !active {
		return RoomView{}, errs.Conflict("That course is archived. Restore it before opening the room.")
	}

	if session.Status != domain.StatusLive {
		if err := a.courses.SetSessionStatus(ctx, sessionID, domain.StatusLive, actor.ID); err != nil {
			return RoomView{}, errs.Internal(err)
		}
		session.Status = domain.StatusLive
		a.hub.Publish(sessionID, "session", map[string]any{"status": "live"})
	}

	if wasClosed {
		// A reopened class starts a fresh code cycle: the old rotations
		// are expired or spent, and opening must not resurrect them.
		if _, err := a.db.Pool().Exec(ctx,
			`delete from qr_rotations where session_id = $1`, sessionID); err != nil {
			return RoomView{}, errs.Internal(err)
		}
	}

	if err := a.issueRotation(ctx, sessionID, 0, actor.ID); err != nil {
		return RoomView{}, err
	}

	return a.State(ctx, sessionID)
}

// Close ends a class and invalidates every outstanding token.
func (a *Room) Close(ctx context.Context, sessionID int64, actor domain.User) error {
	if err := a.courses.SetSessionStatus(ctx, sessionID, domain.StatusClosed, actor.ID); err != nil {
		return errs.Internal(err)
	}
	a.hub.Publish(sessionID, "session", map[string]any{
		"status":    "closed",
		"closed_by": actor.FullName,
	})
	return nil
}

// Rotate issues the next code. A cycle that has run its course refuses rather
// than rotating forever, which is how a stale session stays open after class.
func (a *Room) Rotate(ctx context.Context, sessionID int64, actor domain.User) (QRPayload, error) {
	session, err := a.session(ctx, sessionID)
	if err != nil {
		return QRPayload{}, err
	}
	if !session.IsOpen() {
		return QRPayload{}, errs.SessionClosed()
	}

	current, err := a.currentRotation(ctx, sessionID)
	if err != nil {
		return QRPayload{}, errs.Internal(err)
	}

	next := current + 1
	if int(next) >= a.rotations {
		return QRPayload{}, errs.QRExhausted()
	}
	if err := a.issueRotation(ctx, sessionID, next, actor.ID); err != nil {
		return QRPayload{}, err
	}

	payload, err := a.qrPayload(ctx, sessionID, next)
	if err != nil {
		return QRPayload{}, err
	}
	a.hub.Publish(sessionID, "qr", payload)
	return payload, nil
}

// Restart resets the rotation counter after the cycle ran out. The design
// makes this an explicit act: the panel shows a finished state with one button,
// never a silent blank code.
func (a *Room) Restart(ctx context.Context, sessionID int64, actor domain.User) (QRPayload, error) {
	session, err := a.session(ctx, sessionID)
	if err != nil {
		return QRPayload{}, err
	}
	if !session.IsOpen() {
		return QRPayload{}, errs.SessionClosed()
	}

	if _, err := a.db.Pool().Exec(ctx,
		`delete from qr_rotations where session_id = $1`, sessionID); err != nil {
		return QRPayload{}, errs.Internal(err)
	}
	if err := a.issueRotation(ctx, sessionID, 0, actor.ID); err != nil {
		return QRPayload{}, err
	}

	payload, err := a.qrPayload(ctx, sessionID, 0)
	if err != nil {
		return QRPayload{}, err
	}
	a.hub.Publish(sessionID, "qr", payload)
	return payload, nil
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
	roster = withEligibility(session, roster)

	session.CheckedIn = int32(len(checkedIn(roster)))

	// A class that is not open gets no code. Handing one out would let a teacher
	// project a code that the scan endpoint refuses, which is the one state the
	// panel must never be in.
	if !session.IsOpen() {
		return RoomView{Session: session, Roster: roster}, nil
	}

	rotation, err := a.currentRotation(ctx, sessionID)
	if err != nil {
		return RoomView{}, errs.Internal(err)
	}

	payload, err := a.qrPayload(ctx, sessionID, rotation)
	if err != nil {
		return RoomView{}, err
	}

	return RoomView{Session: session, QR: payload, Roster: roster}, nil
}

// issueRotation writes a rotation row and returns nothing, because the token is
// derived from the secret and the index.
func (a *Room) issueRotation(ctx context.Context, sessionID int64, rotation int16, actorID uuid.UUID) error {
	_, err := a.db.Pool().Exec(ctx, `
		insert into qr_rotations (session_id, rotation, expires_at, issued_by)
		values ($1, $2, $3, $4)
		on conflict (session_id, rotation) do nothing`,
		sessionID, rotation, a.now().Add(a.qr.TTL()), actorID)
	if err != nil {
		return errs.Internal(err)
	}
	return nil
}

func (a *deps) currentRotation(ctx context.Context, sessionID int64) (int16, error) {
	var rotation int16
	err := a.db.Pool().QueryRow(ctx, `
		select coalesce(max(rotation), 0) from qr_rotations where session_id = $1`,
		sessionID).Scan(&rotation)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	return rotation, nil
}

func (a *Room) qrPayload(ctx context.Context, sessionID int64, rotation int16) (QRPayload, error) {
	now := a.now()
	token := a.qr.Issue(sessionID, rotation, now)

	svg, err := qr.RenderSVG(token, a.qrSize)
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

// withEligibility fills each row's CanAward from the one rule module. The
// roster query returns the two counts and the session carries the caps, so the
// stepper the room draws and the award the service accepts are the same answer
// to the same question.
func withEligibility(session domain.Session, roster []domain.RosterEntry) []domain.RosterEntry {
	out := make([]domain.RosterEntry, 0, len(roster))
	for _, e := range roster {
		e.CanAward = domain.AwardEligibility(domain.EligibilityRequest{
			Session:                    session,
			SessionIsOpen:              session.IsOpen(),
			AlreadyAwardedThisSession:  e.AwardedThisSession,
			AlreadyAwardedFromCampaign: e.AwardedFromCampaign,
		}).Allowed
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
