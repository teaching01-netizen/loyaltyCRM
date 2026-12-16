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
	// OtherCampaignIDs nil means leave the Other links alone (update);
	// a present list, even empty, replaces them.
	OtherCampaignIDs []int64 `json:"other_campaign_ids"`
	// ExpectedLinkRevision (S03): absent/empty predates the stale-save
	// check; a present stale value is refused with a conflict.
	ExpectedLinkRevision string `json:"expected_link_revision"`
	ClassCount           int    `json:"class_count"`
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
		OtherCampaignIDs:        in.OtherCampaignIDs,
		ExpectedLinkRevision:    in.ExpectedLinkRevision,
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
	id, err := s.AdminCourses.CreateCourse(r.Context(), d, user)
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
	if err := s.AdminCourses.UpdateCourse(r.Context(), id, d, user); err != nil {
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

	links, err := s.AdminCourses.CourseCampaigns(r.Context(), id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, links)
}

// handleTeachers lists assignable teachers for the course form picker.
func (s *Server) handleTeachers(w http.ResponseWriter, r *http.Request) {
	teachers, err := s.AdminCourses.Teachers(r.Context())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, teacherListResponse{Teachers: teachers})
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
	if err := s.AdminCourses.SetCourseActive(r.Context(), id, *in.IsActive, user); err != nil {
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

	students, err := s.AdminCourses.EnrolledStudents(r.Context(), id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	// SEC-001: this list is PermCourse, but the phones are PermStudent
	// data (the login credential) and ride only to PermStudent consumers.
	user, _ := UserFrom(r.Context())
	includePhones := user.Can(domain.PermStudent)
	out := make([]studentResponse, 0, len(students))
	for _, st := range students {
		if includePhones {
			out = append(out, toStudent(st, s.PhoneCrypto))
		} else {
			out = append(out, toStudentRedacted(st))
		}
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
	result, err := s.AdminCourses.Enroll(r.Context(), courseID, ids, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, enrolledResponse{
		Added: result.Added, Awarded: result.Awarded,
		AwardFailures: result.AwardFailures,
	})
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
	if err := s.AdminCourses.Unenroll(r.Context(), courseID, studentID, user); err != nil {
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
	campaigns, err := s.AdminCourses.Campaigns(r.Context(), r.URL.Query().Get("kind"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, campaignListResponse{Campaigns: campaigns})
}

func (s *Server) handleCreateCampaign(w http.ResponseWriter, r *http.Request) {
	var in campaignDraftRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	id, err := s.AdminCourses.CreateCampaign(r.Context(), in.draft(), user)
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

	user, _ := UserFrom(r.Context())
	if err := s.AdminCourses.UpdateCampaign(r.Context(), id, in.draft(), user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleCampaignRecipients lists one campaign's ledger awards, newest
// first, for the Give-points sheet's recipients history. All origins count:
// the ledger rows carrying this campaign_id are the history, however they
// were earned.
func (s *Server) handleCampaignRecipients(w http.ResponseWriter, r *http.Request) {
	page, ok := requestedPage(w, r)
	if !ok {
		return
	}

	campaignID, err := pathInt(r, "campaignID")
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
		n, perr := strconv.Atoi(raw)
		if perr != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = n
	}

	// A campaign that does not exist has no recipients to list; say so the
	// way the award path does instead of an empty page that looks like
	// "nobody has been awarded yet". The wired AdminCourses always answers;
	// the guard only keeps a Points-only test server from panicking here.
	if s.AdminCourses != nil {
		campaigns, err := s.AdminCourses.Campaigns(r.Context(), "")
		if err != nil {
			writeProblem(w, r, err)
			return
		}
		found := false
		for _, campaign := range campaigns {
			if campaign.ID == campaignID {
				found = true
				break
			}
		}
		if !found {
			writeProblem(w, r, errs.NotFound("campaign"))
			return
		}
	}

	rows, err := s.Points.CampaignRecipients(r.Context(), campaignID, afterID, limit, r.URL.Query().Get("q"), page)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	response := toCampaignRecipients(rows)
	response.Total = pageTotal(page)
	writeJSON(w, http.StatusOK, response)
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

	user, _ := UserFrom(r.Context())
	id, err := s.AdminStudents.CreateStudent(r.Context(), in.draft(), user)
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

	user, _ := UserFrom(r.Context())
	if err := s.AdminStudents.UpdateStudent(r.Context(), id, in.draft(), user); err != nil {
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

	user, _ := UserFrom(r.Context())
	if err := s.AdminStudents.Terminate(r.Context(), id, user); err != nil {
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

	user, _ := UserFrom(r.Context())
	if err := s.AdminStudents.Reactivate(r.Context(), id, user); err != nil {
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

	user, _ := UserFrom(r.Context())
	id, err := s.AdminRewards.CreateReward(r.Context(), d, user)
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

	user, _ := UserFrom(r.Context())
	if err := s.AdminRewards.UpdateReward(r.Context(), id, d, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// parseDate accepts the date a browser sends from an input[type=date].
func parseDate(raw string) (time.Time, error) {
	return time.Parse("2006-01-02", raw)
}
