package service

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Admin is the write surface a coordinator maintains: courses, campaigns,
// students, enrolments and the reward catalogue. Every method validates here,
// because the database constraints are the last line, not the first message.
type Admin struct {
	admin    *store.Admin
	course   *store.Courses
	sessions *store.StudentSessions
	audit    *Audit
	db       *store.Store
	now      func() time.Time
}

// NewAdmin wires the admin service.
func NewAdmin(db *store.Store) *Admin {
	return &Admin{
		admin:    store.NewAdmin(db.Pool()),
		course:   store.NewCourses(db.Pool()),
		sessions: store.NewStudentSessions(db.Pool()),
		audit:    NewAudit(db),
		db:       db,
		now:      time.Now,
	}
}

var wcodePattern = regexp.MustCompile(`^W[0-9]{6}$`)

// CourseDraft is the validated form of a course create or edit.
type CourseDraft struct {
	Name               string
	Detail             string
	ImageURL           string
	TeacherID          *uuid.UUID
	StartsOn           time.Time
	EndsOn             time.Time
	IsActive           bool
	LimitPoints        *int32
	EnrollmentCampaign *int64
	AttendanceCampaign *int64
	// Clear*Campaign are update-only: remove the link instead of keeping
	// it. A nil campaign alone cannot say "clear", because on update nil
	// means "leave it alone" -- the form must be able to say both.
	ClearEnrollmentCampaign bool
	ClearAttendanceCampaign bool
	ClassCount              int
}

// CreateCourse writes the course, its campaign links and its classes.
func (a *Admin) CreateCourse(ctx context.Context, d CourseDraft, actor domain.User) (int64, error) {
	if err := validateCourse(d); err != nil {
		return 0, err
	}

	in := store.CourseInput{
		Name:        strings.TrimSpace(d.Name),
		Detail:      strings.TrimSpace(d.Detail),
		ImageURL:    strings.TrimSpace(d.ImageURL),
		TeacherID:   d.TeacherID,
		StartsOn:    d.StartsOn,
		EndsOn:      d.EndsOn,
		IsActive:    d.IsActive,
		LimitPoints: d.LimitPoints,
		ActorID:     actor.ID,
		ClassCount:  d.ClassCount,
	}
	if d.EnrollmentCampaign != nil {
		in.Campaigns = append(in.Campaigns, store.CourseCampaign{CampaignID: *d.EnrollmentCampaign, Purpose: "enrollment"})
	}
	if d.AttendanceCampaign != nil {
		in.Campaigns = append(in.Campaigns, store.CourseCampaign{CampaignID: *d.AttendanceCampaign, Purpose: "attendance"})
	}

	id, err := store.InTxValue(ctx, a.db, func(tx pgx.Tx) (int64, error) {
		return a.admin.CreateCourse(ctx, tx, in)
	})
	if err != nil {
		if store.IsUniqueViolation(err, "") {
			return 0, errs.FieldValidation("name", "A course with that name already exists this cycle.")
		}
		return 0, errs.Internal(err)
	}
	return id, nil
}

// UpdateCourse edits the fields the form owns.
func (a *Admin) UpdateCourse(ctx context.Context, id int64, d CourseDraft, actor domain.User) error {
	if err := validateCourse(d); err != nil {
		return err
	}

	in := store.CourseInput{
		Name:        strings.TrimSpace(d.Name),
		Detail:      strings.TrimSpace(d.Detail),
		ImageURL:    strings.TrimSpace(d.ImageURL),
		TeacherID:   d.TeacherID,
		StartsOn:    d.StartsOn,
		EndsOn:      d.EndsOn,
		IsActive:    d.IsActive,
		LimitPoints: d.LimitPoints,
		ActorID:     actor.ID,
	}

	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.UpdateCourse(ctx, tx, id, in); err != nil {
			if err == store.ErrNoRows {
				return errs.NotFound("course")
			}
			return err
		}
		// Only the campaign links are reassignable. The class rows stay, because
		// a class that already has a check-in cannot silently change its rule.
		for _, link := range []struct {
			purpose string
			id      *int64
			clear   bool
		}{
			{"enrollment", d.EnrollmentCampaign, d.ClearEnrollmentCampaign},
			{"attendance", d.AttendanceCampaign, d.ClearAttendanceCampaign},
		} {
			purpose, campaignID := link.purpose, link.id
			if campaignID == nil && !link.clear {
				continue
			}
			if _, err := tx.Exec(ctx, `
				delete from course_campaigns where course_id = $1 and purpose = $2`,
				id, purpose); err != nil {
				return err
			}
			if campaignID != nil {
				if _, err := tx.Exec(ctx, `
					insert into course_campaigns (course_id, campaign_id, purpose)
					values ($1, $2, $3) on conflict do nothing`,
					id, *campaignID, purpose); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return errs.As(err)
	}
	return nil
}

// SetCourseActive is the list's inline toggle.
func (a *Admin) SetCourseActive(ctx context.Context, id int64, active bool, actor domain.User) error {
	if err := a.admin.SetCourseActive(ctx, a.db.Pool(), id, active, actor.ID); err != nil {
		if err == store.ErrNoRows {
			return errs.NotFound("course")
		}
		return errs.Internal(err)
	}
	return nil
}

// Enroll adds students and reports how many were new.
func (a *Admin) Enroll(ctx context.Context, courseID int64, studentIDs []uuid.UUID, actor domain.User) (int, error) {
	if len(studentIDs) == 0 {
		return 0, errs.Validation("Choose at least one student.")
	}
	if len(studentIDs) > 500 {
		return 0, errs.Validation("Enrol at most 500 students at a time.")
	}

	var added int
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		added, err = a.admin.Enroll(ctx, tx, courseID, studentIDs, actor.ID)
		return err
	})
	if err != nil {
		if store.IsForeignKeyViolation(err) {
			return 0, errs.Validation("One of those students no longer exists.")
		}
		return 0, errs.Internal(err)
	}
	return added, nil
}

// Unenroll removes one student.
func (a *Admin) Unenroll(ctx context.Context, courseID int64, studentID uuid.UUID, actor domain.User) error {
	ok, err := a.admin.Unenroll(ctx, a.db.Pool(), courseID, studentID)
	if err != nil {
		return errs.Internal(err)
	}
	if !ok {
		return errs.NotFound("enrolment")
	}
	return nil
}

// EnrolledStudents is the roster the enrolment screen renders.
func (a *Admin) EnrolledStudents(ctx context.Context, courseID int64) ([]domain.Student, error) {
	rows, err := a.admin.EnrolledStudents(ctx, courseID)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return rows, nil
}

// CampaignDraft is a validated point rule.
type CampaignDraft struct {
	Code            string
	Name            string
	Kind            domain.CampaignKind
	Points          int32
	LimitPerStudent *int32
	IsActive        bool
}

// CreateCampaign writes a point rule.
func (a *Admin) CreateCampaign(ctx context.Context, d CampaignDraft) (int64, error) {
	if err := validateCampaign(&d); err != nil {
		return 0, err
	}
	id, err := a.admin.CreateCampaign(ctx, a.db.Pool(), store.CampaignInput{
		Code:            strings.TrimSpace(d.Code),
		Name:            strings.TrimSpace(d.Name),
		Kind:            d.Kind,
		Points:          d.Points,
		LimitPerStudent: d.LimitPerStudent,
		IsActive:        d.IsActive,
	})
	if err != nil {
		if store.IsUniqueViolation(err, "campaigns_code_key") {
			return 0, errs.FieldValidation("code", "That campaign code is already used.")
		}
		return 0, errs.Internal(err)
	}
	return id, nil
}

// UpdateCampaign edits a rule.
func (a *Admin) UpdateCampaign(ctx context.Context, id int64, d CampaignDraft) error {
	if err := validateCampaign(&d); err != nil {
		return err
	}
	err := a.admin.UpdateCampaign(ctx, a.db.Pool(), id, store.CampaignInput{
		Code:            strings.TrimSpace(d.Code),
		Name:            strings.TrimSpace(d.Name),
		Kind:            d.Kind,
		Points:          d.Points,
		LimitPerStudent: d.LimitPerStudent,
		IsActive:        d.IsActive,
	})
	if err != nil {
		if err == store.ErrNoRows {
			return errs.NotFound("campaign")
		}
		if store.IsUniqueViolation(err, "campaigns_code_key") {
			return errs.FieldValidation("code", "That campaign code is already used.")
		}
		return errs.Internal(err)
	}
	return nil
}

// Campaigns lists rules, optionally one kind.
func (a *Admin) Campaigns(ctx context.Context, kind string) ([]domain.Campaign, error) {
	if kind != "" && !domain.CampaignKind(kind).Valid() {
		return nil, errs.FieldValidation("kind", "That campaign kind is not valid.")
	}
	rows, err := a.admin.Campaigns(ctx, kind)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return rows, nil
}

// StudentDraft is a validated student record.
type StudentDraft struct {
	WCode       string
	FirstNameEN string
	LastNameEN  string
	Nickname    string
	School      string
	Phone       string
	ParentPhone string
	AvatarURL   string
}

// CreateStudent writes a student.
func (a *Admin) CreateStudent(ctx context.Context, d StudentDraft) (uuid.UUID, error) {
	if err := validateStudent(&d); err != nil {
		return uuid.Nil, err
	}
	id, err := a.admin.CreateStudent(ctx, a.db.Pool(), store.StudentInput{
		WCode:       strings.ToUpper(strings.TrimSpace(d.WCode)),
		FirstNameEN: strings.TrimSpace(d.FirstNameEN),
		LastNameEN:  strings.TrimSpace(d.LastNameEN),
		Nickname:    strings.TrimSpace(d.Nickname),
		School:      strings.TrimSpace(d.School),
		Phone:       onlyDigits(d.Phone),
		ParentPhone: onlyDigits(d.ParentPhone),
		AvatarURL:   strings.TrimSpace(d.AvatarURL),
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

// UpdateStudent edits a record.
func (a *Admin) UpdateStudent(ctx context.Context, id uuid.UUID, d StudentDraft) error {
	if err := validateStudent(&d); err != nil {
		return err
	}
	err := a.admin.UpdateStudent(ctx, a.db.Pool(), id, store.StudentInput{
		WCode:       strings.ToUpper(strings.TrimSpace(d.WCode)),
		FirstNameEN: strings.TrimSpace(d.FirstNameEN),
		LastNameEN:  strings.TrimSpace(d.LastNameEN),
		Nickname:    strings.TrimSpace(d.Nickname),
		School:      strings.TrimSpace(d.School),
		Phone:       onlyDigits(d.Phone),
		ParentPhone: onlyDigits(d.ParentPhone),
		AvatarURL:   strings.TrimSpace(d.AvatarURL),
	})
	if err != nil {
		if err == store.ErrNoRows {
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

// Terminate deactivates a student.
func (a *Admin) Terminate(ctx context.Context, id uuid.UUID) error {
	if err := a.admin.Terminate(ctx, a.db.Pool(), id); err != nil {
		if err == store.ErrNoRows {
			return errs.Conflict("That student is already terminated.")
		}
		return errs.Internal(err)
	}

	// A closed account keeps no live device. Without this, a terminated student
	// would keep browsing rewards until the session's own window ended.
	if err := a.sessions.DeleteAllForStudent(ctx, id); err != nil {
		return errs.Internal(err)
	}
	return nil
}

// Reactivate restores a student.
func (a *Admin) Reactivate(ctx context.Context, id uuid.UUID) error {
	if err := a.admin.Reactivate(ctx, a.db.Pool(), id); err != nil {
		if err == store.ErrNoRows {
			return errs.NotFound("student")
		}
		return errs.Internal(err)
	}
	return nil
}

// RewardDraft is a validated catalogue entry.
type RewardDraft struct {
	Name        string
	Description string
	ImageURL    string
	Points      int32
	StartsOn    time.Time
	EndsOn      time.Time
	IsActive    bool
	Ordering    int32
}

// CreateReward writes a catalogue entry.
func (a *Admin) CreateReward(ctx context.Context, d RewardDraft) (int64, error) {
	if err := validateReward(d); err != nil {
		return 0, err
	}
	id, err := a.admin.CreateReward(ctx, a.db.Pool(), store.RewardInput{
		Name:        strings.TrimSpace(d.Name),
		Description: strings.TrimSpace(d.Description),
		ImageURL:    strings.TrimSpace(d.ImageURL),
		Points:      d.Points,
		StartsOn:    d.StartsOn,
		EndsOn:      d.EndsOn,
		IsActive:    d.IsActive,
		Ordering:    d.Ordering,
	})
	if err != nil {
		return 0, errs.Internal(err)
	}
	return id, nil
}

// UpdateReward edits a catalogue entry.
func (a *Admin) UpdateReward(ctx context.Context, id int64, d RewardDraft) error {
	if err := validateReward(d); err != nil {
		return err
	}
	err := a.admin.UpdateReward(ctx, a.db.Pool(), id, store.RewardInput{
		Name:        strings.TrimSpace(d.Name),
		Description: strings.TrimSpace(d.Description),
		ImageURL:    strings.TrimSpace(d.ImageURL),
		Points:      d.Points,
		StartsOn:    d.StartsOn,
		EndsOn:      d.EndsOn,
		IsActive:    d.IsActive,
		Ordering:    d.Ordering,
	})
	if err != nil {
		if err == store.ErrNoRows {
			return errs.NotFound("reward")
		}
		return errs.Internal(err)
	}
	return nil
}

// TeacherOption is one assignable teacher for the course form picker.
type TeacherOption struct {
	ID       uuid.UUID
	FullName string
}

// Teachers lists the active staff accounts a course can name as its
// teacher. Deliberately narrower than Staff: the course form needs ids
// and names only, and it is reachable by roles that may not list accounts.
func (a *Admin) Teachers(ctx context.Context) ([]TeacherOption, error) {
	rows, err := a.admin.Staff(ctx)
	if err != nil {
		return nil, errs.Internal(err)
	}
	out := make([]TeacherOption, 0, len(rows))
	for _, row := range rows {
		if row.IsActive {
			out = append(out, TeacherOption{ID: row.ID, FullName: row.FullName})
		}
	}
	return out, nil
}

// CourseCampaigns returns the campaigns preselected on the edit form.
func (a *Admin) CourseCampaigns(ctx context.Context, courseID int64) (map[string]int64, error) {
	out, err := a.admin.CourseCampaignsForEdit(ctx, courseID)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Validation. Every message names the field and what to do.
// ---------------------------------------------------------------------------

func validateCourse(d CourseDraft) error {
	if len(strings.TrimSpace(d.Name)) < 3 {
		return errs.FieldValidation("name", "Give the course a name.")
	}
	if d.EndsOn.Before(d.StartsOn) {
		return errs.FieldValidation("ends_on", "The end date is before the start date.")
	}
	if d.ClassCount < 0 || d.ClassCount > 100 {
		return errs.FieldValidation("class_count", "Choose between 0 and 100 classes.")
	}
	if d.ClassCount > 0 && d.AttendanceCampaign == nil {
		return errs.FieldValidation("attendance_campaign_id",
			"Choose an attendance campaign before generating classes.")
	}
	if d.LimitPoints != nil && *d.LimitPoints <= 0 {
		return errs.FieldValidation("limit_participation_points", "A limit is a positive number, or blank.")
	}
	return nil
}

func validateCampaign(d *CampaignDraft) error {
	if len(strings.TrimSpace(d.Name)) < 3 {
		return errs.FieldValidation("name", "Give the campaign a name.")
	}
	if !d.Kind.Valid() {
		return errs.FieldValidation("kind", "Choose one of the four campaign kinds.")
	}
	if d.Points <= 0 {
		return errs.FieldValidation("points", "Points are a positive number.")
	}
	if d.Points > domain.MaxAwardPoints {
		return errs.FieldValidation("points", "That is more than one award allows.")
	}
	if d.LimitPerStudent != nil && *d.LimitPerStudent <= 0 {
		return errs.FieldValidation("limit_per_student", "A limit is a positive number, or blank for unlimited.")
	}
	return nil
}

func validateStudent(d *StudentDraft) error {
	d.WCode = strings.ToUpper(strings.TrimSpace(d.WCode))
	if !wcodePattern.MatchString(d.WCode) {
		return errs.FieldValidation("wcode", "A W-code is W and six digits, like W240567.")
	}
	if strings.TrimSpace(d.FirstNameEN) == "" {
		return errs.FieldValidation("first_name_en", "Add the first name.")
	}
	if strings.TrimSpace(d.LastNameEN) == "" {
		return errs.FieldValidation("last_name_en", "Add the last name.")
	}
	for field, phone := range map[string]string{"phone": d.Phone, "parent_phone": d.ParentPhone} {
		digits := onlyDigits(phone)
		if digits != "" && len(digits) != 10 {
			return errs.FieldValidation(field, "A phone number is ten digits.")
		}
	}
	return nil
}

func validateReward(d RewardDraft) error {
	if len(strings.TrimSpace(d.Name)) < 3 {
		return errs.FieldValidation("name", "Give the reward a name.")
	}
	if d.Points <= 0 {
		return errs.FieldValidation("points", "A reward costs a positive number of points.")
	}
	if d.EndsOn.Before(d.StartsOn) {
		return errs.FieldValidation("ends_on", "The end date is before the start date.")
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

// Staff input and output. Passwords are hashed here, never stored or echoed.

// StaffView is a staff row as the admin table shows it.
type StaffView struct {
	ID          uuid.UUID
	Email       string
	FullName    string
	RoleID      int64
	RoleName    string
	Permissions []domain.Permission
	IsActive    bool
	CreatedAt   time.Time
}

// Staff lists accounts.
func (a *Admin) Staff(ctx context.Context) ([]StaffView, error) {
	rows, err := a.admin.Staff(ctx)
	if err != nil {
		return nil, errs.Internal(err)
	}

	out := make([]StaffView, 0, len(rows))
	for _, row := range rows {
		perms := make([]domain.Permission, len(row.Permissions))
		for i, p := range row.Permissions {
			perms[i] = domain.Permission(p)
		}
		out = append(out, StaffView{
			ID:          row.ID,
			Email:       row.Email,
			FullName:    row.FullName,
			RoleID:      row.RoleID,
			RoleName:    row.RoleName,
			Permissions: perms,
			IsActive:    row.IsActive,
			CreatedAt:   row.CreatedAt,
		})
	}
	return out, nil
}

// Roles lists assignable roles.
func (a *Admin) Roles(ctx context.Context) ([]domain.Role, error) {
	roles, err := a.admin.Roles(ctx)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return roles, nil
}

// CreateStaff makes an account. The password is the only secret, and it never
// leaves this call.
func (a *Admin) CreateStaff(ctx context.Context, email, fullName, password string, roleID int64, actor domain.User) (uuid.UUID, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if !strings.Contains(email, "@") || len(email) < 5 {
		return uuid.Nil, errs.FieldValidation("email", "That email address is not valid.")
	}
	if strings.TrimSpace(fullName) == "" {
		return uuid.Nil, errs.FieldValidation("full_name", "Add the person's name.")
	}
	if len(password) < 10 {
		return uuid.Nil, errs.FieldValidation("password", "Use at least 10 characters.")
	}

	hash, err := HashPassword(password)
	if err != nil {
		return uuid.Nil, errs.Internal(err)
	}

	id, err := a.admin.CreateStaff(ctx, a.db.Pool(), email, strings.TrimSpace(fullName), hash, roleID, actor.ID)
	if err != nil {
		if store.IsUniqueViolation(err, "users_email_key") {
			return uuid.Nil, errs.FieldValidation("email", "That email already has an account.")
		}
		if store.IsForeignKeyViolation(err) {
			return uuid.Nil, errs.FieldValidation("role_id", "Choose a role.")
		}
		return uuid.Nil, errs.Internal(err)
	}
	return id, nil
}

// SetStaffActive enables or disables an account. An administrator cannot disable
// their own account, which would lock them out of the screen they are on.
func (a *Admin) SetStaffActive(ctx context.Context, id uuid.UUID, active bool, actor domain.User) error {
	if id == actor.ID && !active {
		return errs.Validation("You cannot deactivate your own account.")
	}
	if err := a.admin.SetStaffActive(ctx, a.db.Pool(), id, active); err != nil {
		if err == store.ErrNoRows {
			return errs.NotFound("account")
		}
		return errs.Internal(err)
	}
	return nil
}

// SetStaffRole changes an account's role.
func (a *Admin) SetStaffRole(ctx context.Context, id uuid.UUID, roleID int64, actor domain.User) error {
	if id == actor.ID {
		return errs.Validation("You cannot change your own role.")
	}
	if err := a.admin.SetStaffRole(ctx, a.db.Pool(), id, roleID); err != nil {
		if err == store.ErrNoRows {
			return errs.NotFound("account")
		}
		if store.IsForeignKeyViolation(err) {
			return errs.FieldValidation("role_id", "That role does not exist.")
		}
		return errs.Internal(err)
	}
	return nil
}

// SetRolePermissions replaces the ten flags of a role. It refuses an unknown flag
// rather than storing it, because a typo would silently grant nothing.
func (a *Admin) SetRolePermissions(ctx context.Context, id int64, permissions []domain.Permission, actor domain.User) (domain.Role, error) {
	known := make(map[domain.Permission]bool, len(domain.AllPermissions))
	for _, p := range domain.AllPermissions {
		known[p] = true
	}

	seen := make(map[domain.Permission]bool, len(permissions))
	flags := make([]string, 0, len(permissions))
	for _, p := range permissions {
		if !known[p] {
			return domain.Role{}, errs.FieldValidation("permissions", "That permission does not exist.")
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		flags = append(flags, string(p))
	}

	before, err := a.admin.RoleByID(ctx, id)
	if err != nil {
		if store.IsNotFound(err) {
			return domain.Role{}, errs.NotFound("role")
		}
		return domain.Role{}, errs.Internal(err)
	}

	// The administrator role keeps its own permission: a role that cannot edit
	// roles locks everyone out of the screen that grants it.
	if before.Name == "Administrator" && !seen[domain.PermRolePermission] {
		return domain.Role{}, errs.FieldValidation("permissions",
			"An administrator keeps the role permission, or nobody can change roles again.")
	}

	if err := a.admin.SetRolePermissions(ctx, a.db.Pool(), id, flags); err != nil {
		if store.IsNotFound(err) {
			return domain.Role{}, errs.NotFound("role")
		}
		return domain.Role{}, errs.Internal(err)
	}

	if err := a.audit.Record(ctx, actor, ActRoleUpdate, "role", strconv.FormatInt(id, 10),
		map[string]any{"permissions": before.Permissions}, map[string]any{"permissions": flags}); err != nil {
		return domain.Role{}, err
	}

	return a.admin.RoleByID(ctx, id)
}

// MySessions lists the signed-in browsers of one account.
func (a *Admin) MySessions(ctx context.Context, userID uuid.UUID) ([]store.SessionRow, error) {
	rows, err := a.admin.StaffSessions(ctx, userID)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return rows, nil
}

// RevokeSession ends one of the caller's own sessions.
func (a *Admin) RevokeSession(ctx context.Context, userID uuid.UUID, sessionID string) (bool, error) {
	ok, err := a.admin.RevokeSession(ctx, a.db.Pool(), userID, sessionID)
	if err != nil {
		return false, errs.Internal(err)
	}
	return ok, nil
}
