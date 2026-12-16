package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
)

// Attendance reads the roster and writes check-ins.
type Attendance struct{ db Querier }

func NewAttendance(db Querier) *Attendance { return &Attendance{db: db} }

// SessionLock is the session row a scan or a room transition takes under
// FOR SHARE or FOR UPDATE. It carries exactly what the locked re-reads judge: the live
// status, the course identity (enrolment is rechecked against this course,
// never a caller's earlier snapshot) and whether that course is still
// published. Finding 08: every session transition -- scan record, close,
// reopen, rotate, restart -- takes this row lock first, in this order, so
// whichever transaction commits first wins whole and the loser re-reads.
type SessionLock struct {
	ID             int64
	CourseID       int64
	CampaignID     int64
	Status         domain.SessionStatus
	CourseIsActive bool
	// Generation is the session's QR cycle generation (migration 0016) at
	// lock time. A QR scan presented under the lock must carry exactly it.
	Generation int64
	QRPaused   bool
}

// LockSession selects the session row FOR UPDATE over q and returns its
// locked state. ErrNoRows when no such session.
func (r *Attendance) LockSession(ctx context.Context, q Querier, sessionID int64) (SessionLock, error) {
	return readSessionLocked(ctx, q, sessionID, "for update of s for share of c")
}

// ShareSession lets independent ledger transactions read a room concurrently.
// Transitions still take LockSession and must wait for all readers to finish.
func (r *Attendance) ShareSession(ctx context.Context, q Querier, sessionID int64) (SessionLock, error) {
	return readSessionLocked(ctx, q, sessionID, "for share of s, c")
}

func readSessionLocked(ctx context.Context, q Querier, sessionID int64, clause string) (SessionLock, error) {
	var locked SessionLock
	err := q.QueryRow(ctx, `
		select s.id, s.course_id, s.campaign_id, s.status, c.is_active, s.qr_cycle_generation, s.qr_paused
		from attendance_sessions s
		join courses c on c.id = s.course_id
		where s.id = $1
		`+clause, sessionID).Scan(
		&locked.ID, &locked.CourseID, &locked.CampaignID, &locked.Status, &locked.CourseIsActive, &locked.Generation, &locked.QRPaused)
	if err != nil {
		return SessionLock{}, err
	}
	return locked, nil
}

// SetSessionStatusQ is Courses.SetSessionStatus inside a caller's
// transaction -- the room transitions stamp the status while holding the
// session lock, never as a separate autocommit.
func (r *Attendance) SetSessionStatusQ(ctx context.Context, q Querier, id int64, status domain.SessionStatus, actorID any) error {
	return setSessionStatus(ctx, q, id, status, actorID)
}

// BumpSessionGenerationQ increments the session's QR cycle generation
// inside the caller's transaction (the caller holds the session lock, so
// the increment is atomic against scans and other transitions) and
// returns the new generation. Reopen and restart bump; plain rotation
// within a cycle does not.
func (r *Attendance) BumpSessionGenerationQ(ctx context.Context, q Querier, sessionID int64) (int64, error) {
	var generation int64
	err := q.QueryRow(ctx, `
		update attendance_sessions
		set qr_cycle_generation = qr_cycle_generation + 1
		where id = $1
		returning qr_cycle_generation`, sessionID).Scan(&generation)
	return generation, err
}

// SessionGeneration returns the session's current QR cycle generation.
func (r *Attendance) SessionGeneration(ctx context.Context, sessionID int64) (int64, error) {
	return r.SessionGenerationQ(ctx, r.db, sessionID)
}

// SessionGenerationQ is SessionGeneration over a caller's transaction.
func (r *Attendance) SessionGenerationQ(ctx context.Context, q Querier, sessionID int64) (int64, error) {
	var generation int64
	err := q.QueryRow(ctx, `
		select qr_cycle_generation from attendance_sessions where id = $1`,
		sessionID).Scan(&generation)
	return generation, err
}

func SetQRPaused(ctx context.Context, q Querier, id int64, paused bool) error {
	_, err := q.Exec(ctx, "update attendance_sessions set qr_paused=$2 where id=$1", id, paused)
	return err
}

const PausedRotation int16 = -1

// RotationState returns the current rotation and cycle generation in one
// snapshot statement, so a room display can never pair a new generation
// with the previous cycle's rotation (or vice versa) when a restart lands
// between two reads. ErrNoRows when no such session.
func (r *Attendance) RotationState(ctx context.Context, sessionID int64) (rotation int16, generation int64, err error) {
	err = r.db.QueryRow(ctx, `
		select s.qr_cycle_generation,
		       case when s.qr_paused then -1 else coalesce((select max(rotation) from qr_rotations where session_id = s.id), 0) end
		from attendance_sessions s
		where s.id = $1`, sessionID).Scan(&generation, &rotation)
	return rotation, generation, err
}

// CurrentRotation returns the highest QR rotation issued for a session, or
// 0 when none has been issued yet. The room writes rotations; every reader
// (room display, scan resolution) reads them through here so the query
// exists once.
func (r *Attendance) CurrentRotation(ctx context.Context, sessionID int64) (int16, error) {
	return r.CurrentRotationQ(ctx, r.db, sessionID)
}

// CurrentRotationQ is CurrentRotation over a caller's transaction: the
// scan revalidates the token's rotation under the session lock, where no
// rotate/restart can interleave.
func (r *Attendance) CurrentRotationQ(ctx context.Context, q Querier, sessionID int64) (int16, error) {
	var rotation int16
	err := q.QueryRow(ctx, `
		select coalesce(max(rotation), 0) from qr_rotations where session_id = $1`,
		sessionID).Scan(&rotation)
	if errors.Is(err, ErrNoRows) {
		return 0, nil
	}
	return rotation, err
}

// DeleteRotations removes every issued QR rotation for a session. The room
// calls it when a closed class reopens and when a spent cycle restarts, so a
// new cycle never resurrects codes from the old one.
func (r *Attendance) DeleteRotations(ctx context.Context, sessionID int64) error {
	return r.DeleteRotationsQ(ctx, r.db, sessionID)
}

// DeleteRotationsQ is DeleteRotations over a caller's transaction.
func (r *Attendance) DeleteRotationsQ(ctx context.Context, q Querier, sessionID int64) error {
	_, err := q.Exec(ctx, `
		delete from qr_rotations where session_id = $1`, sessionID)
	return err
}

// InsertRotation records a newly issued QR rotation, expiring at expiresAt.
// Idempotent: issuing the same rotation twice keeps the first row, matching
// the room's reopen path re-issuing rotation 0.
func (r *Attendance) InsertRotation(ctx context.Context, sessionID int64, rotation int16, expiresAt time.Time, actorID uuid.UUID) error {
	return r.InsertRotationQ(ctx, r.db, sessionID, rotation, expiresAt, actorID)
}

// InsertRotationQ is InsertRotation over a caller's transaction.
func (r *Attendance) InsertRotationQ(ctx context.Context, q Querier, sessionID int64, rotation int16, expiresAt time.Time, actorID uuid.UUID) error {
	_, err := q.Exec(ctx, `
		insert into qr_rotations (session_id, rotation, expires_at, issued_by)
		values ($1, $2, $3, $4)
		on conflict (session_id, rotation) do nothing`,
		sessionID, rotation, expiresAt, actorID)
	return err
}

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
			`+studentColumns+`,
			coalesce(b.balance, 0),
			(c.id is not null)                        as checked_in,
			c.checked_in_at,
			coalesce(c.source, ''),
			coalesce(actor.full_name, ''),
			pts.correctable,
   coalesce(pts.awarded, 0)                   as awarded_this_session,
			coalesce(cpts.awarded, 0)                  as awarded_from_campaign
		from enrollments e
		join attendance_sessions sess on sess.id = $1 and sess.course_id = e.course_id
		join students s on s.id = e.student_id
		left join point_balances b on b.student_id = s.id
		left join checkins c on c.session_id = sess.id and c.student_id = s.id
		left join users actor on actor.id = c.actor_id
		left join lateral (
			select sum(l.points)::int as awarded,
    coalesce(jsonb_agg(jsonb_build_object('entry_id', l.id, 'points', l.points, 'created_at', l.created_at)
      order by l.id desc) filter (where l.actor_id is not null and l.points > 0 and
      not exists (select 1 from points_ledger rev where rev.corrects_entry_id=l.id)), '[]'::jsonb) as correctable
			from points_ledger l
			where l.student_id = s.id and l.session_id = sess.id and l.origin = 'class'
			  and l.corrects_entry_id is null
		) pts on true
		left join lateral (
			select count(*)::int as awarded
			from points_ledger l
			where l.student_id = s.id and l.campaign_id = sess.campaign_id
			  and l.session_id = sess.id and l.actor_id is null
			  and l.corrects_entry_id is null
		) cpts on true
		where s.is_active
		order by s.full_name, s.id`, sessionID)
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
			&e.Student.PhoneHash, &e.Student.ParentPhoneHash, &e.Student.PhoneEnc, &e.Student.ParentPhoneEnc, &e.Student.AvatarURL,
			&e.Student.IsActive, &e.Student.ExpiresAt, &e.Student.Balance,
			&e.CheckedIn, &e.CheckedInAt, &e.Source, &e.ActorName,
			&e.CorrectableAwards, &e.AwardedThisSession, &e.AwardedFromCampaign,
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
	if errors.Is(err, ErrNoRows) {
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

// AwardsFromCampaignInSession counts one student's awards from a campaign
// inside one class session. A course's classes share one attendance campaign
// in this design, so the campaign limit for a class award must be judged per
// class — the source system gave every class its own campaign, which made
// "limit 1" mean once per class. Scoping the count by session keeps that
// meaning here; the per-class participation cap still bounds the total.
func (r *Attendance) AwardsFromCampaignInSession(ctx context.Context, q Querier, campaignID, sessionID int64, studentID uuid.UUID) (int32, error) {
	var n int32
	err := q.QueryRow(ctx, `
		select count(*)::int
		from points_ledger
		where campaign_id = $1 and student_id = $2 and session_id = $3 and actor_id is null
		  and corrects_entry_id is null`,
		campaignID, studentID, sessionID).Scan(&n)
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
		select `+campaignColumns+`
		from campaigns where id = $1`, id).
		Scan(&c.ID, &c.Code, &c.Name, &kind, &c.Points, &c.LimitPerStudent, &c.IsActive)
	if err != nil {
		return domain.Campaign{}, err
	}
	c.Kind = domain.CampaignKind(kind)
	return c, nil
}

// StudentSessionSnapshot keeps attendance, enrolment and the two award
// counts in one read. Corrections never reopen either cap.
type StudentSessionSnapshot struct {
	CheckedIn, Enrolled        bool
	At                         *time.Time
	Source                     string
	Earned, Awarded, Automatic int32
}

func (r *Attendance) SessionState(ctx context.Context, session domain.Session, studentID uuid.UUID) (StudentSessionSnapshot, error) {
	var row StudentSessionSnapshot
	err := r.db.QueryRow(ctx, `
        select c.id is not null, c.checked_in_at, coalesce(c.source, ''),
               exists(select 1 from enrollments where student_id=$2 and course_id=$3),
               totals.earned, totals.awarded, totals.automatic
        from (
            select coalesce(sum(points) filter (where origin='class'),0)::int earned,
                   coalesce(sum(points) filter (where origin='class' and corrects_entry_id is null),0)::int awarded,
                   count(*) filter (where campaign_id=$4 and actor_id is null and corrects_entry_id is null)::int automatic
            from points_ledger where session_id=$1 and student_id=$2
        ) totals
        left join checkins c on c.session_id=$1 and c.student_id=$2`,
		session.ID, studentID, session.CourseID, session.CampaignID).
		Scan(&row.CheckedIn, &row.At, &row.Source, &row.Enrolled, &row.Earned, &row.Awarded, &row.Automatic)
	return row, err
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

// HomeCourseRow is one session of one enrolled course as the student's
// Home sees it, course meta repeated per row. A course with no sessions
// still yields one row (SessionID 0) so Home can list it honestly.
type HomeCourseRow struct {
	CourseID     int64
	CourseName   string
	TeacherName  string
	StartsOn     time.Time
	EndsOn       time.Time
	SessionID    int64
	Seq          int16
	SessionName  string
	Status       domain.SessionStatus
	StartsAt     *time.Time
	Points       int32
	CheckedIn    bool
	PointsEarned int32
}

// HomeCourseSummaries returns every session (every status) of every course
// the student is enrolled in, in course then seq order, with the student's
// own check-in and class points per session. Home aggregates these rows
// into per-course summaries; the aggregation rules live in the service so
// they stay identical to CourseDetail's.
func (r *Attendance) HomeCourseSummaries(ctx context.Context, studentID uuid.UUID) ([]HomeCourseRow, error) {
	rows, err := r.db.Query(ctx, `
		select
			c.id, c.name, coalesce(u.full_name, ''),
			c.starts_on::timestamptz, c.ends_on::timestamptz,
			coalesce(s.id, 0), coalesce(s.seq, 0), coalesce(s.name, ''),
			coalesce(s.status, ''), s.starts_at,
			coalesce(cam.points, 0),
			(ch.id is not null),
			coalesce(earned.points, 0)
		from enrollments e
		join courses c on c.id = e.course_id
		left join users u on u.id = c.teacher_id
		left join attendance_sessions s on s.course_id = c.id
		left join campaigns cam on cam.id = s.campaign_id
		left join checkins ch on ch.session_id = s.id and ch.student_id = $1
		left join lateral (
			select sum(l.points)::int as points
			from points_ledger l
			where l.session_id = s.id and l.student_id = $1 and l.origin = 'class'
		) earned on true
		where e.student_id = $1
		order by c.id, s.seq nulls last, s.id nulls last`, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]HomeCourseRow, 0, 16)
	for rows.Next() {
		var row HomeCourseRow
		var status string
		if err := rows.Scan(&row.CourseID, &row.CourseName, &row.TeacherName,
			&row.StartsOn, &row.EndsOn, &row.SessionID, &row.Seq, &row.SessionName,
			&status, &row.StartsAt, &row.Points, &row.CheckedIn, &row.PointsEarned); err != nil {
			return nil, err
		}
		row.Status = domain.SessionStatus(status)
		out = append(out, row)
	}
	return out, rows.Err()
}

// SessionPoints is what one attendance at this session earns: its
// campaign's points. 0 when the session or its campaign cannot be found,
// which the catalogue reads as "distance in points, not classes".
func (r *Attendance) SessionPoints(ctx context.Context, sessionID int64) (int32, error) {
	var points int32
	err := r.db.QueryRow(ctx, `
		select c.points
		from attendance_sessions s
		join campaigns c on c.id = s.campaign_id and c.is_active
		where s.id = $1`, sessionID).Scan(&points)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil
		}
		return 0, err
	}
	return points, nil
}

func (r *Attendance) RotationExpiry(ctx context.Context, id int64, rotation int16, generation int64) (time.Time, error) {
	var expiry time.Time
	err := r.db.QueryRow(ctx, `select q.expires_at from qr_rotations q join attendance_sessions s on s.id=q.session_id where s.id=$1 and q.rotation=$2 and s.qr_cycle_generation=$3`, id, rotation, generation).Scan(&expiry)
	return expiry, err
}
