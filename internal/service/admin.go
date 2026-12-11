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
	users    *store.Users
	db       *store.Store
	ledger   *Ledger
	now      func() time.Time
}

// NewAdmin wires the admin service. The ledger is how an enrolment pays its
// enrolment campaign (F2): enrolment and the award are one business act,
// split into two transactions so a refused award never un-enrols a student.
func NewAdmin(db *store.Store, ledger *Ledger) *Admin {
	return &Admin{
		admin:    store.NewAdmin(db.Pool()),
		course:   store.NewCourses(db.Pool()),
		sessions: store.NewStudentSessions(db.Pool()),
		users:    store.NewUsers(db.Pool()),
		db:       db,
		ledger:   ledger,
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
	// OtherCampaignIDs are the course form's Other links (also where a
	// specify-course campaign attaches). Nil on update leaves the links
	// alone; a non-nil slice, even empty, replaces them.
	OtherCampaignIDs []int64
	ClassCount       int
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
	for _, otherID := range d.OtherCampaignIDs {
		in.Campaigns = append(in.Campaigns, store.CourseCampaign{CampaignID: otherID, Purpose: "other"})
	}

	id, err := store.InTxValue(ctx, a.db, func(tx pgx.Tx) (int64, error) {
		newID, err := a.admin.CreateCourse(ctx, tx, in)
		if err != nil {
			return 0, err
		}
		if err := note(ctx, tx, &actor.ID, ActCourseCreate, "course", strconv.FormatInt(newID, 10), nil,
			map[string]any{"name": in.Name}); err != nil {
			return 0, err
		}
		return newID, nil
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
		if d.OtherCampaignIDs != nil {
			if _, err := tx.Exec(ctx, `
				delete from course_campaigns where course_id = $1 and purpose = 'other'`,
				id); err != nil {
				return err
			}
			for _, otherID := range d.OtherCampaignIDs {
				if _, err := tx.Exec(ctx, `
					insert into course_campaigns (course_id, campaign_id, purpose)
					values ($1, $2, 'other') on conflict do nothing`,
					id, otherID); err != nil {
					return err
				}
			}
		}
		return note(ctx, tx, &actor.ID, ActCourseUpdate, "course", strconv.FormatInt(id, 10), nil,
			map[string]any{"name": in.Name, "is_active": in.IsActive})
	})
	if err != nil {
		return errs.As(err)
	}
	return nil
}

// SetCourseActive is the list's inline toggle.
func (a *Admin) SetCourseActive(ctx context.Context, id int64, active bool, actor domain.User) error {
	action := ActCourseArchive
	if active {
		action = ActCourseUpdate
	}
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.SetCourseActive(ctx, tx, id, active, actor.ID); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, action, "course", strconv.FormatInt(id, 10), nil,
			map[string]any{"is_active": active})
	})
	if err != nil {
		if err == store.ErrNoRows {
			return errs.NotFound("course")
		}
		return errs.Internal(err)
	}
	return nil
}

// EnrollResult is what an enrolment did: the rows added, the enrolment
// campaign awards paid, and the students the award refused (the enrolment
// itself stands either way, exactly like a scan refusal).
type EnrollResult struct {
	Added         int
	Awarded       int
	AwardFailures []BulkFailure
}

// Enroll adds students and then pays the course's enrolment campaign to each
// student who actually joined. The award runs through the ledger after the
// enrolment transaction commits: a refused award (already at the campaign
// limit, campaign inactive) is reported per student, never un-enrols anyone.
func (a *Admin) Enroll(ctx context.Context, courseID int64, studentIDs []uuid.UUID, actor domain.User) (EnrollResult, error) {
	if len(studentIDs) == 0 {
		return EnrollResult{}, errs.Validation("Choose at least one student.")
	}
	if len(studentIDs) > 500 {
		return EnrollResult{}, errs.Validation("Enrol at most 500 students at a time.")
	}

	var addedIDs []uuid.UUID
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		addedIDs, err = a.admin.Enroll(ctx, tx, courseID, studentIDs, actor.ID)
		return err
	})
	if err != nil {
		if store.IsForeignKeyViolation(err) {
			return EnrollResult{}, errs.Validation("One of those students no longer exists.")
		}
		return EnrollResult{}, errs.Internal(err)
	}

	out := EnrollResult{Added: len(addedIDs)}
	if a.ledger == nil {
		return out, nil
	}
	links, err := a.admin.CourseCampaignLinksFor(ctx, courseID)
	if err != nil {
		return EnrollResult{}, errs.Internal(err)
	}
	if links.EnrollmentID == nil {
		return out, nil
	}
	// Award every requested student, not only the newly added: the enrolment
	// rows commit above and the awards follow in their own transactions, so
	// a crash in between leaves students enrolled but unpaid. Re-running
	// enrol completes the missing awards, and the ledger's episode probe
	// (alreadyPaid) keeps students who were paid exactly-once -- including
	// under unlimited campaigns. Real refusals (limit already reached by a
	// manual award) still surface per student.
	for _, studentID := range studentIDs {
		_, alreadyPaid, err := a.ledger.AwardEnrollment(ctx, *links.EnrollmentID, studentID, actor, courseID)
		if err != nil {
			out.AwardFailures = append(out.AwardFailures, BulkFailure{
				ID:     studentID.String(),
				Code:   string(errs.As(err).Code),
				Detail: errs.As(err).Detail,
			})
			continue
		}
		if !alreadyPaid {
			out.Awarded++
		}
	}
	if out.AwardFailures == nil {
		out.AwardFailures = []BulkFailure{}
	}
	return out, nil
}

// Unenroll removes one student.
func (a *Admin) Unenroll(ctx context.Context, courseID int64, studentID uuid.UUID, actor domain.User) error {
	ok, err := a.admin.Unenroll(ctx, courseID, studentID)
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

// CampaignDraft is a validated point rule. It is the store's CampaignInput
// under the service's name: one shape, not two copies to keep in step.
type CampaignDraft = store.CampaignInput

// CreateCampaign writes a point rule and its audit row in one transaction.
func (a *Admin) CreateCampaign(ctx context.Context, d CampaignDraft, actor domain.User) (int64, error) {
	if err := validateCampaign(&d); err != nil {
		return 0, err
	}
	d.Code = strings.TrimSpace(d.Code)
	d.Name = strings.TrimSpace(d.Name)
	var id int64
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = a.admin.CreateCampaign(ctx, tx, d)
		if err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActCampaignCreate, "campaign", strconv.FormatInt(id, 10), nil,
			map[string]any{"name": d.Name, "kind": string(d.Kind), "points": d.Points})
	})
	if err != nil {
		if store.IsUniqueViolation(err, "campaigns_code_key") {
			return 0, errs.FieldValidation("code", "That campaign code is already used.")
		}
		return 0, errs.Internal(err)
	}
	return id, nil
}

// UpdateCampaign edits a rule and its audit row in one transaction.
func (a *Admin) UpdateCampaign(ctx context.Context, id int64, d CampaignDraft, actor domain.User) error {
	if err := validateCampaign(&d); err != nil {
		return err
	}
	d.Code = strings.TrimSpace(d.Code)
	d.Name = strings.TrimSpace(d.Name)
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.UpdateCampaign(ctx, tx, id, d); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActCampaignUpdate, "campaign", strconv.FormatInt(id, 10), nil,
			map[string]any{"name": d.Name, "kind": string(d.Kind), "points": d.Points})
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

// StudentDraft is a validated student record. It is the store's
// StudentInput under the service's name: one shape, not two copies.
type StudentDraft = store.StudentInput

// CreateStudent writes a student and its audit row in one transaction.
func (a *Admin) CreateStudent(ctx context.Context, d StudentDraft, actor domain.User) (uuid.UUID, error) {
	if err := validateStudent(&d); err != nil {
		return uuid.Nil, err
	}
	d.WCode = strings.ToUpper(strings.TrimSpace(d.WCode))
	d.FirstNameEN = strings.TrimSpace(d.FirstNameEN)
	d.LastNameEN = strings.TrimSpace(d.LastNameEN)
	d.Nickname = strings.TrimSpace(d.Nickname)
	d.School = strings.TrimSpace(d.School)
	d.Phone = onlyDigits(d.Phone)
	d.ParentPhone = onlyDigits(d.ParentPhone)
	d.AvatarURL = strings.TrimSpace(d.AvatarURL)
	var id uuid.UUID
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = a.admin.CreateStudent(ctx, tx, d)
		if err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActStudentCreate, "student", id.String(), nil,
			map[string]any{"wcode": d.WCode})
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

// UpdateStudent edits a record and its audit row in one transaction.
func (a *Admin) UpdateStudent(ctx context.Context, id uuid.UUID, d StudentDraft, actor domain.User) error {
	if err := validateStudent(&d); err != nil {
		return err
	}
	d.WCode = strings.ToUpper(strings.TrimSpace(d.WCode))
	d.FirstNameEN = strings.TrimSpace(d.FirstNameEN)
	d.LastNameEN = strings.TrimSpace(d.LastNameEN)
	d.Nickname = strings.TrimSpace(d.Nickname)
	d.School = strings.TrimSpace(d.School)
	d.Phone = onlyDigits(d.Phone)
	d.ParentPhone = onlyDigits(d.ParentPhone)
	d.AvatarURL = strings.TrimSpace(d.AvatarURL)
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.UpdateStudent(ctx, tx, id, d); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActStudentUpdate, "student", id.String(), nil,
			map[string]any{"wcode": d.WCode})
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

// Terminate deactivates a student, ends every session they hold, and writes
// the audit row in one transaction. A closed account keeps no live device:
// without the session wipe in the same commit, a terminated student would
// keep browsing rewards until the session's own window ended.
func (a *Admin) Terminate(ctx context.Context, id uuid.UUID, actor domain.User) error {
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.Terminate(ctx, tx, id); err != nil {
			return err
		}
		if err := a.sessions.DeleteAllForStudent(ctx, tx, id); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActStudentTerminate, "student", id.String(),
			map[string]any{"is_active": true}, map[string]any{"is_active": false})
	})
	if err != nil {
		if err == store.ErrNoRows {
			return errs.Conflict("That student is already terminated.")
		}
		return errs.Internal(err)
	}
	return nil
}

// Reactivate restores a student and its audit row in one transaction.
func (a *Admin) Reactivate(ctx context.Context, id uuid.UUID, actor domain.User) error {
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.Reactivate(ctx, tx, id); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActStudentReactivate, "student", id.String(),
			map[string]any{"is_active": false}, map[string]any{"is_active": true})
	})
	if err != nil {
		if err == store.ErrNoRows {
			return errs.NotFound("student")
		}
		return errs.Internal(err)
	}
	return nil
}

// RewardDraft is a validated catalogue entry. It is the store's
// RewardInput under the service's name: one shape, not two copies.
type RewardDraft = store.RewardInput

// CreateReward writes a catalogue entry and its audit row in one transaction.
func (a *Admin) CreateReward(ctx context.Context, d RewardDraft, actor domain.User) (int64, error) {
	if err := validateReward(d); err != nil {
		return 0, err
	}
	d.Name = strings.TrimSpace(d.Name)
	d.Description = strings.TrimSpace(d.Description)
	d.ImageURL = strings.TrimSpace(d.ImageURL)
	var id int64
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = a.admin.CreateReward(ctx, tx, d)
		if err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActRewardCreate, "reward", strconv.FormatInt(id, 10), nil,
			map[string]any{"name": d.Name, "points": d.Points})
	})
	if err != nil {
		return 0, errs.Internal(err)
	}
	return id, nil
}

// UpdateReward edits a catalogue entry and its audit row in one transaction.
func (a *Admin) UpdateReward(ctx context.Context, id int64, d RewardDraft, actor domain.User) error {
	if err := validateReward(d); err != nil {
		return err
	}
	d.Name = strings.TrimSpace(d.Name)
	d.Description = strings.TrimSpace(d.Description)
	d.ImageURL = strings.TrimSpace(d.ImageURL)
	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		if err := a.admin.UpdateReward(ctx, tx, id, d); err != nil {
			return err
		}
		return note(ctx, tx, &actor.ID, ActRewardUpdate, "reward", strconv.FormatInt(id, 10), nil,
			map[string]any{"name": d.Name, "points": d.Points})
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
// CourseCampaignLinks is a course's campaign links as the edit form needs
// them: the enrolment, attendance and other campaigns already attached.
type CourseCampaignLinks struct {
	EnrollmentID *int64
	AttendanceID *int64
	OtherIDs     []int64
}

func (a *Admin) CourseCampaigns(ctx context.Context, courseID int64) (CourseCampaignLinks, error) {
	out, err := a.admin.CourseCampaignLinksFor(ctx, courseID)
	if err != nil {
		return CourseCampaignLinks{}, errs.Internal(err)
	}
	return CourseCampaignLinks{
		EnrollmentID: out.EnrollmentID,
		AttendanceID: out.AttendanceID,
		OtherIDs:     out.OtherIDs,
	}, nil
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
