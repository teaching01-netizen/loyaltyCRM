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
func (r *Students) Search(ctx context.Context, q string, limit int, page *domain.Page) ([]domain.Student, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	rows, err := queryPage(ctx, r.db, page, limit, `
		select `+studentColumns+`,
		       coalesce(b.balance, 0)
		`, `from students s
		left join point_balances b on b.student_id = s.id
		where $1 = ''
		   or s.wcode ilike '%' || $1 || '%'
		   or s.full_name ilike '%' || $1 || '%'
		   or coalesce(s.nickname, '') ilike '%' || $1 || '%'`, `order by
		  case when s.wcode = upper($1) then 0 else 1 end,
		  similarity(s.full_name, $1) desc,
		  s.full_name, s.id`, q)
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
		select `+studentColumns+`,
		       coalesce(b.balance, 0)
		from students s
		left join point_balances b on b.student_id = s.id
		where s.id = $1`, id)
	return scanStudent(row)
}

// ByWCode loads a student by their public number.
func (r *Students) ByWCode(ctx context.Context, wcode string) (domain.Student, error) {
	row := r.db.QueryRow(ctx, `
		select `+studentColumns+`,
		       coalesce(b.balance, 0)
		from students s
		left join point_balances b on b.student_id = s.id
		where s.wcode = upper($1)`, wcode)
	return scanStudent(row)
}

func scanStudent(row interface{ Scan(dest ...any) error }) (domain.Student, error) {
	var s domain.Student
	err := row.Scan(&s.ID, &s.WCode, &s.FirstNameEN, &s.LastNameEN,
		&s.Nickname, &s.FullName, &s.School, &s.PhoneHash, &s.ParentPhoneHash, &s.PhoneEnc, &s.ParentPhoneEnc,
		&s.AvatarURL, &s.IsActive, &s.ExpiresAt, &s.Balance)
	if err != nil {
		return domain.Student{}, err
	}
	return s, nil
}

// IsEnrolled reports whether a student is on a course roster.
func (r *Students) IsEnrolled(ctx context.Context, courseID int64, studentID uuid.UUID) (bool, error) {
	return r.IsEnrolledQ(ctx, r.db, courseID, studentID)
}

// IsEnrolledQ is IsEnrolled inside the caller's transaction.
func (r *Students) IsEnrolledQ(ctx context.Context, q Querier, courseID int64, studentID uuid.UUID) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `
		select exists (
			select 1 from enrollments where course_id = $1 and student_id = $2
		)`, courseID, studentID).Scan(&exists)
	return exists, err
}

// StudentBlockedQ reports whether the student's own record refuses points and
// check-ins: inactive (terminated) or past the account expiry. It is the
// database form of domain.Student.BlockedAt, read inside the writing
// transaction so the award path judges the same fact the roster shows.
// ErrNoRows when no such student.
func (r *Students) StudentBlockedQ(ctx context.Context, q Querier, studentID uuid.UUID) (bool, error) {
	var blocked bool
	err := q.QueryRow(ctx, `
		select (not is_active) or (expires_at is not null and expires_at <= now())
		from students where id = $1`, studentID).Scan(&blocked)
	return blocked, err
}

// ClassPoints is the points one class attendance is worth to this student:
// the attendance campaign points of their enrolled courses. It answers 0
// (unknown) when they have no attendance campaign or their courses disagree,
// so the catalogue falls back to naming points rather than inventing a
// class count. A scan of one class always knows its own value (see
// Attendance.SessionPoints); this fallback serves the signed-in catalogue.
func (r *Students) ClassPoints(ctx context.Context, studentID uuid.UUID) (int32, error) {
	rows, err := r.db.Query(ctx, `
		select distinct c.points
		from enrollments e
		join course_campaigns cc on cc.course_id = e.course_id and cc.purpose = 'attendance'
		join campaigns c on c.id = cc.campaign_id and c.is_active and c.kind = 'attendance'
		where e.student_id = $1
		order by c.points`, studentID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var values []int32
	for rows.Next() {
		var v int32
		if err := rows.Scan(&v); err != nil {
			return 0, err
		}
		values = append(values, v)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(values) != 1 {
		return 0, nil
	}
	return values[0], nil
}
