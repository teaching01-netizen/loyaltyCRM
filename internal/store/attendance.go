package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
)

// Attendance reads the roster and writes check-ins.
type Attendance struct{ db Querier }

func NewAttendance(db Querier) *Attendance { return &Attendance{db: db} }

// Roster returns every enrolled student with their check-in state and the two
// counts the award rules read, in one round trip.
//
// It deliberately answers no "can award": the rules live in domain, and a second
// copy of them in SQL is how the room came to offer a stepper whose award the
// service then refused. The counts here mirror the two queries the award path
// makes, so both sides count the same rows.
func (r *Attendance) Roster(ctx context.Context, sessionID int64) ([]domain.RosterEntry, error) {
	rows, err := r.db.Query(ctx, `
		select
			s.id, s.wcode, s.first_name_en, s.last_name_en,
			coalesce(s.nickname, ''), s.full_name, coalesce(s.school, ''),
			coalesce(s.phone, ''), coalesce(s.parent_phone, ''),
			coalesce(s.avatar_url, ''), s.is_active, s.expires_at,
			coalesce(b.balance, 0),
			(c.id is not null)                        as checked_in,
			c.checked_in_at,
			coalesce(c.source, ''),
			coalesce(actor.full_name, ''),
			coalesce(pts.awarded, 0)                   as awarded_this_session,
			coalesce(cpts.awarded, 0)                  as awarded_from_campaign
		from enrollments e
		join attendance_sessions sess on sess.id = $1 and sess.course_id = e.course_id
		join students s on s.id = e.student_id
		left join point_balances b on b.student_id = s.id
		left join checkins c on c.session_id = sess.id and c.student_id = s.id
		left join users actor on actor.id = c.actor_id
		left join lateral (
			select sum(l.points)::int as awarded
			from points_ledger l
			where l.student_id = s.id and l.session_id = sess.id and l.origin = 'class'
			  and l.corrects_entry_id is null
		) pts on true
		left join lateral (
			select count(*)::int as awarded
			from points_ledger l
			where l.student_id = s.id and l.campaign_id = sess.campaign_id
			  and l.corrects_entry_id is null
		) cpts on true
		where s.is_active
		order by s.full_name`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.RosterEntry, 0, 24)
	for rows.Next() {
		var e domain.RosterEntry
		err := rows.Scan(
			&e.Student.ID, &e.Student.WCode, &e.Student.FirstNameEN, &e.Student.LastNameEN,
			&e.Student.Nickname, &e.Student.FullName, &e.Student.School,
			&e.Student.Phone, &e.Student.ParentPhone, &e.Student.AvatarURL,
			&e.Student.IsActive, &e.Student.ExpiresAt, &e.Student.Balance,
			&e.CheckedIn, &e.CheckedInAt, &e.Source, &e.ActorName,
			&e.AwardedThisSession, &e.AwardedFromCampaign,
		)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CheckInResult is the outcome of a scan or a manual entry.
type CheckInResult struct {
	Already bool
	Entry   domain.RosterEntry
}

// CheckIn records a check-in. The unique constraint on (session_id, student_id)
// is what makes a duplicate scan free: ON CONFLICT DO NOTHING means two taps,
// two devices or two events converge on one row.
func (r *Attendance) CheckIn(ctx context.Context, q Querier, sessionID int64, studentID uuid.UUID, source string, rotation *int16, actorID *uuid.UUID, note *string) (int64, bool, error) {
	var id int64
	err := q.QueryRow(ctx, `
		insert into checkins (session_id, student_id, source, qr_rotation, actor_id, note)
		values ($1, $2, $3, $4, $5, $6)
		on conflict (session_id, student_id) do nothing
		returning id`, sessionID, studentID, source, rotation, actorID, note).Scan(&id)
	if err == pgx.ErrNoRows {
		return 0, true, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, false, nil
}

// DeleteCheckIn removes a check-in, used only by an explicit staff correction.
func (r *Attendance) DeleteCheckIn(ctx context.Context, q Querier, sessionID int64, studentID uuid.UUID) (bool, error) {
	tag, err := q.Exec(ctx, `
		delete from checkins
		where session_id = $1 and student_id = $2 and source = 'manual'`, sessionID, studentID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// Absences lists enrolled students who have not checked in.
func (r *Attendance) Absences(ctx context.Context, sessionID int64) ([]domain.RosterEntry, error) {
	all, err := r.Roster(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.RosterEntry, 0, len(all))
	for _, e := range all {
		if !e.CheckedIn {
			out = append(out, e)
		}
	}
	return out, nil
}

// AbsenceNote is an annotation on a missing student.
type AbsenceNote struct {
	StudentID uuid.UUID
	Note      string
	ActorName string
	CreatedAt time.Time
}

// UpsertAbsenceNote records why a student is missing. It is an annotation, not
// a check-in, and the two stay visibly different in the UI.
func (r *Attendance) UpsertAbsenceNote(ctx context.Context, sessionID int64, studentID uuid.UUID, note string, actorID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `
		insert into absence_notes (session_id, student_id, note, actor_id)
		values ($1, $2, $3, $4)
		on conflict (session_id, student_id)
		do update set note = excluded.note, actor_id = excluded.actor_id, created_at = now()`,
		sessionID, studentID, note, actorID)
	return err
}

// AbsenceNotes returns the notes for a session, keyed by student.
func (r *Attendance) AbsenceNotes(ctx context.Context, sessionID int64) (map[uuid.UUID]AbsenceNote, error) {
	rows, err := r.db.Query(ctx, `
		select n.student_id, n.note, coalesce(u.full_name, ''), n.created_at
		from absence_notes n
		left join users u on u.id = n.actor_id
		where n.session_id = $1`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[uuid.UUID]AbsenceNote, 8)
	for rows.Next() {
		var n AbsenceNote
		if err := rows.Scan(&n.StudentID, &n.Note, &n.ActorName, &n.CreatedAt); err != nil {
			return nil, err
		}
		out[n.StudentID] = n
	}
	return out, rows.Err()
}

// PointsAwardedInSession sums the class-origin points one student has in a
// session, which is what the per-class cap is checked against.
func (r *Attendance) PointsAwardedInSession(ctx context.Context, q Querier, sessionID int64, studentID uuid.UUID) (int32, error) {
	var sum int32
	err := q.QueryRow(ctx, `
		select coalesce(sum(points), 0)::int
		from points_ledger
		where session_id = $1 and student_id = $2 and origin = 'class'`,
		sessionID, studentID).Scan(&sum)
	return sum, err
}

// AwardsFromCampaign counts a student's awards from a campaign, for the
// campaign limit.
func (r *Attendance) AwardsFromCampaign(ctx context.Context, q Querier, campaignID int64, studentID uuid.UUID) (int32, error) {
	var n int32
	err := q.QueryRow(ctx, `
		select count(*)::int
		from points_ledger
		where campaign_id = $1 and student_id = $2 and corrects_entry_id is null`,
		campaignID, studentID).Scan(&n)
	return n, err
}

// LockBalance takes a row lock on a student's balance so two simultaneous
// awards cannot both pass the limit check.
func (r *Attendance) LockBalance(ctx context.Context, q Querier, studentID uuid.UUID) (int32, error) {
	var balance int32
	err := q.QueryRow(ctx, `
		select balance from point_balances where student_id = $1 for update`,
		studentID).Scan(&balance)
	return balance, err
}

// CampaignByID loads one point rule, under the caller's transaction.
func (r *Attendance) CampaignByID(ctx context.Context, q Querier, id int64) (domain.Campaign, error) {
	var c domain.Campaign
	var kind string
	err := q.QueryRow(ctx, `
		select id, coalesce(code, ''), name, kind, points, limit_per_student, is_active
		from campaigns where id = $1`, id).
		Scan(&c.ID, &c.Code, &c.Name, &kind, &c.Points, &c.LimitPerStudent, &c.IsActive)
	if err != nil {
		return domain.Campaign{}, err
	}
	c.Kind = domain.CampaignKind(kind)
	return c, nil
}

// SessionState is one student's own state for one class: whether they are in, and
// what this class paid them. The roster answers it for every student behind a
// staff session; this answers it for the student themselves, which is what a
// reload needs and what a duplicate scan has to say.
func (r *Attendance) SessionState(ctx context.Context, sessionID int64, studentID uuid.UUID) (checkedIn bool, at *time.Time, source string, points int32, err error) {
	err = r.db.QueryRow(ctx, `
		select
			(c.id is not null),
			c.checked_in_at,
			coalesce(c.source, ''),
			coalesce((
				select sum(l.points)::int from points_ledger l
				where l.session_id = $1 and l.student_id = $2 and l.origin = 'class'
			), 0)
		from (select 1) one
		left join checkins c on c.session_id = $1 and c.student_id = $2`,
		sessionID, studentID).Scan(&checkedIn, &at, &source, &points)
	return checkedIn, at, source, points, err
}

// ClassRow is one class as one student sees it: the class they can check into,
// whether they are in, and what it pays.
type ClassRow struct {
	SessionID    int64
	SessionName  string
	CourseID     int64
	CourseName   string
	Status       domain.SessionStatus
	StartsAt     *time.Time
	Points       int32
	LimitPoints  *int32
	CheckedIn    bool
	PointsEarned int32
	Awards       int32
}

// MyClasses lists the classes of one student's courses, the live one first,
// because that is the class they are standing outside. It is the roster query
// turned around: one student, many classes, instead of one class, many students.
// The cap is generous rather than tight: Home groups these rows by course, so
// a tight cap would silently drop whole courses, while a few hundred small
// rows cost little. The per-course detail query has no cap concern at all.
func (r *Attendance) MyClasses(ctx context.Context, studentID uuid.UUID) ([]ClassRow, error) {
	rows, err := r.db.Query(ctx, `
		select
			s.id, s.name, s.course_id, c.name, s.status, s.starts_at,
			cam.points, c.limit_participation_points,
			(ch.id is not null),
			coalesce(earned.points, 0),
			coalesce(earned.awards, 0)
		from enrollments e
		join courses c on c.id = e.course_id
		join attendance_sessions s on s.course_id = c.id
		join campaigns cam on cam.id = s.campaign_id
		left join checkins ch on ch.session_id = s.id and ch.student_id = $1
		left join lateral (
			select sum(l.points)::int as points, count(*)::int as awards
			from points_ledger l
			where l.session_id = s.id and l.student_id = $1 and l.origin = 'class'
		) earned on true
		where e.student_id = $1
		  and s.status in ('live', 'scheduled')
		order by
			case s.status when 'live' then 0 else 1 end,
			s.starts_at nulls last,
			s.seq
		limit 200`, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ClassRow, 0, 8)
	for rows.Next() {
		var row ClassRow
		var status string
		if err := rows.Scan(&row.SessionID, &row.SessionName, &row.CourseID, &row.CourseName,
			&status, &row.StartsAt, &row.Points, &row.LimitPoints,
			&row.CheckedIn, &row.PointsEarned, &row.Awards); err != nil {
			return nil, err
		}
		row.Status = domain.SessionStatus(status)
		out = append(out, row)
	}
	return out, rows.Err()
}

// CourseDetailRow is one session of one course as one enrolled student sees
// it on the course page: every status, unlike MyClasses, because the page
// covers the whole term including what was missed or cancelled.
type CourseDetailRow struct {
	SessionID    int64
	Seq          int16
	SessionName  string
	Status       domain.SessionStatus
	StartsAt     *time.Time
	EndsAt       *time.Time
	Points       int32
	LimitPoints  *int32
	CheckedIn    bool
	PointsEarned int32
	Awards       int32
}

// CourseSessionsForStudent returns every session of one course for one
// student, in seq order, with the student's own check-in and class points
// per session. Enrolment is the caller's to prove; this query only reads.
func (r *Attendance) CourseSessionsForStudent(ctx context.Context, courseID int64, studentID uuid.UUID) ([]CourseDetailRow, error) {
	rows, err := r.db.Query(ctx, `
		select
			s.id, s.seq, s.name, s.status, s.starts_at, s.ends_at,
			cam.points, c.limit_participation_points,
			(ch.id is not null),
			coalesce(earned.points, 0),
			coalesce(earned.awards, 0)
		from enrollments e
		join courses c on c.id = e.course_id
		join attendance_sessions s on s.course_id = c.id
		join campaigns cam on cam.id = s.campaign_id
		left join checkins ch on ch.session_id = s.id and ch.student_id = $1
		left join lateral (
			select sum(l.points)::int as points, count(*)::int as awards
			from points_ledger l
			where l.session_id = s.id and l.student_id = $1 and l.origin = 'class'
		) earned on true
		where e.student_id = $1 and s.course_id = $2
		order by s.seq, s.id`, studentID, courseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]CourseDetailRow, 0, 12)
	for rows.Next() {
		var row CourseDetailRow
		var status string
		if err := rows.Scan(&row.SessionID, &row.Seq, &row.SessionName, &status,
			&row.StartsAt, &row.EndsAt, &row.Points, &row.LimitPoints,
			&row.CheckedIn, &row.PointsEarned, &row.Awards); err != nil {
			return nil, err
		}
		row.Status = domain.SessionStatus(status)
		out = append(out, row)
	}
	return out, rows.Err()
}
