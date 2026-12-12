package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
)

// Courses reads courses and their class sessions.
type Courses struct{ db Querier }

func NewCourses(db Querier) *Courses { return &Courses{db: db} }

// CourseRow is what the list query returns. It carries the live session id so
// the course row's "Open room" action is a single tap.
type CourseRow struct {
	Course      domain.Course
	LiveSession *int64
	NextSession *int64
}

// CourseListFilter is the course list's filter. Status, when set, decides
// active-vs-inactive on its own; when nil the IncludeArchived legacy rule
// applies (archived courses excluded unless IncludeArchived). From/To bound
// the cycle start date, inclusive on both ends.
type CourseListFilter struct {
	Query           string
	Limit           int
	IncludeArchived bool
	Status          *bool
	From            *time.Time
	To              *time.Time
}

// courseListDate renders a filter instant as its calendar date: starts_on is
// a date column, so the bound is the named day, not an instant in the
// database session's timezone.
func courseListDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Format("2006-01-02")
	return &s
}

// List returns courses matching a search, newest cycle first. There is no
// pagination: 53 courses do not need it, and 205 would need a filter instead.
//
// An archived course is excluded by default. It is kept in the database because
// its ledger rows are the audit trail, but a course a coordinator archived must
// not still offer a live room.
// Count returns how many courses match a search, so the list can say when it
// showed fewer than it has rather than hiding one silently.
func (r *Courses) Count(ctx context.Context, f CourseListFilter) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `
		select count(*)::int from courses c
		where ($1 = '' or c.name ilike '%' || $1 || '%')
		  and ($2::boolean is null or c.is_active = $2)
		  and ($2::boolean is not null or $3 or c.is_active)
		  and ($4::date is null or c.starts_on >= $4::date)
		  and ($5::date is null or c.starts_on <= $5::date)`, f.Query, f.Status, f.IncludeArchived, courseListDate(f.From), courseListDate(f.To)).Scan(&n)
	return n, err
}

func (r *Courses) List(ctx context.Context, f CourseListFilter) ([]CourseRow, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}

	rows, err := r.db.Query(ctx, `
		select
			`+courseColumns+`,
			(select s.id from attendance_sessions s
			  where s.course_id = c.id and s.status = 'live'
			  order by s.seq limit 1),
			(select s.id from attendance_sessions s
			  where s.course_id = c.id and s.status = 'scheduled'
			  order by s.seq limit 1)
		from courses c
		left join users u on u.id = c.teacher_id
		where ($1 = '' or c.name ilike '%' || $1 || '%')
		  and ($2::boolean is null or c.is_active = $2)
		  and ($2::boolean is not null or $3 or c.is_active)
		  and ($4::date is null or c.starts_on >= $4::date)
		  and ($5::date is null or c.starts_on <= $5::date)
		order by c.starts_on desc, c.id desc
		limit $6`, f.Query, f.Status, f.IncludeArchived, courseListDate(f.From), courseListDate(f.To), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]CourseRow, 0, 32)
	for rows.Next() {
		var cr CourseRow
		var starts, ends time.Time
		err := rows.Scan(
			&cr.Course.ID, &cr.Course.Name, &cr.Course.Detail, &cr.Course.ImageURL,
			&cr.Course.TeacherID, &cr.Course.TeacherName,
			&starts, &ends,
			&cr.Course.IsActive, &cr.Course.LimitParticipationPoints,
			&cr.Course.Enrolled,
			&cr.LiveSession, &cr.NextSession,
		)
		if err != nil {
			return nil, err
		}
		cr.Course.StartsOn = starts
		cr.Course.EndsOn = ends
		out = append(out, cr)
	}
	return out, rows.Err()
}

// Course loads one course without its sessions. Callers that count sessions
// themselves (the student's course detail) should not pay for a second,
// discarded session read just to get the course row.
func (r *Courses) Course(ctx context.Context, id int64) (domain.Course, error) {
	var c domain.Course
	var starts, ends time.Time
	err := r.db.QueryRow(ctx, `
		select `+courseColumns+`
		from courses c
		left join users u on u.id = c.teacher_id
		where c.id = $1`, id).
		Scan(&c.ID, &c.Name, &c.Detail, &c.ImageURL, &c.TeacherID, &c.TeacherName,
			&starts, &ends, &c.IsActive, &c.LimitParticipationPoints, &c.Enrolled)
	if err != nil {
		return domain.Course{}, err
	}
	c.StartsOn = starts
	c.EndsOn = ends
	return c, nil
}

// ByID loads one course with its sessions.
func (r *Courses) ByID(ctx context.Context, id int64) (domain.Course, []domain.Session, error) {
	c, err := r.Course(ctx, id)
	if err != nil {
		return domain.Course{}, nil, err
	}

	sessions, err := r.SessionsForCourse(ctx, id)
	if err != nil {
		return domain.Course{}, nil, err
	}
	return c, sessions, nil
}

// SessionsForCourse returns the class list, with counts for the disclosure row.
func (r *Courses) SessionsForCourse(ctx context.Context, courseID int64) ([]domain.Session, error) {
	rows, err := r.db.Query(ctx, `
		select s.id, s.course_id, c.name, s.campaign_id, s.seq, s.name,
		       s.starts_at, s.ends_at, s.status,
		       (select count(*) from enrollments e where e.course_id = s.course_id)::int,
		       (select count(*) from checkins c where c.session_id = s.id)::int,
		       cam.id, coalesce(cam.code, ''), cam.name, cam.kind, cam.points,
		       cam.limit_per_student, cam.is_active,
		       c.limit_participation_points
		from attendance_sessions s
		join campaigns cam on cam.id = s.campaign_id
		join courses c on c.id = s.course_id
		where s.course_id = $1
		order by s.seq`, courseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Session, 0, 16)
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SessionByID loads one class meeting with its campaign and course limits.
func (r *Courses) SessionByID(ctx context.Context, id int64) (domain.Session, error) {
	row := r.db.QueryRow(ctx, `
		select s.id, s.course_id, c.name, s.campaign_id, s.seq, s.name,
		       s.starts_at, s.ends_at, s.status,
		       (select count(*) from enrollments e where e.course_id = s.course_id)::int,
		       (select count(*) from checkins c where c.session_id = s.id)::int,
		       cam.id, coalesce(cam.code, ''), cam.name, cam.kind, cam.points,
		       cam.limit_per_student, cam.is_active,
		       c.limit_participation_points
		from attendance_sessions s
		join campaigns cam on cam.id = s.campaign_id
		join courses c on c.id = s.course_id
		where s.id = $1`, id)
	return scanSession(row)
}

// scanSession reads the shared session column list.
func scanSession(row interface{ Scan(dest ...any) error }) (domain.Session, error) {
	var s domain.Session
	var kind string
	var limit *int32

	err := row.Scan(
		&s.ID, &s.CourseID, &s.CourseName, &s.CampaignID, &s.Seq, &s.Name,
		&s.StartsAt, &s.EndsAt, &s.Status,
		&s.Enrolled, &s.CheckedIn,
		&s.Campaign.ID, &s.Campaign.Code, &s.Campaign.Name, &kind, &s.Campaign.Points,
		&s.Campaign.LimitPerStudent, &s.Campaign.IsActive,
		&limit,
	)
	if err != nil {
		return domain.Session{}, err
	}
	s.Campaign.Kind = domain.CampaignKind(kind)
	s.LimitParticipationPoints = limit
	return s, nil
}

// SetSessionStatus moves a class through its state machine.
//
// starts_at is the ACTUAL first-open time, stamped here (it is not a
// preset timetable: course creation leaves it null, and migrated legacy
// sessions carry their first/last check-in times). coalesce keeps the
// first open across a close/reopen cycle; ends_at is the latest close.
func (r *Courses) SetSessionStatus(ctx context.Context, id int64, status domain.SessionStatus, actorID any) error {
	return setSessionStatus(ctx, r.db, id, status, actorID)
}

// setSessionStatus is SetSessionStatus over a caller-supplied Querier, so a
// room transition can stamp the status inside the transaction that holds
// the session row lock (finding 08).
func setSessionStatus(ctx context.Context, q Querier, id int64, status domain.SessionStatus, actorID any) error {
	_, err := q.Exec(ctx, `
		update attendance_sessions
		set status = $2,
		    starts_at = case when $2 = 'live' then coalesce(starts_at, now()) else starts_at end,
		    ends_at = case when $2 = 'closed' then now() else ends_at end,
		    closed_at = case when $2 = 'closed' then now() else closed_at end,
		    closed_by = case when $2 = 'closed' then $3::uuid else closed_by end
		where id = $1`, id, status, actorID)
	return err
}

// CourseSessionsForAward returns the ids an award must use: the course id and
// the attendance campaign id. It exists so no caller can pass the wrong pair.
func (r *Courses) CourseSessionsForAward(ctx context.Context, q Querier, sessionID int64) (session domain.Session, err error) {
	row := q.QueryRow(ctx, `
		select s.id, s.course_id, s.campaign_id, s.name, s.status,
		       cam.id, cam.name, cam.kind, cam.points, cam.limit_per_student, cam.is_active,
		       c.limit_participation_points
		from attendance_sessions s
		join campaigns cam on cam.id = s.campaign_id
		join courses c on c.id = s.course_id
		where s.id = $1`, sessionID)

	var kind string
	err = row.Scan(&session.ID, &session.CourseID, &session.CampaignID, &session.Name, &session.Status,
		&session.Campaign.ID, &session.Campaign.Name, &kind, &session.Campaign.Points,
		&session.Campaign.LimitPerStudent, &session.Campaign.IsActive,
		&session.LimitParticipationPoints)
	if err != nil {
		return domain.Session{}, err
	}
	session.Campaign.Kind = domain.CampaignKind(kind)
	return session, nil
}

// Ensure pgx.Rows satisfies the scanner signature used above.
var _ interface{ Scan(dest ...any) error } = (pgx.Rows)(nil)

// CourseIsActive reports whether the course behind a class is still published.
// Opening a room on an archived course would record attendance against a course
// a coordinator deliberately retired.
func (r *Courses) CourseIsActive(ctx context.Context, sessionID int64) (bool, error) {
	var active bool
	err := r.db.QueryRow(ctx, `
		select c.is_active
		from attendance_sessions s join courses c on c.id = s.course_id
		where s.id = $1`, sessionID).Scan(&active)
	return active, err
}
