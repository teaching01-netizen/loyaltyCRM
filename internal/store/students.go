package store

import (
	"context"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
)

// Students reads and searches student records.
type Students struct{ db Querier }

func NewStudents(db Querier) *Students { return &Students{db: db} }

// Search matches W-code, name and nickname in one field. The result always
// carries the W-code, because a mistyped name must not select the wrong student.
func (r *Students) Search(ctx context.Context, q string, limit int) ([]domain.Student, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	rows, err := r.db.Query(ctx, `
		select s.id, s.wcode, s.first_name_en, s.last_name_en,
		       coalesce(s.nickname, ''), s.full_name, coalesce(s.school, ''),
		       coalesce(s.phone, ''), coalesce(s.parent_phone, ''),
		       coalesce(s.avatar_url, ''), s.is_active, s.expires_at,
		       coalesce(b.balance, 0)
		from students s
		left join point_balances b on b.student_id = s.id
		where $1 = ''
		   or s.wcode = upper($1)
		   or s.full_name ilike '%' || $1 || '%'
		   or coalesce(s.nickname, '') ilike '%' || $1 || '%'
		order by
		  case when s.wcode = upper($1) then 0 else 1 end,
		  similarity(s.full_name, $1) desc,
		  s.full_name
		limit $2`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Student, 0, limit)
	for rows.Next() {
		s, err := scanStudent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ByID loads one student.
func (r *Students) ByID(ctx context.Context, id uuid.UUID) (domain.Student, error) {
	row := r.db.QueryRow(ctx, `
		select s.id, s.wcode, s.first_name_en, s.last_name_en,
		       coalesce(s.nickname, ''), s.full_name, coalesce(s.school, ''),
		       coalesce(s.phone, ''), coalesce(s.parent_phone, ''),
		       coalesce(s.avatar_url, ''), s.is_active, s.expires_at,
		       coalesce(b.balance, 0)
		from students s
		left join point_balances b on b.student_id = s.id
		where s.id = $1`, id)
	return scanStudent(row)
}

// ByWCode loads a student by their public number.
func (r *Students) ByWCode(ctx context.Context, wcode string) (domain.Student, error) {
	row := r.db.QueryRow(ctx, `
		select s.id, s.wcode, s.first_name_en, s.last_name_en,
		       coalesce(s.nickname, ''), s.full_name, coalesce(s.school, ''),
		       coalesce(s.phone, ''), coalesce(s.parent_phone, ''),
		       coalesce(s.avatar_url, ''), s.is_active, s.expires_at,
		       coalesce(b.balance, 0)
		from students s
		left join point_balances b on b.student_id = s.id
		where s.wcode = upper($1)`, wcode)
	return scanStudent(row)
}

func scanStudent(row interface{ Scan(dest ...any) error }) (domain.Student, error) {
	var s domain.Student
	err := row.Scan(&s.ID, &s.WCode, &s.FirstNameEN, &s.LastNameEN,
		&s.Nickname, &s.FullName, &s.School, &s.Phone, &s.ParentPhone,
		&s.AvatarURL, &s.IsActive, &s.ExpiresAt, &s.Balance)
	if err != nil {
		return domain.Student{}, err
	}
	return s, nil
}

// IsEnrolled reports whether a student is on a course roster.
func (r *Students) IsEnrolled(ctx context.Context, courseID int64, studentID uuid.UUID) (bool, error) {
	var exists bool
	err := r.db.QueryRow(ctx, `
		select exists (
			select 1 from enrollments where course_id = $1 and student_id = $2
		)`, courseID, studentID).Scan(&exists)
	return exists, err
}
