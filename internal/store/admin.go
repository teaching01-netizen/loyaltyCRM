package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
)

// Admin writes the surfaces a coordinator maintains: courses, campaigns,
// students and their enrolments. Reads live in the other repositories; these are
// the mutations, written here so the service has one place to call.
type Admin struct{ db Querier }

func NewAdmin(db Querier) *Admin { return &Admin{db: db} }

// CourseInput is what a create or edit carries. TeacherID is optional because a
// course can exist before its teacher is assigned.
type CourseInput struct {
	Name        string
	Detail      string
	ImageURL    string
	TeacherID   *uuid.UUID
	StartsOn    time.Time
	EndsOn      time.Time
	IsActive    bool
	LimitPoints *int32
	ActorID     uuid.UUID
	Campaigns   []CourseCampaign
	ClassCount  int
	SessionName string
}

// CourseCampaign links a campaign to a course for one purpose.
type CourseCampaign struct {
	CampaignID int64
	Purpose    string
}

// CreateCourse inserts a course, its campaign links and its class sessions in
// one transaction, and returns the new id.
func (r *Admin) CreateCourse(ctx context.Context, q Querier, in CourseInput) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		insert into courses
			(name, detail, image_url, teacher_id, starts_on, ends_on, is_active,
			 limit_participation_points, created_by)
		values ($1, nullif($2,''), nullif($3,''), $4, $5::date, $6::date, $7, $8, $9)
		returning id`,
		in.Name, in.Detail, in.ImageURL, in.TeacherID,
		in.StartsOn.Format("2006-01-02"), in.EndsOn.Format("2006-01-02"),
		in.IsActive, in.LimitPoints, in.ActorID).Scan(&id)
	if err != nil {
		return 0, err
	}

	for _, c := range in.Campaigns {
		if _, err := q.Exec(ctx, `
			insert into course_campaigns (course_id, campaign_id, purpose)
			values ($1, $2, $3)
			on conflict do nothing`, id, c.CampaignID, c.Purpose); err != nil {
			return 0, err
		}
	}

	// Classes are generated from the attendance campaign, because a session
	// without a campaign has no point rule and no QR token.
	var attendanceCampaign *int64
	for _, c := range in.Campaigns {
		if c.Purpose == "attendance" {
			v := c.CampaignID
			attendanceCampaign = &v
			break
		}
	}
	if attendanceCampaign != nil && in.ClassCount > 0 {
		for seq := 1; seq <= in.ClassCount; seq++ {
			name := in.SessionName
			if name == "" {
				name = "Class Attendance"
			}
			if _, err := q.Exec(ctx, `
				insert into attendance_sessions (course_id, campaign_id, seq, name)
				values ($1, $2, $3, $4)
				on conflict (course_id, seq) do nothing`,
				id, *attendanceCampaign, seq, formatClassName(name, seq)); err != nil {
				return 0, err
			}
		}
	}
	return id, nil
}

// UpdateCourse edits the fields a coordinator may change. The campaign links and
// the generated classes are left alone: changing them would orphan check-ins.
func (r *Admin) UpdateCourse(ctx context.Context, q Querier, id int64, in CourseInput) error {
	tag, err := q.Exec(ctx, `
		update courses set
			name = $2, detail = nullif($3,''), image_url = nullif($4,''),
			teacher_id = $5, starts_on = $6::date, ends_on = $7::date,
			is_active = $8, limit_participation_points = $9, updated_by = $10,
			updated_at = now()
		where id = $1`,
		id, in.Name, in.Detail, in.ImageURL, in.TeacherID,
		in.StartsOn.Format("2006-01-02"), in.EndsOn.Format("2006-01-02"),
		in.IsActive, in.LimitPoints, in.ActorID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// SetCourseActive is the inline toggle.
func (r *Admin) SetCourseActive(ctx context.Context, q Querier, id int64, active bool, actorID uuid.UUID) error {
	tag, err := q.Exec(ctx, `
		update courses set is_active = $2, updated_by = $3, updated_at = now()
		where id = $1`, id, active, actorID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// Enroll adds students to a course and returns the ids that were new.
// The caller needs the new ids, not just the count, because an enrolment
// campaign pays the students who actually joined in this call.
func (r *Admin) Enroll(ctx context.Context, q Querier, courseID int64, studentIDs []uuid.UUID, actorID uuid.UUID) ([]uuid.UUID, error) {
	added := make([]uuid.UUID, 0, len(studentIDs))
	for _, sid := range studentIDs {
		tag, err := q.Exec(ctx, `
			insert into enrollments (course_id, student_id, enrolled_by)
			values ($1, $2, $3)
			on conflict (course_id, student_id) do nothing`,
			courseID, sid, actorID)
		if err != nil {
			return added, err
		}
		if tag.RowsAffected() > 0 {
			added = append(added, sid)
		}
	}
	return added, nil
}

// Unenroll removes one student from a course.
func (r *Admin) Unenroll(ctx context.Context, courseID int64, studentID uuid.UUID) (bool, error) {
	tag, err := r.db.Exec(ctx, `
		delete from enrollments where course_id = $1 and student_id = $2`,
		courseID, studentID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// EnrolledStudents lists a course roster for the enrolment screen.
func (r *Admin) EnrolledStudents(ctx context.Context, courseID int64) ([]domain.Student, error) {
	rows, err := r.db.Query(ctx, `
		select `+studentColumns+`,
		       coalesce(b.balance, 0)
		from enrollments e
		join students s on s.id = e.student_id
		left join point_balances b on b.student_id = s.id
		where e.course_id = $1
		order by s.full_name`, courseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Student, 0, 32)
	for rows.Next() {
		s, err := scanStudent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------------------
// Campaigns
// ---------------------------------------------------------------------------

// CampaignInput is a point rule's editable shape.
type CampaignInput struct {
	Code            string
	Name            string
	Kind            domain.CampaignKind
	Points          int32
	LimitPerStudent *int32
	IsActive        bool
}

// CreateCampaign inserts a rule and returns its id.
func (r *Admin) CreateCampaign(ctx context.Context, q Querier, in CampaignInput) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		insert into campaigns (code, name, kind, points, limit_per_student, is_active)
		values (nullif($1,''), $2, $3, $4, $5, $6)
		returning id`,
		in.Code, in.Name, string(in.Kind), in.Points, in.LimitPerStudent, in.IsActive).Scan(&id)
	return id, err
}

// UpdateCampaign edits a rule.
func (r *Admin) UpdateCampaign(ctx context.Context, q Querier, id int64, in CampaignInput) error {
	tag, err := q.Exec(ctx, `
		update campaigns set
			code = nullif($2,''), name = $3, kind = $4, points = $5,
			limit_per_student = $6, is_active = $7, updated_at = now()
		where id = $1`,
		id, in.Code, in.Name, string(in.Kind), in.Points, in.LimitPerStudent, in.IsActive)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// Campaigns lists every rule, for the admin table and the course form.
func (r *Admin) Campaigns(ctx context.Context, kind string) ([]domain.Campaign, error) {
	rows, err := r.db.Query(ctx, `
		select `+campaignColumns+`
		from campaigns
		where ($1 = '' or kind = $1)
		order by kind, name`, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Campaign, 0, 32)
	for rows.Next() {
		var c domain.Campaign
		var k string
		if err := rows.Scan(&c.ID, &c.Code, &c.Name, &k, &c.Points,
			&c.LimitPerStudent, &c.IsActive); err != nil {
			return nil, err
		}
		c.Kind = domain.CampaignKind(k)
		out = append(out, c)
	}
	return out, rows.Err()
}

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

// CreateReward and UpdateReward live here so the catalogue is creatable.
func (r *Admin) CreateReward(ctx context.Context, q Querier, in RewardInput) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		insert into rewards (name, description, image_url, points, starts_on, ends_on, is_active, ordering)
		values ($1, nullif($2,''), nullif($3,''), $4, $5::date, $6::date, $7, $8)
		returning id`,
		in.Name, in.Description, in.ImageURL, in.Points,
		in.StartsOn.Format("2006-01-02"), in.EndsOn.Format("2006-01-02"),
		in.IsActive, in.Ordering).Scan(&id)
	return id, err
}

// UpdateReward edits a catalogue entry.
func (r *Admin) UpdateReward(ctx context.Context, q Querier, id int64, in RewardInput) error {
	tag, err := q.Exec(ctx, `
		update rewards set
			name = $2, description = nullif($3,''), image_url = nullif($4,''),
			points = $5, starts_on = $6::date, ends_on = $7::date,
			is_active = $8, ordering = $9
		where id = $1`,
		id, in.Name, in.Description, in.ImageURL, in.Points,
		in.StartsOn.Format("2006-01-02"), in.EndsOn.Format("2006-01-02"),
		in.IsActive, in.Ordering)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// RewardInput is the editable shape of a reward.
type RewardInput struct {
	Name        string
	Description string
	ImageURL    string
	Points      int32
	StartsOn    time.Time
	EndsOn      time.Time
	IsActive    bool
	Ordering    int32
}

// CourseCampaignLinks is the full link set for the course form: the single
// enrolment and attendance campaigns, plus every "other" campaign. The map
// shape cannot carry the others, which is why this exists beside it.
type CourseCampaignLinks struct {
	EnrollmentID *int64
	AttendanceID *int64
	OtherIDs     []int64
}

// CourseCampaignLinksFor returns the links of one course.
func (r *Admin) CourseCampaignLinksFor(ctx context.Context, courseID int64) (CourseCampaignLinks, error) {
	rows, err := r.db.Query(ctx, `
		select campaign_id, purpose from course_campaigns where course_id = $1
		order by campaign_id`, courseID)
	if err != nil {
		return CourseCampaignLinks{}, err
	}
	defer rows.Close()

	out := CourseCampaignLinks{OtherIDs: []int64{}}
	for rows.Next() {
		var id int64
		var purpose string
		if err := rows.Scan(&id, &purpose); err != nil {
			return CourseCampaignLinks{}, err
		}
		switch purpose {
		case "enrollment":
			v := id
			out.EnrollmentID = &v
		case "attendance":
			v := id
			out.AttendanceID = &v
		case "other":
			out.OtherIDs = append(out.OtherIDs, id)
		}
	}
	return out, rows.Err()
}

// CampaignCourseIDs returns the courses a campaign is attached to through
// "other" links. A specify-course campaign awards only students enrolled in
// one of these courses.
func (r *Admin) CampaignCourseIDs(ctx context.Context, q Querier, campaignID int64) ([]int64, error) {
	rows, err := q.Query(ctx, `
		select course_id from course_campaigns
		where campaign_id = $1 and purpose = 'other'
		order by course_id`, campaignID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]int64, 0, 4)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
