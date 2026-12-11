package service

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// AdminStudents is the student aggregate of Admin: the student record and
// its lifecycle. The Admin facade delegates here.

// adminStudentsRepo is exactly the store.Admin methods this aggregate calls.
type adminStudentsRepo interface {
	CreateStudent(ctx context.Context, q store.Querier, in store.StudentInput) (uuid.UUID, error)
	UpdateStudent(ctx context.Context, q store.Querier, id uuid.UUID, in store.StudentInput) error
	Terminate(ctx context.Context, q store.Querier, id uuid.UUID) error
	Reactivate(ctx context.Context, q store.Querier, id uuid.UUID) error
}

type adminStudentSessions interface {
	DeleteAllForStudent(ctx context.Context, q store.Querier, studentID uuid.UUID) error
}

type AdminStudents struct {
	tx       adminAuditer
	repo     adminStudentsRepo
	sessions adminStudentSessions
}

// StudentDraft is a validated student record. It is the store's
// StudentInput under the service's name: one shape, not two copies.
type StudentDraft = store.StudentInput

// CreateStudent writes a student and its audit row in one transaction.
func (a *AdminStudents) CreateStudent(ctx context.Context, d StudentDraft, actor domain.User) (uuid.UUID, error) {
	if verr := domain.ValidateStudent(d.WCode, d.FirstNameEN, d.LastNameEN, d.Phone, d.ParentPhone); verr != nil {
		return uuid.Nil, errs.FieldValidation(verr.Field, verr.Message)
	}
	d.WCode = strings.ToUpper(strings.TrimSpace(d.WCode))
	d.FirstNameEN = strings.TrimSpace(d.FirstNameEN)
	d.LastNameEN = strings.TrimSpace(d.LastNameEN)
	d.Nickname = strings.TrimSpace(d.Nickname)
	d.School = strings.TrimSpace(d.School)
	d.Phone = onlyDigits(d.Phone)
	d.ParentPhone = onlyDigits(d.ParentPhone)
	d.AvatarURL = strings.TrimSpace(d.AvatarURL)
	var id uuid.UUID
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		var err error
		id, err = a.repo.CreateStudent(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActStudentCreate, Entity: "student", EntityID: id.String(), Before: nil, After: map[string]any{"wcode": d.WCode}}, nil
	})
	if err != nil {
		if store.IsUniqueViolation(err, "students_wcode_key") {
			return uuid.Nil, errs.FieldValidation("wcode", "That W-code already belongs to a student.")
		}
		if store.IsCheckViolation(err) {
			return uuid.Nil, errs.FieldValidation("wcode", "A W-code is W and six digits.")
		}
		return uuid.Nil, errs.Internal(err)
	}
	return id, nil
}

// UpdateStudent edits a record and its audit row in one transaction.
func (a *AdminStudents) UpdateStudent(ctx context.Context, id uuid.UUID, d StudentDraft, actor domain.User) error {
	if verr := domain.ValidateStudent(d.WCode, d.FirstNameEN, d.LastNameEN, d.Phone, d.ParentPhone); verr != nil {
		return errs.FieldValidation(verr.Field, verr.Message)
	}
	d.WCode = strings.ToUpper(strings.TrimSpace(d.WCode))
	d.FirstNameEN = strings.TrimSpace(d.FirstNameEN)
	d.LastNameEN = strings.TrimSpace(d.LastNameEN)
	d.Nickname = strings.TrimSpace(d.Nickname)
	d.School = strings.TrimSpace(d.School)
	d.Phone = onlyDigits(d.Phone)
	d.ParentPhone = onlyDigits(d.ParentPhone)
	d.AvatarURL = strings.TrimSpace(d.AvatarURL)
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := a.repo.UpdateStudent(ctx, tx, id, d); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActStudentUpdate, Entity: "student", EntityID: id.String(), Before: nil, After: map[string]any{"wcode": d.WCode}}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("student")
		}
		if store.IsUniqueViolation(err, "students_wcode_key") {
			return errs.FieldValidation("wcode", "That W-code already belongs to another student.")
		}
		if store.IsCheckViolation(err) {
			return errs.FieldValidation("phone", "A phone number is ten digits.")
		}
		return errs.Internal(err)
	}
	return nil
}

// Terminate deactivates a student, ends every session they hold, and writes
// the audit row in one transaction. A closed account keeps no live device:
// without the session wipe in the same commit, a terminated student would
// keep browsing rewards until the session's own window ended.
func (a *AdminStudents) Terminate(ctx context.Context, id uuid.UUID, actor domain.User) error {
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := a.repo.Terminate(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := a.sessions.DeleteAllForStudent(ctx, tx, id); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActStudentTerminate, Entity: "student", EntityID: id.String(), Before: map[string]any{"is_active": true}, After: map[string]any{"is_active": false}}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
			return errs.Conflict("That student is already terminated.")
		}
		return errs.Internal(err)
	}
	return nil
}

// Reactivate restores a student and its audit row in one transaction.
func (a *AdminStudents) Reactivate(ctx context.Context, id uuid.UUID, actor domain.User) error {
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := a.repo.Reactivate(ctx, tx, id); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActStudentReactivate, Entity: "student", EntityID: id.String(), Before: map[string]any{"is_active": false}, After: map[string]any{"is_active": true}}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("student")
		}
		return errs.Internal(err)
	}
	return nil
}

// onlyDigits drops spaces and dashes a person types into a phone field.
func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
