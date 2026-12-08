// The check-in: a scan, a manual entry and a student's own class.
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
}

// ByToken verifies a QR token and records the check-in for a W-code.
func (a *CheckIn) ByToken(ctx context.Context, token string, wcode string) (CheckInOutcome, error) {
	tok, err := a.qr.Verify(token, a.now())
	if err != nil {
		return CheckInOutcome{}, err
	}

	session, err := a.sessionForScan(ctx, tok)
	if err != nil {
		return CheckInOutcome{}, err
	}

	wcode = domain.NormalizeWCode(wcode)
	if !domain.ValidWCode(wcode) {
		return CheckInOutcome{}, errs.FieldValidation("wcode", "That student number is not valid.")
	}

	student, err := a.students.ByWCode(ctx, wcode)
	if err != nil {
		if store.IsNotFound(err) {
			return CheckInOutcome{}, errs.NotEnrolled()
		}
		return CheckInOutcome{}, errs.Internal(err)
	}

	return a.forScan(ctx, tok, session, student, "qr")
}

// ForStudent is the scan once a student session proved who is holding the
// phone. The number is not in the body, so a scan belongs to the person who
// identified, not to whoever a request names.
func (a *CheckIn) ForStudent(ctx context.Context, token string, student domain.Student) (CheckInOutcome, error) {
	tok, err := a.qr.Verify(token, a.now())
	if err != nil {
		return CheckInOutcome{}, err
	}

	session, err := a.sessionForScan(ctx, tok)
	if err != nil {
		return CheckInOutcome{}, err
	}

	return a.forScan(ctx, tok, session, student, "qr")
}

// sessionForScan verifies the token against the session and its current
// rotation. Both paths share it so a check-in cannot arrive by a weaker door.
func (a *CheckIn) sessionForScan(ctx context.Context, tok qr.Token) (domain.Session, error) {
	session, err := a.courses.SessionByID(ctx, tok.SessionID)
	if err != nil {
		if store.IsNotFound(err) {
			return domain.Session{}, errs.InvalidToken()
		}
		return domain.Session{}, errs.Internal(err)
	}
	if !session.IsOpen() {
		return domain.Session{}, errs.SessionClosed()
	}

	current, err := a.currentRotation(ctx, tok.SessionID)
	if err != nil {
		return domain.Session{}, errs.Internal(err)
	}
	if err := qr.CheckRotation(tok, current); err != nil {
		return domain.Session{}, err
	}

	return session, nil
}

// forScan records the scan and gives the class points when the campaign
// allows it. A terminated student, an expired account and a student who is not
// on the course are refused here, not silently recorded.
func (a *CheckIn) forScan(ctx context.Context, tok qr.Token, session domain.Session, student domain.Student, source string) (CheckInOutcome, error) {
	if !student.IsActive {
		return CheckInOutcome{}, errs.Terminated()
	}
	if student.ExpiresAt != nil && !student.ExpiresAt.After(a.now()) {
		return CheckInOutcome{}, errs.AccountExpired()
	}

	enrolled, err := a.students.IsEnrolled(ctx, session.CourseID, student.ID)
	if err != nil {
		return CheckInOutcome{}, errs.Internal(err)
	}
	if !enrolled {
		return CheckInOutcome{}, errs.NotEnrolled()
	}

	rotation := tok.Rotation
	_, already, err := a.attend.CheckIn(ctx, a.db.Pool(), tok.SessionID, student.ID, source, &rotation, nil, nil)
	if err != nil {
		return CheckInOutcome{}, errs.Internal(err)
	}

	out := CheckInOutcome{Already: already, Student: student}

	if !already {
		// The scan is the award, when the campaign is an attendance campaign
		// with a limit of one. Anything else is awarded by the teacher.
		points, err := a.award.forScan(ctx, session, student.ID)
		if err != nil {
			// The check-in stands even if the award fails; the teacher can
			// award manually. Do not roll back a real attendance record.
			out.Points = nil
		} else {
			out.Points = points
		}

		a.hub.Publish(tok.SessionID, "checkin", map[string]any{
			"student_id":    student.ID,
			"wcode":         student.WCode,
			"full_name":     student.DisplayName(),
			"checked_in_at": a.now(),
			"source":        "qr",
		})
	}

	return out, nil
}

// Manual adds a check-in on a staff member's authority, with a required
// note. This is the correction the Warwick system never offered.
func (a *CheckIn) Manual(ctx context.Context, sessionID int64, studentID uuid.UUID, note string, actor domain.User) error {
	if len(note) < 3 {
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

	_, already, err := a.attend.CheckIn(ctx, a.db.Pool(), sessionID, studentID, "manual", nil, &actor.ID, &note)
	if err != nil {
		if store.IsCheckViolation(err) {
			return errs.FieldValidation("note", "Add a short note saying why.")
		}
		return errs.Internal(err)
	}
	if already {
		return errs.AlreadyCheckedIn()
	}

	if err := a.audit.Record(ctx, actor, ActCheckInManual, "student", studentID.String(),
		nil, map[string]any{"session_id": sessionID, "note": note}); err != nil {
		return err
	}

	a.hub.Publish(sessionID, "checkin", map[string]any{
		"student_id":    studentID,
		"source":        "manual",
		"checked_in_at": a.now(),
		"added_by":      actor.FullName,
		"note":          note,
	})
	return nil
}

// Undo removes a staff-added check-in. A QR scan cannot be removed
// this way, because a scan is the student's own record.
func (a *CheckIn) Undo(ctx context.Context, sessionID int64, studentID uuid.UUID, actor domain.User) error {
	removed, err := a.attend.DeleteCheckIn(ctx, a.db.Pool(), sessionID, studentID)
	if err != nil {
		return errs.Internal(err)
	}
	if !removed {
		return errs.Conflict("Only a check-in added by staff can be removed.")
	}
	if err := a.audit.Record(ctx, actor, ActCheckInRemove, "student", studentID.String(),
		map[string]any{"session_id": sessionID}, nil); err != nil {
		return err
	}

	a.hub.Publish(sessionID, "checkin", map[string]any{
		"student_id": studentID,
		"removed_by": actor.FullName,
	})
	return nil
}

// Info is what the student sheet shows before a scan is confirmed.
type CheckInInfo struct {
	CourseName  string
	SessionName string
	ExpiresAt   time.Time
	Student     map[string]any
}

// Info resolves a token without recording anything. An expired token is a
// 410 with a sentence the student can act on, not a stack trace.
func (a *CheckIn) Info(ctx context.Context, token string) (CheckInInfo, error) {
	tok, err := a.qr.Verify(token, a.now())
	if err != nil {
		return CheckInInfo{}, err
	}

	session, err := a.courses.SessionByID(ctx, tok.SessionID)
	if err != nil {
		if store.IsNotFound(err) {
			return CheckInInfo{}, errs.InvalidToken()
		}
		return CheckInInfo{}, errs.Internal(err)
	}
	if !session.IsOpen() {
		return CheckInInfo{}, errs.SessionClosed()
	}

	current, err := a.currentRotation(ctx, tok.SessionID)
	if err != nil {
		return CheckInInfo{}, errs.Internal(err)
	}
	if err := qr.CheckRotation(tok, current); err != nil {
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
