package service

import (
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// AdminCourses is the course aggregate of Admin: courses, the campaigns
// they link to, and enrolments (a course's roster, paid through the ledger
// by the course's enrolment campaign). The Admin facade delegates here.

// adminCoursesRepo is exactly the store.Admin methods this aggregate calls.
type adminCoursesRepo interface {
	CreateCourse(ctx context.Context, q store.Querier, in store.CourseInput) (int64, error)
	UpdateCourse(ctx context.Context, q store.Querier, id int64, in store.CourseInput) error
	SetCourseActive(ctx context.Context, q store.Querier, id int64, active bool, actorID uuid.UUID) error
	Enroll(ctx context.Context, q store.Querier, courseID int64, studentIDs []uuid.UUID, actorID uuid.UUID) ([]uuid.UUID, error)
	Unenroll(ctx context.Context, q store.Querier, courseID int64, studentID uuid.UUID) (bool, error)
	EnrollmentEpisode(ctx context.Context, q store.Querier, courseID int64, studentID uuid.UUID) (time.Time, *uuid.UUID, bool, error)
	EnrollmentEpisodeForUpdate(ctx context.Context, q store.Querier, courseID int64, studentID uuid.UUID) (time.Time, *uuid.UUID, bool, error)
	LockCourseRow(ctx context.Context, q store.Querier, id int64) error
	EnrolledStudents(ctx context.Context, courseID int64) ([]domain.Student, error)
	CourseCampaignLinksFor(ctx context.Context, courseID int64) (store.CourseCampaignLinks, error)
	CourseCampaignLinksForQ(ctx context.Context, q store.Querier, courseID int64) (store.CourseCampaignLinks, error)
	CreateCampaign(ctx context.Context, q store.Querier, in store.CampaignInput) (int64, error)
	UpdateCampaign(ctx context.Context, q store.Querier, id int64, in store.CampaignInput) error
	Campaigns(ctx context.Context, kind string) ([]domain.Campaign, error)
	Staff(ctx context.Context) ([]store.StaffRow, error)
}

type AdminCourses struct {
	tx     adminAuditer
	repo   adminCoursesRepo
	ledger *Ledger
}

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
	// ExpectedLinkRevision (update only, S03): the link revision the form
	// loaded. When set, the update refuses to overwrite links that changed
	// underneath it. Empty means the caller predates the check.
	ExpectedLinkRevision string
}

// CreateCourse writes the course, its campaign links and its classes.
func (a *AdminCourses) CreateCourse(ctx context.Context, d CourseDraft, actor domain.User) (int64, error) {
	if verr := domain.ValidateCourse(d.Name, d.StartsOn, d.EndsOn, d.ClassCount, d.AttendanceCampaign, d.LimitPoints); verr != nil {
		return 0, errs.FieldValidation(verr.Field, verr.Message)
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

	var id int64
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		var err error
		id, err = a.repo.CreateCourse(ctx, tx, in)
		if err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActCourseCreate, Entity: "course", EntityID: strconv.FormatInt(id, 10), Before: nil, After: map[string]any{"name": in.Name}}, nil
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
func (a *AdminCourses) UpdateCourse(ctx context.Context, id int64, d CourseDraft, actor domain.User) error {
	if verr := domain.ValidateCourse(d.Name, d.StartsOn, d.EndsOn, d.ClassCount, d.AttendanceCampaign, d.LimitPoints); verr != nil {
		return errs.FieldValidation(verr.Field, verr.Message)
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

	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		// S03: lock the course row first, so the revision compare below
		// and the link rewrite are one serialized unit against a
		// concurrent save. A missing course is NotFound before any read.
		if err := a.repo.LockCourseRow(ctx, tx, id); err != nil {
			if store.IsNotFound(err) {
				return nil, errs.NotFound("course")
			}
			return nil, err
		}
		// A stale form must not silently restore old links over a newer
		// save. Compare inside the transaction, before any write.
		if d.ExpectedLinkRevision != "" {
			current, err := a.repo.CourseCampaignLinksForQ(ctx, tx, id)
			if err != nil {
				return nil, err
			}
			if linkRevision(current.AttendanceID, current.EnrollmentID, current.OtherIDs) != d.ExpectedLinkRevision {
				return nil, errs.Conflict("These campaign links changed since you opened the form. Reload and try again.")
			}
		}
		if err := a.repo.UpdateCourse(ctx, tx, id, in); err != nil {
			if store.IsNotFound(err) {
				return nil, errs.NotFound("course")
			}
			return nil, err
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
				return nil, err
			}
			if campaignID != nil {
				if _, err := tx.Exec(ctx, `
					insert into course_campaigns (course_id, campaign_id, purpose)
					values ($1, $2, $3) on conflict do nothing`,
					id, *campaignID, purpose); err != nil {
					return nil, err
				}
			}
		}
		if d.OtherCampaignIDs != nil {
			if _, err := tx.Exec(ctx, `
				delete from course_campaigns where course_id = $1 and purpose = 'other'`,
				id); err != nil {
				return nil, err
			}
			for _, otherID := range d.OtherCampaignIDs {
				if _, err := tx.Exec(ctx, `
					insert into course_campaigns (course_id, campaign_id, purpose)
					values ($1, $2, 'other') on conflict do nothing`,
					id, otherID); err != nil {
					return nil, err
				}
			}
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActCourseUpdate, Entity: "course", EntityID: strconv.FormatInt(id, 10), Before: nil, After: map[string]any{"name": in.Name, "is_active": in.IsActive}}, nil
	})
	if err != nil {
		return errs.As(err)
	}
	return nil
}

// SetCourseActive is the list's inline toggle.
func (a *AdminCourses) SetCourseActive(ctx context.Context, id int64, active bool, actor domain.User) error {
	action := ActCourseArchive
	if active {
		action = ActCourseUpdate
	}
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := a.repo.SetCourseActive(ctx, tx, id, active, actor.ID); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: action, Entity: "course", EntityID: strconv.FormatInt(id, 10), Before: nil, After: map[string]any{"is_active": active}}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("course")
		}
		return errs.Internal(err)
	}
	return nil
}

// Enroll adds students and then pays the course's enrolment campaign to each
// student who actually joined. The award runs through the ledger after the
// enrolment transaction commits: a refused award (already at the campaign
// limit, campaign inactive) is reported per student, never un-enrols anyone.
func (a *AdminCourses) Enroll(ctx context.Context, courseID int64, studentIDs []uuid.UUID, actor domain.User) (EnrollResult, error) {
	if len(studentIDs) == 0 {
		return EnrollResult{}, errs.Validation("Choose at least one student.")
	}
	if len(studentIDs) > 500 {
		return EnrollResult{}, errs.Validation("Enrol at most 500 students at a time.")
	}

	var addedIDs []uuid.UUID
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		var err error
		addedIDs, err = a.repo.Enroll(ctx, tx, courseID, studentIDs, actor.ID)
		if err != nil {
			return nil, err
		}
		// S15: one audit row per student who actually joined, committed
		// with the enrolment itself. A replay adds nobody and audits nobody.
		for _, sid := range addedIDs {
			if err := store.WriteAudit(ctx, tx, store.AuditSpec{Actor: &actor.ID, Action: ActEnrollAdd, Entity: "enrollment", EntityID: sid.String(), After: map[string]any{"course_id": courseID, "student_id": sid.String(), "change": "added"}}); err != nil {
				return nil, err
			}
		}
		return nil, nil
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
	links, err := a.repo.CourseCampaignLinksFor(ctx, courseID)
	if err != nil {
		return EnrollResult{}, errs.Internal(err)
	}
	if links.EnrollmentID == nil {
		// S05: say so explicitly — enrolled, but no enrolment campaign
		// exists to pay. Callers (the importer) report this apart from
		// a refused award so "no campaign" is never counted as one.
		out.NoCampaign = true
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
		if alreadyPaid {
			// S05: paid in an earlier episode/attempt exactly-once;
			// counted apart from this call's fresh awards.
			out.AlreadyPaid++
		} else {
			out.Awarded++
		}
	}
	if out.AwardFailures == nil {
		out.AwardFailures = []BulkFailure{}
	}
	return out, nil
}

// Unenroll removes one student and audits the removal in the same
// transaction (S15): the actor, the previous enrolment episode and the
// change commit together, and a no-op removal writes no history.
func (a *AdminCourses) Unenroll(ctx context.Context, courseID int64, studentID uuid.UUID, actor domain.User) error {
	removed := false
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		enrolledAt, enrolledBy, found, err := a.repo.EnrollmentEpisodeForUpdate(ctx, tx, courseID, studentID)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, nil
		}
		ok, err := a.repo.Unenroll(ctx, tx, courseID, studentID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil
		}
		removed = true
		after := map[string]any{"course_id": courseID, "student_id": studentID.String(), "change": "removed", "enrolled_at": enrolledAt.Format(time.RFC3339)}
		if enrolledBy != nil {
			after["enrolled_by"] = enrolledBy.String()
		}
		if err := store.WriteAudit(ctx, tx, store.AuditSpec{Actor: &actor.ID, Action: ActEnrollRemove, Entity: "enrollment", EntityID: studentID.String(), After: after}); err != nil {
			return nil, err
		}
		return nil, nil
	})
	if err != nil {
		return errs.Internal(err)
	}
	if !removed {
		return errs.NotFound("enrolment")
	}
	return nil
}

// EnrolledStudents is the roster the enrolment screen renders.
func (a *AdminCourses) EnrolledStudents(ctx context.Context, courseID int64) ([]domain.Student, error) {
	rows, err := a.repo.EnrolledStudents(ctx, courseID)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return rows, nil
}

// CreateCampaign writes a point rule and its audit row in one transaction.
func (a *AdminCourses) CreateCampaign(ctx context.Context, d CampaignDraft, actor domain.User) (int64, error) {
	if verr := domain.ValidateCampaign(d.Name, d.Kind, d.Points, d.LimitPerStudent); verr != nil {
		return 0, errs.FieldValidation(verr.Field, verr.Message)
	}
	d.Code = strings.TrimSpace(d.Code)
	d.Name = strings.TrimSpace(d.Name)
	var id int64
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		var err error
		id, err = a.repo.CreateCampaign(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActCampaignCreate, Entity: "campaign", EntityID: strconv.FormatInt(id, 10), Before: nil, After: map[string]any{"name": d.Name, "kind": string(d.Kind), "points": d.Points}}, nil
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
func (a *AdminCourses) UpdateCampaign(ctx context.Context, id int64, d CampaignDraft, actor domain.User) error {
	if verr := domain.ValidateCampaign(d.Name, d.Kind, d.Points, d.LimitPerStudent); verr != nil {
		return errs.FieldValidation(verr.Field, verr.Message)
	}
	d.Code = strings.TrimSpace(d.Code)
	d.Name = strings.TrimSpace(d.Name)
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := a.repo.UpdateCampaign(ctx, tx, id, d); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActCampaignUpdate, Entity: "campaign", EntityID: strconv.FormatInt(id, 10), Before: nil, After: map[string]any{"name": d.Name, "kind": string(d.Kind), "points": d.Points}}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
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
func (a *AdminCourses) Campaigns(ctx context.Context, kind string) ([]domain.Campaign, error) {
	if kind != "" && !domain.CampaignKind(kind).Valid() {
		return nil, errs.FieldValidation("kind", "That campaign kind is not valid.")
	}
	rows, err := a.repo.Campaigns(ctx, kind)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return rows, nil
}

// Teachers lists the active staff accounts a course can name as its
// teacher. Deliberately narrower than Staff: the course form needs ids
// and names only, and it is reachable by roles that may not list accounts.
func (a *AdminCourses) Teachers(ctx context.Context) ([]TeacherOption, error) {
	rows, err := a.repo.Staff(ctx)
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
func (a *AdminCourses) CourseCampaigns(ctx context.Context, courseID int64) (CourseCampaignLinks, error) {
	out, err := a.repo.CourseCampaignLinksFor(ctx, courseID)
	if err != nil {
		return CourseCampaignLinks{}, errs.Internal(err)
	}
	other := out.OtherIDs
	if other == nil {
		other = []int64{}
	}
	return CourseCampaignLinks{
		AttendanceID: out.AttendanceID,
		EnrollmentID: out.EnrollmentID,
		OtherIDs:     other,
		LinkRevision: linkRevision(out.AttendanceID, out.EnrollmentID, other),
	}, nil
}

// linkRevision is the stable identity of a course's whole link set (S03):
// "-" for an absent single link, sorted comma-joined "other" ids. The
// course form echoes the loaded revision on save and the update refuses a
// stale one; the form computes the same string for its post-save cache.
func linkRevision(attendance, enrollment *int64, other []int64) string {
	id := func(p *int64) string {
		if p == nil {
			return "-"
		}
		return strconv.FormatInt(*p, 10)
	}
	sorted := append([]int64{}, other...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	parts := make([]string, len(sorted))
	for i, v := range sorted {
		parts[i] = strconv.FormatInt(v, 10)
	}
	return "a:" + id(attendance) + "|e:" + id(enrollment) + "|o:" + strings.Join(parts, ",")
}

// CampaignDraft is a validated point rule. It is the store's CampaignInput
// under the service's name: one shape, not two copies to keep in step.
type CampaignDraft = store.CampaignInput

// EnrollResult is what an enrolment did: the rows added, the enrolment
// campaign awards paid, and the students the award refused (the enrolment
// itself stands either way, exactly like a scan refusal).
type EnrollResult struct {
	Added         int
	Awarded       int
	AwardFailures []BulkFailure
	// AlreadyPaid counts requested students whose enrolment award had
	// already been paid before this call (S05): they stay enrolled and
	// are not paid again, and are not failures either.
	AlreadyPaid int
	// NoCampaign is true when the course has no enrolment campaign
	// linked (EnrollmentID == nil), so nobody could be awarded (S05).
	NoCampaign bool
}

// TeacherOption is one assignable teacher for the course form picker.
type TeacherOption struct {
	ID       uuid.UUID `json:"user_id"`
	FullName string    `json:"full_name"`
}

// CourseCampaigns returns the campaigns preselected on the edit form.
// CourseCampaignLinks is a course's campaign links as the edit form needs
// them: the enrolment, attendance and other campaigns already attached.
type CourseCampaignLinks struct {
	AttendanceID *int64  `json:"attendance_campaign_id,omitempty"`
	EnrollmentID *int64  `json:"enrollment_campaign_id,omitempty"`
	OtherIDs     []int64 `json:"other_campaign_ids"`
	LinkRevision string  `json:"link_revision"`
}
