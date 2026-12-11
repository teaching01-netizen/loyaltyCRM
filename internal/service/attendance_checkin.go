// The check-in: a scan, a manual entry and a student's own class.
package service

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/store"
)

// CheckIn is the module a scan calls. A code and a signed-in student reach the
// same record through it, so the two doors cannot grant different things.
type CheckIn struct{ deps }

// CheckInOutcome is what a scan did: whether the row already existed, the
// student, and the points the scan earned. A duplicate is free, so the caller
// gets already=true and the UI stays silent: eighteen toasts is noise.
type CheckInOutcome struct {
	Already bool
	Student domain.Student
	Points  *AwardedPoints
	// AwardOutcome names what the scan award did: awarded, skipped (the
	// campaign pays no scan award), refused by the rules, or failed. It is
	// service-internal; the wire keeps saying points or nothing, as today.
	AwardOutcome ScanOutcome
}

// AwardedPoints is the points moment on the student surface.
type AwardedPoints struct {
	Awarded      int32
	Balance      int32
	CampaignName string
}

// ByToken verifies a QR token and records the check-in for a W-code. ip
// throttles guessing (see Capability.AllowScanAttempt); the QR token is
// verified before the throttle is consulted, so the limiter only ever
// sees attempts carrying a live code.
func (a *CheckIn) ByToken(ctx context.Context, token string, wcode string, ip string) (CheckInOutcome, error) {
	tok, session, err := a.capability.ResolveScan(ctx, token)
	if err != nil {
		return CheckInOutcome{}, err
	}

	wcode = domain.NormalizeWCode(wcode)
	if !domain.ValidWCode(wcode) {
		return CheckInOutcome{}, errs.FieldValidation("wcode", "That student number is not valid.")
	}
	if !a.capability.AllowScanAttempt(ip, wcode) {
		return CheckInOutcome{}, errs.RateLimited()
	}

	student, err := a.students.ByWCode(ctx, wcode)
	if err != nil {
		if store.IsNotFound(err) {
			return CheckInOutcome{}, errs.NotEnrolled()
		}
		return CheckInOutcome{}, errs.Internal(err)
	}
	// Uniform with IssueScan: terminated/expired/not-enrolled are one
	// refusal on the unauthenticated scan door.
	if err := a.capability.checkAllowed(student); err != nil {
		return CheckInOutcome{}, errs.NotEnrolled()
	}

	return a.forScan(ctx, tok, *session, student, "qr")
}

// ForStudent is the scan once a student session proved who is holding the
// phone. The number is not in the body, so a scan belongs to the person who
// identified, not to whoever a request names. The student must already be
// proven (Capability.Resolve in the middleware did the allowed-in gate);
// this module judges the QR credential and the enrolment.
func (a *CheckIn) ForStudent(ctx context.Context, token string, student domain.Student) (CheckInOutcome, error) {
	tok, session, err := a.capability.ResolveScan(ctx, token)
	if err != nil {
		return CheckInOutcome{}, err
	}

	return a.forScan(ctx, tok, *session, student, "qr")
}

// forScan records the scan and gives the class points when the campaign
// allows it. Callers prove the student through the Capability module first
// (Resolve for cookie doors, checkAllowed for the W-code door), so the
// terminated/expired refusal happens there, once. A student who is not on
// the course is refused here, not silently recorded.
//
// The enrolment check, the check-in insert and the scan award run in ONE
// transaction: an award refusal or skip commits the check-in alone (the
// teacher awards by hand), but a hard award failure rolls the check-in
// back with it. The previous split -- check-in autocommitted, award in a
// second transaction whose failure was only logged -- left a durable
// check-in with points silently lost and no way to retry: a rescan found
// the row already present and skipped the award. Atomic here means the
// student simply scans again.
func (a *CheckIn) forScan(ctx context.Context, tok qr.Token, session domain.Session, student domain.Student, source string) (CheckInOutcome, error) {
	var outcome CheckInOutcome
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		enrolled, err := a.students.IsEnrolledQ(ctx, tx, session.CourseID, student.ID)
		if err != nil {
			return err
		}
		if !enrolled {
			return errs.NotEnrolled()
		}

		rotation := tok.Rotation
		_, already, err := a.attend.CheckIn(ctx, tx, tok.SessionID, student.ID, source, &rotation, nil, nil)
		if err != nil {
			return err
		}
		outcome = CheckInOutcome{Already: already, Student: student}
		if already {
			return nil
		}

		scan, err := a.ledger.awardScanTx(ctx, tx, tok.SessionID, student.ID)
		if err != nil {
			return err
		}
		outcome.AwardOutcome = scan.Outcome
		if scan.Outcome == ScanAwarded {
			outcome.Points = &AwardedPoints{Awarded: scan.Points, Balance: scan.Balance, CampaignName: scan.CampaignName}
		}
		return nil
	})
	if err != nil {
		return CheckInOutcome{}, errs.As(err)
	}

	if !outcome.Already && a.ledger.pub != nil {
		at := a.now()
		a.ledger.pub.PublishCheckin(CheckinEvent{
			SessionID: tok.SessionID, StudentID: student.ID, WCode: student.WCode,
			FullName: student.DisplayName(), CheckedInAt: &at, Source: "qr",
		})
	}
	return outcome, nil
}

// Manual adds a check-in on a staff member's authority, with a required
// note. This is the correction the Warwick system never offered.
func (a *CheckIn) Manual(ctx context.Context, sessionID int64, studentID uuid.UUID, noteText string, actor domain.User) error {
	if len(noteText) < 3 {
		return errs.FieldValidation("note", "Add a short note saying why.")
	}

	session, err := a.courses.SessionByID(ctx, sessionID)
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("class")
		}
		return errs.Internal(err)
	}

	student, err := a.students.ByID(ctx, studentID)
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("student")
		}
		return errs.Internal(err)
	}
	if !student.IsActive {
		return errs.FieldValidation("student_id",
			"That student is terminated. Reactivate the account before adding a check-in.")
	}

	enrolled, err := a.students.IsEnrolled(ctx, session.CourseID, studentID)
	if err != nil {
		return errs.Internal(err)
	}
	if !enrolled {
		return errs.NotEnrolled()
	}

	// The check-in and its audit row commit together: a manual entry that
	// landed unaudited would be indistinguishable from a scan.
	var already bool
	err = a.db.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		_, already, err = a.attend.CheckIn(ctx, tx, sessionID, studentID, "manual", nil, &actor.ID, &noteText)
		if err != nil {
			return err
		}
		if already {
			return nil
		}
		return note(ctx, tx, &actor.ID, ActCheckInManual, "student", studentID.String(),
			nil, map[string]any{"session_id": sessionID, "note": noteText})
	})
	if err != nil {
		if store.IsCheckViolation(err) {
			return errs.FieldValidation("note", "Add a short note saying why.")
		}
		return errs.Internal(err)
	}
	if already {
		return errs.AlreadyCheckedIn()
	}

	if a.ledger.pub != nil {
		at := a.now()
		a.ledger.pub.PublishCheckin(CheckinEvent{
			SessionID: sessionID, StudentID: studentID, Source: "manual",
			CheckedInAt: &at, AddedBy: actor.FullName, Note: noteText,
		})
	}
	return nil
}

// Undo removes a staff-added check-in. A QR scan cannot be removed
// this way, because a scan is the student's own record.
func (a *CheckIn) Undo(ctx context.Context, sessionID int64, studentID uuid.UUID, actor domain.User) error {
	var removed bool
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		removed, err = a.attend.DeleteCheckIn(ctx, tx, sessionID, studentID)
		if err != nil {
			return err
		}
		if !removed {
			return nil
		}
		return note(ctx, tx, &actor.ID, ActCheckInRemove, "student", studentID.String(),
			map[string]any{"session_id": sessionID}, nil)
	})
	if err != nil {
		return errs.Internal(err)
	}
	if !removed {
		return errs.Conflict("Only a check-in added by staff can be removed.")
	}

	if a.ledger.pub != nil {
		a.ledger.pub.PublishCheckin(CheckinEvent{
			SessionID: sessionID, StudentID: studentID, RemovedBy: actor.FullName,
		})
	}
	return nil
}

// Info is what the student sheet shows before a scan is confirmed.
type CheckInInfo struct {
	CourseName  string
	SessionName string
	ExpiresAt   time.Time
}

// Info resolves a token without recording anything. An expired token is a
// 410 with a sentence the student can act on, not a stack trace.
func (a *CheckIn) Info(ctx context.Context, token string) (CheckInInfo, error) {
	tok, session, err := a.capability.ResolveScan(ctx, token)
	if err != nil {
		return CheckInInfo{}, err
	}

	return CheckInInfo{
		CourseName:  session.CourseName,
		SessionName: session.Name,
		ExpiresAt:   tok.IssuedAt.Add(a.qr.TTL()),
	}, nil
}

// Class is the check-in for a signed-in student, who has no code to scan.
// The session is the capability, so no token is required, and the same rules
// still apply because the check-in is the same record.
func (a *CheckIn) Class(ctx context.Context, sessionID int64, student domain.Student) (CheckInOutcome, error) {
	session, err := a.session(ctx, sessionID)
	if err != nil {
		return CheckInOutcome{}, err
	}
	if !session.IsOpen() {
		return CheckInOutcome{}, errs.SessionClosed()
	}

	rotation, err := a.currentRotation(ctx, sessionID)
	if err != nil {
		return CheckInOutcome{}, errs.Internal(err)
	}

	return a.forScan(ctx, qr.Token{SessionID: sessionID, Rotation: rotation}, session, student, "login")
}
