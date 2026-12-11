package store

import (
	"context"

	"github.com/google/uuid"
)

// ---------------------------------------------------------------------------
// Students
// ---------------------------------------------------------------------------

// StudentInput is the editable record.
type StudentInput struct {
	WCode       string
	FirstNameEN string
	LastNameEN  string
	Nickname    string
	School      string
	Phone       string
	ParentPhone string
	AvatarURL   string
}

// CreateStudent inserts a student and returns their id.
func (r *Admin) CreateStudent(ctx context.Context, q Querier, in StudentInput) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `
		insert into students
			(wcode, first_name_en, last_name_en, nickname, school, phone, parent_phone, avatar_url)
		values ($1, $2, $3, nullif($4,''), nullif($5,''), nullif($6,''), nullif($7,''), nullif($8,''))
		returning id`,
		in.WCode, in.FirstNameEN, in.LastNameEN, in.Nickname, in.School,
		in.Phone, in.ParentPhone, in.AvatarURL).Scan(&id)
	return id, err
}

// UpdateStudent edits a record. The W-code is included because a typo in the
// source register has to be fixable; the ledger keeps the UUID either way.
func (r *Admin) UpdateStudent(ctx context.Context, q Querier, id uuid.UUID, in StudentInput) error {
	tag, err := q.Exec(ctx, `
		update students set
			wcode = $2, first_name_en = $3, last_name_en = $4,
			nickname = nullif($5,''), school = nullif($6,''),
			phone = nullif($7,''), parent_phone = nullif($8,''),
			avatar_url = nullif($9,''), updated_at = now()
		where id = $1`,
		id, in.WCode, in.FirstNameEN, in.LastNameEN, in.Nickname, in.School,
		in.Phone, in.ParentPhone, in.AvatarURL)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// Terminate deactivates a student. The record is never deleted: the ledger's
// foreign key is the audit trail.
func (r *Admin) Terminate(ctx context.Context, q Querier, id uuid.UUID) error {
	tag, err := q.Exec(ctx, `
		update students set
			is_active = false, terminated_at = now(), expires_at = null,
			updated_at = now()
		where id = $1 and is_active`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// Reactivate reverses a termination made in error.
func (r *Admin) Reactivate(ctx context.Context, q Querier, id uuid.UUID) error {
	tag, err := q.Exec(ctx, `
		update students set is_active = true, terminated_at = null, updated_at = now()
		where id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}
