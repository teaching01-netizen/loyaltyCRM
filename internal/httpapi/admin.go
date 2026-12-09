package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

// Admin handlers. They decode, hand the draft to the service and encode the
// result. Validation lives in the service so the API and any future import path
// refuse the same records.

type courseDraftRequest struct {
	Name               string  `json:"name"`
	Detail             string  `json:"detail"`
	ImageURL           string  `json:"image_url"`
	TeacherID          *string `json:"teacher_id"`
	CycleStart         string  `json:"cycle_start"`
	CycleEnd           string  `json:"cycle_end"`
	IsActive           *bool   `json:"is_active"`
	LimitPoints        *int32  `json:"limit_participation_points"`
	EnrollmentCampaign *int64  `json:"enrollment_campaign_id"`
	AttendanceCampaign *int64  `json:"attendance_campaign_id"`
	// Clear* ask an update to remove the link. Sent only by the edit form
	// when the picker is set to None; absent or false keeps the link.
	ClearEnrollmentCampaign bool `json:"clear_enrollment_campaign"`
	ClearAttendanceCampaign bool `json:"clear_attendance_campaign"`
	ClassCount              int  `json:"class_count"`
}

func (in courseDraftRequest) draft() (service.CourseDraft, error) {
	start, err := parseDate(in.CycleStart)
	if err != nil {
		return service.CourseDraft{}, errs.FieldValidation("cycle_start", "Choose a start date.")
	}
	end, err := parseDate(in.CycleEnd)
	if err != nil {
		return service.CourseDraft{}, errs.FieldValidation("cycle_end", "Choose an end date.")
	}

	d := service.CourseDraft{
		Name:                    in.Name,
		Detail:                  in.Detail,
		ImageURL:                in.ImageURL,
		StartsOn:                start,
		EndsOn:                  end,
		IsActive:                in.IsActive == nil || *in.IsActive,
		LimitPoints:             in.LimitPoints,
		EnrollmentCampaign:      in.EnrollmentCampaign,
		AttendanceCampaign:      in.AttendanceCampaign,
		ClearEnrollmentCampaign: in.ClearEnrollmentCampaign,
		ClearAttendanceCampaign: in.ClearAttendanceCampaign,
		ClassCount:              in.ClassCount,
	}
	if in.TeacherID != nil && *in.TeacherID != "" {
		id, err := uuid.Parse(*in.TeacherID)
		if err != nil {
			return service.CourseDraft{}, errs.FieldValidation("teacher_id", "That teacher is not valid.")
		}
		d.TeacherID = &id
	}
	return d, nil
}

func (s *Server) handleCreateCourse(w http.ResponseWriter, r *http.Request) {
	var in courseDraftRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	d, err := in.draft()
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	id, err := s.admin.CreateCourse(r.Context(), d, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, createdCourse{CourseID: id})
}

func (s *Server) handleUpdateCourse(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "courseID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in courseDraftRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	d, err := in.draft()
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.admin.UpdateCourse(r.Context(), id, d, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type toggleRequest struct {
	IsActive *bool `json:"is_active"`
}

// handleCourseCampaigns is the preselection pair for the course edit form:
// which campaigns this course already links to, by purpose.
func (s *Server) handleCourseCampaigns(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "courseID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	links, err := s.admin.CourseCampaigns(r.Context(), id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	resp := courseCampaignsResponse{}
	if v, ok := links["attendance"]; ok {
		attendanceID := v
		resp.AttendanceCampaignID = &attendanceID
	}
	if v, ok := links["enrollment"]; ok {
		enrollmentID := v
		resp.EnrollmentCampaignID = &enrollmentID
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleTeachers lists assignable teachers for the course form picker.
func (s *Server) handleTeachers(w http.ResponseWriter, r *http.Request) {
	teachers, err := s.admin.Teachers(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	out := make([]teacherRow, 0, len(teachers))
	for _, t := range teachers {
		out = append(out, toTeacherRow(t))
	}
	writeJSON(w, http.StatusOK, teacherListResponse{Teachers: out})
}

func (s *Server) handleToggleCourse(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "courseID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in toggleRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	if in.IsActive == nil {
		writeProblem(w, r, errs.FieldValidation("is_active", "Say whether the course is active."))
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.admin.SetCourseActive(r.Context(), id, *in.IsActive, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleEnrollments(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "courseID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	students, err := s.admin.EnrolledStudents(r.Context(), id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	out := make([]studentResponse, 0, len(students))
	for _, st := range students {
		out = append(out, toStudent(st))
	}
	writeJSON(w, http.StatusOK, studentListResponse{Students: out})
}

type enrollRequest struct {
	StudentIDs []string `json:"student_ids"`
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	courseID, err := pathInt(r, "courseID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in enrollRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	ids := make([]uuid.UUID, 0, len(in.StudentIDs))
	for _, raw := range in.StudentIDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			writeProblem(w, r, errs.FieldValidation("student_ids", "One of those students is not valid."))
			return
		}
		ids = append(ids, id)
	}

	user, _ := UserFrom(r.Context())
	added, err := s.admin.Enroll(r.Context(), courseID, ids, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, enrolledResponse{Added: added})
}

func (s *Server) handleUnenroll(w http.ResponseWriter, r *http.Request) {
	courseID, err := pathInt(r, "courseID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	studentID, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.admin.Unenroll(r.Context(), courseID, studentID, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type campaignDraftRequest struct {
	Code            string `json:"code"`
	Name            string `json:"name"`
	Kind            string `json:"kind"`
	Points          int32  `json:"points"`
	LimitPerStudent *int32 `json:"limit_per_student"`
	IsActive        *bool  `json:"is_active"`
}

func (in campaignDraftRequest) draft() service.CampaignDraft {
	return service.CampaignDraft{
		Code:            in.Code,
		Name:            in.Name,
		Kind:            domain.CampaignKind(in.Kind),
		Points:          in.Points,
		LimitPerStudent: in.LimitPerStudent,
		IsActive:        in.IsActive == nil || *in.IsActive,
	}
}

func (s *Server) handleCampaigns(w http.ResponseWriter, r *http.Request) {
	campaigns, err := s.admin.Campaigns(r.Context(), r.URL.Query().Get("kind"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	out := make([]campaignResponse, 0, len(campaigns))
	for _, c := range campaigns {
		out = append(out, campaignResponse{
			CampaignID:      c.ID,
			Code:            c.Code,
			Name:            c.Name,
			Kind:            c.Kind,
			Points:          c.Points,
			LimitPerStudent: c.LimitPerStudent,
			IsActive:        c.IsActive,
		})
	}
	writeJSON(w, http.StatusOK, campaignListResponse{Campaigns: out})
}

func (s *Server) handleCreateCampaign(w http.ResponseWriter, r *http.Request) {
	var in campaignDraftRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	id, err := s.admin.CreateCampaign(r.Context(), in.draft())
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, createdCampaign{CampaignID: id})
}

func (s *Server) handleUpdateCampaign(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "campaignID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in campaignDraftRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	if err := s.admin.UpdateCampaign(r.Context(), id, in.draft()); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type studentDraftRequest struct {
	WCode       string `json:"wcode"`
	FirstNameEN string `json:"first_name_en"`
	LastNameEN  string `json:"last_name_en"`
	Nickname    string `json:"nickname"`
	School      string `json:"school"`
	Phone       string `json:"phone"`
	ParentPhone string `json:"parent_phone"`
	AvatarURL   string `json:"avatar_url"`
}

func (in studentDraftRequest) draft() service.StudentDraft {
	return service.StudentDraft{
		WCode:       in.WCode,
		FirstNameEN: in.FirstNameEN,
		LastNameEN:  in.LastNameEN,
		Nickname:    in.Nickname,
		School:      in.School,
		Phone:       in.Phone,
		ParentPhone: in.ParentPhone,
		AvatarURL:   in.AvatarURL,
	}
}

func (s *Server) handleCreateStudent(w http.ResponseWriter, r *http.Request) {
	var in studentDraftRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	id, err := s.admin.CreateStudent(r.Context(), in.draft())
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, createdStudent{StudentID: id})
}

func (s *Server) handleUpdateStudent(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	var in studentDraftRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	if err := s.admin.UpdateStudent(r.Context(), id, in.draft()); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleTerminateStudent(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	if err := s.admin.Terminate(r.Context(), id); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReactivateStudent(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	if err := s.admin.Reactivate(r.Context(), id); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type rewardDraftRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	ImageURL    string `json:"image_url"`
	Points      int32  `json:"points"`
	StartsOn    string `json:"starts_on"`
	EndsOn      string `json:"ends_on"`
	IsActive    *bool  `json:"is_active"`
	Ordering    int32  `json:"ordering"`
}

func (in rewardDraftRequest) draft() (service.RewardDraft, error) {
	start, err := parseDate(in.StartsOn)
	if err != nil {
		return service.RewardDraft{}, errs.FieldValidation("starts_on", "Choose a start date.")
	}
	end, err := parseDate(in.EndsOn)
	if err != nil {
		return service.RewardDraft{}, errs.FieldValidation("ends_on", "Choose an end date.")
	}
	return service.RewardDraft{
		Name:        in.Name,
		Description: in.Description,
		ImageURL:    in.ImageURL,
		Points:      in.Points,
		StartsOn:    start,
		EndsOn:      end,
		IsActive:    in.IsActive == nil || *in.IsActive,
		Ordering:    in.Ordering,
	}, nil
}

func (s *Server) handleCreateReward(w http.ResponseWriter, r *http.Request) {
	var in rewardDraftRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	d, err := in.draft()
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	id, err := s.admin.CreateReward(r.Context(), d)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, createdReward{RewardID: id})
}

func (s *Server) handleUpdateReward(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "rewardID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in rewardDraftRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	d, err := in.draft()
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	if err := s.admin.UpdateReward(r.Context(), id, d); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// parseDate accepts the date a browser sends from an input[type=date].
func parseDate(raw string) (time.Time, error) {
	return time.Parse("2006-01-02", raw)
}

// --- Staff ----------------------------------------------------------------

func (s *Server) handleStaff(w http.ResponseWriter, r *http.Request) {
	staff, err := s.admin.Staff(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	roles, err := s.admin.Roles(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, staffListResponse{Staff: toStaffRows(staff), Roles: toRoles(roles)})
}

type createStaffRequest struct {
	Email    string `json:"email"`
	FullName string `json:"full_name"`
	Password string `json:"password"`
	RoleID   int64  `json:"role_id"`
}

func (s *Server) handleCreateStaff(w http.ResponseWriter, r *http.Request) {
	var in createStaffRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	id, err := s.admin.CreateStaff(r.Context(), in.Email, in.FullName, in.Password, in.RoleID, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, createdStaff{UserID: id})
}

type staffPatchRequest struct {
	IsActive *bool  `json:"is_active"`
	RoleID   *int64 `json:"role_id"`
}

func (s *Server) handlePatchStaff(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(paramOrNotFound(r, "userID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("userID", "That account id is not valid."))
		return
	}

	var in staffPatchRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	if in.IsActive == nil && in.RoleID == nil {
		writeProblem(w, r, errs.Validation("Nothing to change."))
		return
	}

	user, _ := UserFrom(r.Context())
	if in.IsActive != nil {
		if err := s.admin.SetStaffActive(r.Context(), id, *in.IsActive, user); err != nil {
			writeProblem(w, r, err)
			return
		}
	}
	if in.RoleID != nil {
		if err := s.admin.SetStaffRole(r.Context(), id, *in.RoleID, user); err != nil {
			writeProblem(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Audit log
// ---------------------------------------------------------------------------

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	actorID, err := queryUUID(r, "actor_id")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	afterID, err := queryInt(r, "after")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, convErr := strconv.Atoi(raw)
		if convErr != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = parsed
	}

	entries, err := s.audit.List(r.Context(), service.ListFilter{
		Entity:   r.URL.Query().Get("entity"),
		EntityID: r.URL.Query().Get("entity_id"),
		ActorID:  actorID,
		Action:   r.URL.Query().Get("action"),
		AfterID:  afterID,
		Limit:    limit,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toAudit(entries))
}

func (s *Server) handleAuditActions(w http.ResponseWriter, r *http.Request) {
	actions, err := s.audit.Actions(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, auditActionsResponse{Actions: actions})
}

// ---------------------------------------------------------------------------
// Campaign awards (Give Points)
// ---------------------------------------------------------------------------

type campaignAwardRequest struct {
	StudentIDs []string `json:"student_ids"`
}

// handleCampaignAwards gives one campaign's points to a list of students. Each
// student is one row in the ledger, checked and locked on its own, so a partial
// failure is reported per student rather than rolled back as a whole.
//
// The amount is the campaign's, never the request's: a body that names 5000
// points on a 10 point campaign is a request to break the rule.
func (s *Server) handleCampaignAwards(w http.ResponseWriter, r *http.Request) {
	campaignID, err := pathInt(r, "campaignID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in campaignAwardRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	if len(in.StudentIDs) == 0 {
		writeProblem(w, r, errs.Validation("Choose at least one student."))
		return
	}
	if len(in.StudentIDs) > 500 {
		writeProblem(w, r, errs.Validation("Award at most 500 students at a time."))
		return
	}

	user, _ := UserFrom(r.Context())

	out := service.NewBulkResult(len(in.StudentIDs))
	for _, raw := range in.StudentIDs {
		id, parseErr := uuid.Parse(raw)
		if parseErr != nil {
			out.Add(raw, errs.FieldValidation("student_ids", "That student id is not valid."))
			continue
		}
		_, err := s.attend.Award.Campaign(r.Context(), campaignID, id, user)
		out.Add(raw, err)
	}

	writeJSON(w, http.StatusOK, campaignAwardResponse{Awarded: out.Done, Failed: toBulkFailures(out.Failed)})
}

// ---------------------------------------------------------------------------
// Roles
// ---------------------------------------------------------------------------

func (s *Server) handleRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := s.admin.Roles(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, roleListResponse{
		Roles:          toRoles(roles),
		AllPermissions: domain.AllPermissions,
	})
}

type roleRequest struct {
	Permissions []domain.Permission `json:"permissions"`
}

func (s *Server) handleUpdateRole(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "roleID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in roleRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	role, err := s.admin.SetRolePermissions(r.Context(), id, in.Permissions, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toRole(role))
}

// ---------------------------------------------------------------------------
// The caller's own sessions
// ---------------------------------------------------------------------------

func (s *Server) handleMySessions(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	current := SessionIDFrom(r.Context())

	sessions, err := s.admin.MySessions(r.Context(), user.ID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toSessions(sessions, current))
}

func (s *Server) handleRevokeMySession(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFrom(r.Context())
	id := paramOrNotFound(r, "sessionID")

	if id == SessionIDFrom(r.Context()) {
		writeProblem(w, r, errs.Validation("That is this session. Sign out instead."))
		return
	}

	revoked, err := s.admin.RevokeSession(r.Context(), user.ID, id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	if !revoked {
		writeProblem(w, r, errs.NotFound("session"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Ledger CSV
// ---------------------------------------------------------------------------

func (s *Server) handleLedgerCSV(w http.ResponseWriter, r *http.Request) {
	studentID, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	ledger, err := s.points.StudentLedger(r.Context(), studentID, r.URL.Query().Get("month"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	rows := make([][]string, 0, len(ledger.Entries))
	for _, e := range ledger.Entries {
		rows = append(rows, []string{
			strconv.FormatInt(e.ID, 10),
			e.CreatedAt.Format(time.RFC3339),
			strconv.FormatInt(int64(e.Points), 10),
			string(e.Origin),
			e.CampaignName,
			e.CourseName,
			dash(e.SessionID),
			e.RewardName,
			e.Description,
			dash(e.CorrectsEntryID),
		})
	}
	writeCSV(w, "ledger-"+ledger.Student.WCode+".csv",
		[]string{"entry_id", "at", "points", "origin", "campaign", "course", "session", "reward", "description", "corrects_entry_id"},
		rows)
}

func dash(v *int64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatInt(*v, 10)
}
