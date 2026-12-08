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

// Enroll adds students to a course. It reports how many were new.
func (r *Admin) Enroll(ctx context.Context, q Querier, courseID int64, studentIDs []uuid.UUID, actorID uuid.UUID) (int, error) {
	var added int
	for _, sid := range studentIDs {
		tag, err := q.Exec(ctx, `
			insert into enrollments (course_id, student_id, enrolled_by)
			values ($1, $2, $3)
			on conflict (course_id, student_id) do nothing`,
			courseID, sid, actorID)
		if err != nil {
			return added, err
		}
		added += int(tag.RowsAffected())
	}
	return added, nil
}

// Unenroll removes one student from a course.
func (r *Admin) Unenroll(ctx context.Context, q Querier, courseID int64, studentID uuid.UUID) (bool, error) {
	tag, err := q.Exec(ctx, `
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
		select s.id, s.wcode, s.first_name_en, s.last_name_en,
		       coalesce(s.nickname, ''), s.full_name, coalesce(s.school, ''),
		       coalesce(s.phone, ''), coalesce(s.parent_phone, ''),
		       coalesce(s.avatar_url, ''), s.is_active, s.expires_at,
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
		select id, coalesce(code, ''), name, kind, points, limit_per_student, is_active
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

// CampaignsForCourse returns the rules linked to one course, by purpose.
func (r *Admin) CampaignsForCourse(ctx context.Context, courseID int64) (map[string]int64, error) {
	rows, err := r.db.Query(ctx, `
		select campaign_id, purpose from course_campaigns where course_id = $1`, courseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]int64, 3)
	for rows.Next() {
		var id int64
		var purpose string
		if err := rows.Scan(&id, &purpose); err != nil {
			return nil, err
		}
		out[purpose] = id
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

// CourseCampaignsForEdit returns the campaign ids a course form should preselect.
func (r *Admin) CourseCampaignsForEdit(ctx context.Context, courseID int64) (map[string]int64, error) {
	return r.CampaignsForCourse(ctx, courseID)
}

// formatClassName keeps the generated names identical to the seed's.
func formatClassName(base string, seq int) string {
	return base + " " + itoa(seq)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [8]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}

// ---------------------------------------------------------------------------
// Staff
// ---------------------------------------------------------------------------

// StaffRow is one staff account with its role and permission set.
type StaffRow struct {
	ID          uuid.UUID
	Email       string
	FullName    string
	RoleID      int64
	RoleName    string
	Permissions []string
	IsActive    bool
	CreatedAt   time.Time
}

// Staff lists every account.
func (r *Admin) Staff(ctx context.Context) ([]StaffRow, error) {
	rows, err := r.db.Query(ctx, `
		select u.id, u.email, u.full_name, r.id, r.name, r.permissions, u.is_active, u.created_at
		from users u join roles r on r.id = u.role_id
		order by u.is_active desc, u.full_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]StaffRow, 0, 16)
	for rows.Next() {
		var s StaffRow
		if err := rows.Scan(&s.ID, &s.Email, &s.FullName, &s.RoleID, &s.RoleName,
			&s.Permissions, &s.IsActive, &s.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// CreateStaff inserts an account with a hashed password.
func (r *Admin) CreateStaff(ctx context.Context, q Querier, email, fullName, hash string, roleID int64, actorID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id, created_by)
		values ($1, $2, $3, $4, $5)
		returning id`, email, fullName, hash, roleID, actorID).Scan(&id)
	return id, err
}

// SetStaffActive enables or disables an account and drops its sessions when it
// is disabled, so a deactivation takes effect on the next request.
func (r *Admin) SetStaffActive(ctx context.Context, q Querier, id uuid.UUID, active bool) error {
	tag, err := q.Exec(ctx, `
		update users set is_active = $2, updated_at = now() where id = $1`, id, active)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	if !active {
		if _, err := q.Exec(ctx, `delete from auth_sessions where user_id = $1`, id); err != nil {
			return err
		}
	}
	return nil
}

// SetStaffRole changes an account's role.
func (r *Admin) SetStaffRole(ctx context.Context, q Querier, id uuid.UUID, roleID int64) error {
	tag, err := q.Exec(ctx, `
		update users set role_id = $2, updated_at = now() where id = $1`, id, roleID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// Roles lists the assignable roles.
func (r *Admin) Roles(ctx context.Context) ([]domain.Role, error) {
	rows, err := r.db.Query(ctx, `select id, name, permissions from roles order by id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Role, 0, 4)
	for rows.Next() {
		var role domain.Role
		var perms []string
		if err := rows.Scan(&role.ID, &role.Name, &perms); err != nil {
			return nil, err
		}
		role.Permissions = make([]domain.Permission, len(perms))
		for i, p := range perms {
			role.Permissions[i] = domain.Permission(p)
		}
		out = append(out, role)
	}
	return out, rows.Err()
}

// CampaignByID loads one campaign, which a campaign award needs before it can
// check the limit or the kind.
func (r *Admin) CampaignByID(ctx context.Context, id int64) (domain.Campaign, error) {
	var c domain.Campaign
	var kind string
	err := r.db.QueryRow(ctx, `
		select id, coalesce(code, ''), name, kind, points, limit_per_student, is_active
		from campaigns where id = $1`, id).
		Scan(&c.ID, &c.Code, &c.Name, &kind, &c.Points, &c.LimitPerStudent, &c.IsActive)
	if err != nil {
		return domain.Campaign{}, err
	}
	c.Kind = domain.CampaignKind(kind)
	return c, nil
}

// SetRolePermissions replaces a role's ten flags, which is the act the Warwick
// Role & Permission screen performed.
func (r *Admin) SetRolePermissions(ctx context.Context, q Querier, id int64, permissions []string) error {
	tag, err := q.Exec(ctx, `
		update roles set permissions = $2, updated_at = now() where id = $1`, id, permissions)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// RoleByID loads one role with its flags.
func (r *Admin) RoleByID(ctx context.Context, id int64) (domain.Role, error) {
	var role domain.Role
	var perms []string
	err := r.db.QueryRow(ctx, `
		select id, name, permissions from roles where id = $1`, id).
		Scan(&role.ID, &role.Name, &perms)
	if err != nil {
		return domain.Role{}, err
	}
	role.Permissions = make([]domain.Permission, len(perms))
	for i, p := range perms {
		role.Permissions[i] = domain.Permission(p)
	}
	return role, nil
}

// StaffSessions lists the live sessions of one account, which the plan's session
// list needs so a person can see where they are signed in.
func (r *Admin) StaffSessions(ctx context.Context, userID uuid.UUID) ([]SessionRow, error) {
	rows, err := r.db.Query(ctx, `
		select id, ip::text, coalesce(user_agent, ''), created_at, last_seen_at, expires_at
		from auth_sessions
		where user_id = $1 and expires_at > now()
		order by last_seen_at desc`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SessionRow
	for rows.Next() {
		var s SessionRow
		if err := rows.Scan(&s.ID, &s.IP, &s.UserAgent, &s.CreatedAt, &s.LastSeenAt, &s.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// SessionRow is one signed-in browser.
type SessionRow struct {
	ID         string
	IP         string
	UserAgent  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// RevokeSession ends one session other than the caller's own, so a person can
// sign out a browser they no longer have.
func (r *Admin) RevokeSession(ctx context.Context, q Querier, userID uuid.UUID, sessionID string) (bool, error) {
	tag, err := q.Exec(ctx, `
		delete from auth_sessions where id = $1 and user_id = $2`, sessionID, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
