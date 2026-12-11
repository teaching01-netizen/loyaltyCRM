package service

import (
	"context"
	"time"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/realtime"
	"github.com/warwick/checkin/internal/store"
)

// deps is what the four class modules share: the store, the stream and the
// clock. It is one value copied into each module, so a test swapping the clock
// swaps it for all of them.
type deps struct {
	courses     *store.Courses
	students    *store.Students
	attend      *store.Attendance
	points      *store.Points
	db          *store.Store
	hub         *realtime.Hub
	audit       *Audit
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

// NewAttendance wires the class modules over one store. Check-in gives class
// points through the Ledger module: the scan and the teacher's stepper reach
// the same write path, not two.
func NewAttendance(db *store.Store, hub *realtime.Hub, gen *qr.Generator, rotations, qrSize int, ledger *Ledger, capability *Capability) *Attendance {
	d := deps{
		courses:     store.NewCourses(db.Pool()),
		students:    store.NewStudents(db.Pool()),
		attend:      store.NewAttendance(db.Pool()),
		points:      store.NewPoints(db.Pool()),
		db:          db,
		hub:         hub,
		audit:       NewAudit(db),
		eligibility: NewEligibility(db),
		capability:  capability,
		qr:          gen,
		now:         time.Now,
		rotations:   rotations,
		qrSize:      qrSize,
	}
	d.ledger = ledger

	return &Attendance{
		Room:     &Room{d},
		CheckIn:  &CheckIn{d},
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
