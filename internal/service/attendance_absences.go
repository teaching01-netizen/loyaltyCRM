// The absences: who is missing from a class, and why.
package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
)

// Absences is the module the absence report and its notes call.
type Absences struct{ deps }

// Absence is one missing student with their annotation, if any.
type Absence struct {
	domain.RosterEntry
	Note    string
	NoteBy  string
	NotedAt *time.Time
}

// AbsenceReport lists who is missing and why.
type AbsenceReport struct {
	SessionID      int64
	Enrolled       int
	CheckedIn      int
	AttendanceRate float64
	Absent         []Absence
}

// Report returns the report.
func (a *Absences) Report(ctx context.Context, sessionID int64) (AbsenceReport, error) {
	if _, err := a.session(ctx, sessionID); err != nil {
		return AbsenceReport{}, err
	}

	roster, err := a.attend.Roster(ctx, sessionID)
	if err != nil {
		return AbsenceReport{}, errs.Internal(err)
	}
	notes, err := a.attend.AbsenceNotes(ctx, sessionID)
	if err != nil {
		return AbsenceReport{}, errs.Internal(err)
	}

	report := AbsenceReport{SessionID: sessionID, Enrolled: len(roster)}
	for _, e := range roster {
		if e.CheckedIn {
			report.CheckedIn++
			continue
		}
		absence := Absence{RosterEntry: e}
		if n, ok := notes[e.Student.ID]; ok {
			absence.Note = n.Note
			absence.NoteBy = n.ActorName
			at := n.CreatedAt
			absence.NotedAt = &at
		}
		report.Absent = append(report.Absent, absence)
	}
	if report.Enrolled > 0 {
		report.AttendanceRate = float64(report.CheckedIn) / float64(report.Enrolled)
	}
	return report, nil
}

// Note records why a student is missing.
func (a *Absences) Note(ctx context.Context, sessionID int64, studentID uuid.UUID, note string, actor domain.User) error {
	if !actor.Can(domain.PermClassAttendance) {
		return errs.Forbidden("You do not have access to this part of the system.")
	}
	if len(note) < 2 {
		return errs.FieldValidation("note", "Add a short note.")
	}
	if err := a.attend.UpsertAbsenceNote(ctx, sessionID, studentID, note, actor.ID); err != nil {
		return errs.Internal(err)
	}
	return nil
}
