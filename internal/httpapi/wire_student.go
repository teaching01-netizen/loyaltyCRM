package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// --- The student surface --------------------------------------------------

type studentRewardRow struct {
	RewardID          int64  `json:"reward_id"`
	Name              string `json:"name"`
	Description       string `json:"description"`
	ImageURL          string `json:"image_url"`
	Points            int32  `json:"points"`
	EndsOn            string `json:"ends_on"`
	Redeemed          bool   `json:"redeemed"`
	InsufficientPoint bool   `json:"insufficient_point"`
}

type catalogueResponse struct {
	StudentID      string             `json:"student_id,omitempty"`
	Balance        int32              `json:"balance"`
	Rewards        []studentRewardRow `json:"rewards"`
	PerClassPoints int32              `json:"per_class_points,omitempty"`
}

func toCatalogue(c service.Catalogue) catalogueResponse {
	rewards := make([]studentRewardRow, 0, len(c.Rewards))
	for _, rw := range c.Rewards {
		rewards = append(rewards, studentRewardRow{
			RewardID:          rw.ID,
			Name:              rw.Name,
			Description:       rw.Description,
			ImageURL:          rw.ImageURL,
			Points:            rw.Points,
			EndsOn:            rw.EndsOn.Format("2006-01-02"),
			Redeemed:          rw.Redeemed,
			InsufficientPoint: rw.InsufficientPoint,
		})
	}
	return catalogueResponse{
		Balance:        c.Balance,
		Rewards:        rewards,
		PerClassPoints: c.PerClassPoints,
	}
}

type redeemedResponse struct {
	RedemptionID int64 `json:"redemption_id"`
	Points       int32 `json:"points"`
	Balance      int32 `json:"balance"`
}

type bagRow struct {
	RedemptionID int64                   `json:"redemption_id"`
	Reward       redemptionReward        `json:"reward"`
	Points       int32                   `json:"points"`
	Status       domain.RedemptionStatus `json:"status"`
	At           time.Time               `json:"at"`
	Reason       string                  `json:"reason"`
}

type profileResponse struct {
	SignedIn bool                  `json:"signed_in,omitempty"`
	Student  studentRow            `json:"student"`
	Months   []string              `json:"months"`
	Month    string                `json:"month"`
	Entries  []ledgerRow           `json:"entries"`
	Bag      []bagRow              `json:"bag"`
	You      *service.SessionState `json:"you"`
	// The school's pickup words, from operator config (see config.Load).
	// Empty when unset: the bag then asks the student to ask at the office
	// rather than printing hours nobody confirmed.
	CollectionPlace string `json:"collection_place,omitempty"`
	CollectionHours string `json:"collection_hours,omitempty"`
}

func toProfile(p service.Profile, collectionPlace, collectionHours string) profileResponse {
	bag := make([]bagRow, 0, len(p.Bag))
	for _, row := range p.Bag {
		bag = append(bag, bagRow{
			RedemptionID: row.ID,
			Reward:       redemptionReward{RewardID: row.RewardID, Name: row.RewardName, ImageURL: row.RewardImageURL},
			Points:       row.Points,
			Status:       row.Status,
			At:           row.CreatedAt,
			Reason:       row.Reason,
		})
	}
	return profileResponse{
		Student:         toStudentRow(p.Student),
		Months:          p.Months,
		Month:           p.Month,
		Entries:         toLedgerRows(p.Entries),
		Bag:             bag,
		You:             p.You,
		CollectionPlace: collectionPlace,
		CollectionHours: collectionHours,
	}
}

type homeResponse struct {
	Student studentRow      `json:"student"`
	Classes []service.Class `json:"classes"`
	Courses []homeCourseRow `json:"courses"`
}

type homeCourseRow struct {
	CourseID     int64                    `json:"course_id"`
	CourseName   string                   `json:"course_name"`
	TeacherName  string                   `json:"teacher_name"`
	StartsOn     string                   `json:"starts_on"`
	EndsOn       string                   `json:"ends_on"`
	Attended     int32                    `json:"attended"`
	Held         int32                    `json:"held"`
	Upcoming     int32                    `json:"upcoming"`
	PointsEarned int32                    `json:"points_earned"`
	Attendance   []service.HomeAttendance `json:"attendance"`
	Next         *service.HomeNext        `json:"next"`
}

func toHome(h service.Home) homeResponse {
	classes := h.Classes
	if classes == nil {
		classes = []service.Class{}
	}
	courses := make([]homeCourseRow, 0, len(h.Courses))
	for _, c := range h.Courses {
		att := c.Attendance
		if att == nil {
			att = []service.HomeAttendance{}
		}
		row := homeCourseRow{
			CourseID: c.CourseID, CourseName: c.CourseName, TeacherName: c.TeacherName,
			StartsOn: c.StartsOn.Format("2006-01-02"), EndsOn: c.EndsOn.Format("2006-01-02"),
			Attended: c.Attended, Held: c.Held, Upcoming: c.Upcoming,
			PointsEarned: c.PointsEarned, Attendance: att,
		}
		row.Next = c.Next
		courses = append(courses, row)
	}
	return homeResponse{Student: toStudentRow(h.Student), Classes: classes, Courses: courses}
}

type studentCourseDetailCourseRow struct {
	CourseID    int64  `json:"course_id"`
	CourseName  string `json:"course_name"`
	TeacherName string `json:"teacher_name"`
	StartsOn    string `json:"starts_on"`
	EndsOn      string `json:"ends_on"`
	Detail      string `json:"detail"`
	ImageURL    string `json:"image_url"`
}

type studentCourseDetailResponse struct {
	Course   studentCourseDetailCourseRow  `json:"course"`
	Progress service.CourseProgress        `json:"progress"`
	Sessions []service.CourseDetailSession `json:"sessions"`
}

func toStudentCourseDetail(d service.CourseDetail) studentCourseDetailResponse {
	sessions := d.Sessions
	if sessions == nil {
		sessions = []service.CourseDetailSession{}
	}
	return studentCourseDetailResponse{
		Course: studentCourseDetailCourseRow{
			CourseID:    d.Course.ID,
			CourseName:  d.Course.Name,
			TeacherName: d.Course.TeacherName,
			StartsOn:    d.Course.StartsOn.Format("2006-01-02"),
			EndsOn:      d.Course.EndsOn.Format("2006-01-02"),
			Detail:      d.Course.Detail,
			ImageURL:    d.Course.ImageURL,
		},
		Progress: d.Progress,
		Sessions: sessions,
	}
}

type checkInInfoResponse struct {
	Valid       bool        `json:"valid"`
	CourseName  string      `json:"course_name"`
	SessionName string      `json:"session_name"`
	ExpiresAt   time.Time   `json:"expires_at"`
	Student     *studentRow `json:"student"`
}

type publicCheckInResponse struct {
	CheckedIn bool                   `json:"checked_in"`
	Already   bool                   `json:"already"`
	Student   checkInStudent         `json:"student"`
	Points    *service.AwardedPoints `json:"points"`
}

// toPublicCheckIn is the answer to a scan. The points are the campaign's and
// only exist when the scan earned them, which is why the field is a pointer
// rather than a zero the client cannot tell from "no award".
func toPublicCheckIn(outcome service.CheckInOutcome) publicCheckInResponse {
	out := publicCheckInResponse{
		CheckedIn: !outcome.Already,
		Already:   outcome.Already,
		Student: checkInStudent{
			WCode:    outcome.Student.WCode,
			FullName: outcome.Student.DisplayName(),
		},
	}
	out.Points = outcome.Points
	return out
}

type campaignListResponse struct {
	Campaigns []domain.Campaign `json:"campaigns"`
}

// --- Campaign recipients ----------------------------------------------------

type campaignRecipientRow struct {
	EntryID   int64     `json:"entry_id"`
	StudentID uuid.UUID `json:"student_id"`
	WCode     string    `json:"wcode"`
	FullName  string    `json:"full_name"`
	Points    int32     `json:"points"`
	By        string    `json:"by"`
	At        time.Time `json:"at"`
}

type campaignRecipientListResponse struct {
	Total      *int                   `json:"total,omitempty"`
	Recipients []campaignRecipientRow `json:"recipients"`
	NextCursor *int64                 `json:"next_cursor"`
}

func toCampaignRecipients(rows []service.MovementView) campaignRecipientListResponse {
	out := make([]campaignRecipientRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, campaignRecipientRow{
			EntryID:   row.ID,
			StudentID: row.StudentID,
			WCode:     row.WCode,
			FullName:  row.FullName,
			Points:    row.Points,
			By:        row.ActorName,
			At:        row.CreatedAt,
		})
	}
	var next *int64
	if len(rows) > 0 {
		last := rows[len(rows)-1].ID
		next = &last
	}
	return campaignRecipientListResponse{Recipients: out, NextCursor: next}
}

// --- Student devices (SEC-002) -------------------------------------------

type studentDeviceRow struct {
	SessionID   string    `json:"session_id"`
	IP          string    `json:"ip"`
	UserAgent   string    `json:"user_agent"`
	CreatedAt   time.Time `json:"created_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	ThisSession bool      `json:"this_session"`
}

type studentDeviceListResponse struct {
	Devices []studentDeviceRow `json:"devices"`
}

func toStudentDevices(rows []store.LoginSessionRow, currentHash string) studentDeviceListResponse {
	out := make([]studentDeviceRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, studentDeviceRow{
			SessionID: row.Hash, IP: row.IP, UserAgent: row.UserAgent,
			CreatedAt: row.CreatedAt, LastSeenAt: row.LastSeenAt, ExpiresAt: row.ExpiresAt,
			ThisSession: row.Hash == currentHash && currentHash != "",
		})
	}
	return studentDeviceListResponse{Devices: out}
}
