package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/store"
)

// SessionPublisher is the seam the room publishes session and QR events
// through. *realtime.Hub satisfies it. (The generic Publish, not
// EventPublisher's PublishCheckin, because room events carry session maps
// and QR payloads, not check-in events.)
type SessionPublisher interface {
	Publish(sessionID int64, topic string, payload any)
}

// Consumer interfaces for the class modules: exactly the repository
// methods they call, copied from the store repositories.
// Session status and course-active reads moved under the room
// transactions (finding 08): LockedSession carries both, stamped by
// attendanceRepo's transactional methods.
type attendanceCourses interface {
	SessionByID(ctx context.Context, id int64) (domain.Session, error)
}

type attendanceStudents interface {
	ByID(ctx context.Context, id uuid.UUID) (domain.Student, error)
	ByWCode(ctx context.Context, wcode string) (domain.Student, error)
	IsEnrolled(ctx context.Context, courseID int64, studentID uuid.UUID) (bool, error)
	IsEnrolledQ(ctx context.Context, q store.Querier, courseID int64, studentID uuid.UUID) (bool, error)
}

type attendanceRepo interface {
	CheckIn(ctx context.Context, q store.Querier, sessionID int64, studentID uuid.UUID, source string, rotation *int16, actorID *uuid.UUID, note *string) (int64, bool, error)
	DeleteCheckIn(ctx context.Context, q store.Querier, sessionID int64, studentID uuid.UUID) (bool, error)
	Roster(ctx context.Context, sessionID int64) ([]domain.RosterEntry, error)
	AbsenceNotes(ctx context.Context, sessionID int64) (map[uuid.UUID]store.AbsenceNote, error)
	UpsertAbsenceNote(ctx context.Context, sessionID int64, studentID uuid.UUID, note string, actorID uuid.UUID) error
	CurrentRotation(ctx context.Context, sessionID int64) (int16, error)
	DeleteRotations(ctx context.Context, sessionID int64) error
	InsertRotation(ctx context.Context, sessionID int64, rotation int16, expiresAt time.Time, actorID uuid.UUID) error
	// Transactional session transitions (finding 08): the room locks the
	// session row, then stamps status/rotations inside the same tx.
	ShareSession(ctx context.Context, q store.Querier, sessionID int64) (store.SessionLock, error)
	LockSession(ctx context.Context, q store.Querier, sessionID int64) (store.SessionLock, error)
	SetSessionStatusQ(ctx context.Context, q store.Querier, id int64, status domain.SessionStatus, actorID any) error
	CurrentRotationQ(ctx context.Context, q store.Querier, sessionID int64) (int16, error)
	DeleteRotationsQ(ctx context.Context, q store.Querier, sessionID int64) error
	InsertRotationQ(ctx context.Context, q store.Querier, sessionID int64, rotation int16, expiresAt time.Time, actorID uuid.UUID) error
	BumpSessionGenerationQ(ctx context.Context, q store.Querier, sessionID int64) (int64, error)
	RotationState(ctx context.Context, sessionID int64) (int16, int64, error)
}

// attendanceAuditer is the class modules' transaction seam: audited
// transactions plus pool reads outside one. *store.Store satisfies it.
type attendanceAuditer interface {
	store.Querier
	Audited(ctx context.Context, fn func(q store.Querier) (*store.AuditSpec, error)) error
	InTx(ctx context.Context, fn func(q store.Querier) error) error
}

// deps is what the four class modules share: the store, the stream and the
// clock. It is one value copied into each module, so a test swapping the clock
// swaps it for all of them.
type deps struct {
	courses     attendanceCourses
	students    attendanceStudents
	attend      attendanceRepo
	db          attendanceAuditer
	hub         SessionPublisher
	ledger      *Ledger
	eligibility *Eligibility
	capability  *Capability
	qr          *qr.Generator
	now         func() time.Time
	rotations   int
	qrSize      int
}

// Attendance is the class use cases: the room, the check-in and the absences.
// A caller names the module it means, so the 17-method interface became three
// of two to six methods, and a change to an award outcome no longer passes a
// reader through the QR cycle. Awards write through the Ledger module, which
// callers reach directly.
type Attendance struct {
	Room     *Room
	CheckIn  *CheckIn
	Absences *Absences
}

// NewAttendance wires the class modules over injected repositories. Check-in gives class
// points through the Ledger module: the scan and the teacher's stepper reach
// the same write path, not two.
func NewAttendance(tx attendanceAuditer, courses attendanceCourses, students attendanceStudents, attend attendanceRepo, eligibility *Eligibility, hub SessionPublisher, pub EventPublisher, gen *qr.Generator, rotations, qrSize int, ledger *Ledger, capability *Capability) *Attendance {
	d := deps{
		courses:     courses,
		students:    students,
		attend:      attend,
		db:          tx,
		hub:         hub,
		eligibility: eligibility,
		capability:  capability,
		qr:          gen,
		now:         time.Now,
		rotations:   rotations,
		qrSize:      qrSize,
	}
	d.ledger = ledger

	return &Attendance{
		Room:     &Room{d},
		CheckIn:  &CheckIn{deps: d, pub: pub},
		Absences: &Absences{d},
	}
}

// session loads a class and turns a missing row into the sentence a caller can
// show. Every module opens a class, so this is one function rather than six
// copies of the same four lines.
func (a *deps) session(ctx context.Context, sessionID int64) (domain.Session, error) {
	session, err := a.courses.SessionByID(ctx, sessionID)
	if err != nil {
		if store.IsNotFound(err) {
			return domain.Session{}, errs.NotFound("class")
		}
		return domain.Session{}, errs.Internal(err)
	}
	return session, nil
}
