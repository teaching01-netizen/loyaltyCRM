package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
)

// --- Courses --------------------------------------------------------------

type sessionResponse struct {
	SessionID   int64                `json:"session_id"`
	CourseID    int64                `json:"course_id"`
	Seq         int16                `json:"seq"`
	Name        string               `json:"name"`
	Status      domain.SessionStatus `json:"status"`
	StartsAt    *time.Time           `json:"starts_at,omitempty"`
	EndsAt      *time.Time           `json:"ends_at,omitempty"`
	Enrolled    int32                `json:"enrolled"`
	CheckedIn   int32                `json:"checked_in"`
	Campaign    campaignResponse     `json:"campaign"`
	LimitPoints *int32               `json:"limit_participation_points,omitempty"`
}

type campaignResponse struct {
	CampaignID      int64               `json:"campaign_id"`
	Code            string              `json:"code,omitempty"`
	Name            string              `json:"name"`
	Kind            domain.CampaignKind `json:"kind"`
	Points          int32               `json:"points"`
	LimitPerStudent *int32              `json:"limit_per_student,omitempty"`
	IsActive        bool                `json:"is_active"`
}

func toSession(s domain.Session) sessionResponse {
	return sessionResponse{
		SessionID:   s.ID,
		CourseID:    s.CourseID,
		Seq:         s.Seq,
		Name:        s.Name,
		Status:      s.Status,
		StartsAt:    s.StartsAt,
		EndsAt:      s.EndsAt,
		Enrolled:    s.Enrolled,
		CheckedIn:   s.CheckedIn,
		Campaign:    toCampaign(s.Campaign),
		LimitPoints: s.LimitParticipationPoints,
	}
}

func toCampaign(c domain.Campaign) campaignResponse {
	return campaignResponse{
		CampaignID:      c.ID,
		Code:            c.Code,
		Name:            c.Name,
		Kind:            c.Kind,
		Points:          c.Points,
		LimitPerStudent: c.LimitPerStudent,
		IsActive:        c.IsActive,
	}
}

type courseResponse struct {
	CourseID    int64             `json:"course_id"`
	Name        string            `json:"name"`
	Detail      string            `json:"detail,omitempty"`
	ImageURL    string            `json:"image_url,omitempty"`
	CycleStart  string            `json:"cycle_start"`
	CycleEnd    string            `json:"cycle_end"`
	CycleState  domain.CycleState `json:"cycle_state"`
	Enrolled    int32             `json:"enrolled"`
	IsActive    bool              `json:"is_active"`
	Teacher     string            `json:"teacher,omitempty"`
	TeacherID   *uuid.UUID        `json:"teacher_id,omitempty"`
	LiveSession *int64            `json:"live_session_id,omitempty"`
	NextSession *int64            `json:"next_session_id,omitempty"`
	LimitPoints *int32            `json:"limit_participation_points,omitempty"`
}

func toCourse(c service.CourseView) courseResponse {
	return courseResponse{
		CourseID:    c.ID,
		Name:        c.Name,
		Detail:      c.Detail,
		ImageURL:    c.ImageURL,
		CycleStart:  c.StartsOn.Format("2006-01-02"),
		CycleEnd:    c.EndsOn.Format("2006-01-02"),
		CycleState:  c.CycleState,
		Enrolled:    c.Enrolled,
		IsActive:    c.IsActive,
		Teacher:     c.TeacherName,
		TeacherID:   c.TeacherID,
		LiveSession: c.LiveSessionID,
		NextSession: c.NextSessionID,
		LimitPoints: c.LimitParticipationPoints,
	}
}

// teacherRow is one assignable teacher: an id and the name a picker shows.
type teacherRow struct {
	UserID   uuid.UUID `json:"user_id"`
	FullName string    `json:"full_name"`
}

type teacherListResponse struct {
	Teachers []teacherRow `json:"teachers"`
}

func toTeacherRow(t service.TeacherOption) teacherRow {
	return teacherRow{UserID: t.ID, FullName: t.FullName}
}

// courseCampaignsResponse is the pair the course edit form preselects: the
// campaigns this course already links to, by purpose.
type courseCampaignsResponse struct {
	AttendanceCampaignID *int64  `json:"attendance_campaign_id,omitempty"`
	EnrollmentCampaignID *int64  `json:"enrollment_campaign_id,omitempty"`
	OtherCampaignIDs     []int64 `json:"other_campaign_ids"`
}

type courseListResponse struct {
	Courses   []courseResponse `json:"courses"`
	Total     int              `json:"total"`
	Truncated bool             `json:"truncated"`
}

type courseDetailResponse struct {
	CourseID    int64             `json:"course_id"`
	Name        string            `json:"name"`
	Detail      string            `json:"detail"`
	ImageURL    string            `json:"image_url"`
	CycleStart  string            `json:"cycle_start"`
	CycleEnd    string            `json:"cycle_end"`
	CycleState  domain.CycleState `json:"cycle_state"`
	Teacher     string            `json:"teacher"`
	TeacherID   *uuid.UUID        `json:"teacher_id,omitempty"`
	Enrolled    int32             `json:"enrolled"`
	LimitPoints *int32            `json:"limit_participation_points"`
	Sessions    []sessionResponse `json:"sessions"`
}

func toCourseDetail(c service.Course) courseDetailResponse {
	sessions := make([]sessionResponse, 0, len(c.Sessions))
	for _, s := range c.Sessions {
		sessions = append(sessions, toSession(s))
	}
	return courseDetailResponse{
		CourseID:    c.ID,
		Name:        c.Name,
		Detail:      c.Detail,
		ImageURL:    c.ImageURL,
		CycleStart:  c.StartsOn.Format("2006-01-02"),
		CycleEnd:    c.EndsOn.Format("2006-01-02"),
		CycleState:  c.CycleState,
		Teacher:     c.TeacherName,
		TeacherID:   c.TeacherID,
		Enrolled:    c.Enrolled,
		LimitPoints: c.LimitParticipationPoints,
		Sessions:    sessions,
	}
}
