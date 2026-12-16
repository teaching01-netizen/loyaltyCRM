package store

import (
	"context"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
)

// ---------------------------------------------------------------------------
// Students
// ---------------------------------------------------------------------------

// StudentInput is the editable record. Phone fields carry the at-rest
// forms (SEC-002): a keyed hash for verification and an encrypted copy for
// admin masking/export. Empty hash/enc on update means "keep existing"
// (coalesce in UpdateStudent); the service layer owns that translation.
type StudentInput struct {
	WCode           string
	FirstNameEN     string
	LastNameEN      string
	Nickname        string
	School          string
	PhoneHash       string
	ParentPhoneHash string
	PhoneEnc        string
	ParentPhoneEnc  string
	AvatarURL       string
}

// CreateStudent inserts a student and returns their id.
func (r *Admin) CreateStudent(ctx context.Context, q Querier, in StudentInput) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `
		insert into students
			(wcode, first_name_en, last_name_en, nickname, school, phone_hash, parent_phone_hash, phone_enc, parent_phone_enc, avatar_url)
		values ($1, $2, $3, nullif($4,''), nullif($5,''), nullif($6,''), nullif($7,''), nullif($8,''), nullif($9,''), nullif($10,''))
		returning id`,
		in.WCode, in.FirstNameEN, in.LastNameEN, in.Nickname, in.School,
		in.PhoneHash, in.ParentPhoneHash, in.PhoneEnc, in.ParentPhoneEnc, in.AvatarURL).Scan(&id)
	return id, err
}

// UpdateStudent edits a record. The W-code is included because a typo in the
// source register has to be fixable; the ledger keeps the UUID either way.
func (r *Admin) UpdateStudent(ctx context.Context, q Querier, id uuid.UUID, in StudentInput) error {
	tag, err := q.Exec(ctx, `
		update students set
			wcode = $2, first_name_en = $3, last_name_en = $4,
			nickname = nullif($5,''), school = nullif($6,''),
			phone_hash = coalesce(nullif($7,''), phone_hash),
			parent_phone_hash = coalesce(nullif($8,''), parent_phone_hash),
			phone_enc = coalesce(nullif($9,''), phone_enc),
			parent_phone_enc = coalesce(nullif($10,''), parent_phone_enc),
			avatar_url = nullif($11,''), updated_at = now()
		where id = $1`,
		id, in.WCode, in.FirstNameEN, in.LastNameEN, in.Nickname, in.School,
		in.PhoneHash, in.ParentPhoneHash, in.PhoneEnc, in.ParentPhoneEnc, in.AvatarURL)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// StudentByIDQ loads one student inside the caller's transaction (the
// before-image for phone-change detection in UpdateStudent).
func (r *Admin) StudentByIDQ(ctx context.Context, q Querier, id uuid.UUID) (domain.Student, error) {
	row := q.QueryRow(ctx, `
		select `+studentColumns+`,
		       coalesce(b.balance, 0)
		from students s
		left join point_balances b on b.student_id = s.id
		where s.id = $1`, id)
	return scanStudent(row)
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
