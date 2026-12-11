package httpapi

import (
	"time"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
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

type sessionStateRow struct {
	SessionID    int64      `json:"session_id"`
	SessionName  string     `json:"session_name"`
	CourseID     int64      `json:"course_id"`
	CourseName   string     `json:"course_name"`
	CheckedIn    bool       `json:"checked_in"`
	CheckedInAt  *time.Time `json:"checked_in_at,omitempty"`
	Source       string     `json:"source,omitempty"`
	PointsEarned int32      `json:"points_earned"`
}

func toSessionState(s *service.SessionState) *sessionStateRow {
	if s == nil {
		return nil
	}
	return &sessionStateRow{
		SessionID:    s.SessionID,
		SessionName:  s.SessionName,
		CourseID:     s.CourseID,
		CourseName:   s.CourseName,
		CheckedIn:    s.CheckedIn,
		CheckedInAt:  s.CheckedInAt,
		Source:       s.Source,
		PointsEarned: s.PointsEarned,
	}
}

type profileResponse struct {
	Student studentRow       `json:"student"`
	Months  []string         `json:"months"`
	Month   string           `json:"month"`
	Entries []ledgerRow      `json:"entries"`
	Bag     []bagRow         `json:"bag"`
	You     *sessionStateRow `json:"you"`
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
		You:             toSessionState(p.You),
		CollectionPlace: collectionPlace,
		CollectionHours: collectionHours,
	}
}

type classRow struct {
	SessionID    int64      `json:"session_id"`
	SessionName  string     `json:"session_name"`
	CourseID     int64      `json:"course_id"`
	CourseName   string     `json:"course_name"`
	Status       string     `json:"status"`
	StartsAt     *time.Time `json:"starts_at,omitempty"`
	Points       int32      `json:"points"`
	CheckedIn    bool       `json:"checked_in"`
	PointsEarned int32      `json:"points_earned"`
}

type homeResponse struct {
	Student studentRow      `json:"student"`
	Classes []classRow      `json:"classes"`
	Courses []homeCourseRow `json:"courses"`
}

type homeCourseRow struct {
	CourseID     int64               `json:"course_id"`
	CourseName   string              `json:"course_name"`
	TeacherName  string              `json:"teacher_name"`
	StartsOn     string              `json:"starts_on"`
	EndsOn       string              `json:"ends_on"`
	Attended     int32               `json:"attended"`
	Held         int32               `json:"held"`
	Upcoming     int32               `json:"upcoming"`
	PointsEarned int32               `json:"points_earned"`
	Attendance   []homeAttendanceRow `json:"attendance"`
	Next         *homeNextRow        `json:"next"`
}

type homeAttendanceRow struct {
	Seq   int16  `json:"seq"`
	State string `json:"state"`
}

type homeNextRow struct {
	SessionID   int64      `json:"session_id"`
	Seq         int16      `json:"seq"`
	SessionName string     `json:"session_name"`
	StartsAt    *time.Time `json:"starts_at,omitempty"`
	Points      int32      `json:"points"`
	Status      string     `json:"status"`
	CheckedIn   bool       `json:"checked_in"`
}

func toHome(h service.Home) homeResponse {
	classes := make([]classRow, 0, len(h.Classes))
	for _, c := range h.Classes {
		classes = append(classes, classRow{
			SessionID:    c.SessionID,
			SessionName:  c.SessionName,
			CourseID:     c.CourseID,
			CourseName:   c.CourseName,
			Status:       c.Status,
			StartsAt:     c.StartsAt,
			Points:       c.Points,
			CheckedIn:    c.CheckedIn,
			PointsEarned: c.PointsEarned,
		})
	}
	courses := make([]homeCourseRow, 0, len(h.Courses))
	for _, c := range h.Courses {
		att := make([]homeAttendanceRow, 0, len(c.Attendance))
		for _, a := range c.Attendance {
			att = append(att, homeAttendanceRow{Seq: a.Seq, State: a.State})
		}
		row := homeCourseRow{
			CourseID: c.CourseID, CourseName: c.CourseName, TeacherName: c.TeacherName,
			StartsOn: c.StartsOn.Format("2006-01-02"), EndsOn: c.EndsOn.Format("2006-01-02"),
			Attended: c.Attended, Held: c.Held, Upcoming: c.Upcoming,
			PointsEarned: c.PointsEarned, Attendance: att,
		}
		if c.Next != nil {
			row.Next = &homeNextRow{
				SessionID: c.Next.SessionID, Seq: c.Next.Seq, SessionName: c.Next.SessionName,
				StartsAt: c.Next.StartsAt, Points: c.Next.Points,
				Status: c.Next.Status, CheckedIn: c.Next.CheckedIn,
			}
		}
		courses = append(courses, row)
	}
	return homeResponse{Student: toStudentRow(h.Student), Classes: classes, Courses: courses}
}

type studentCourseProgressRow struct {
	Attended     int32 `json:"attended"`
	Held         int32 `json:"held"`
	PointsEarned int32 `json:"points_earned"`
	Upcoming     int32 `json:"upcoming"`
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

type studentCourseDetailSessionRow struct {
	SessionID    int64      `json:"session_id"`
	Seq          int16      `json:"seq"`
	SessionName  string     `json:"session_name"`
	Status       string     `json:"status"`
	StartsAt     *time.Time `json:"starts_at,omitempty"`
	EndsAt       *time.Time `json:"ends_at,omitempty"`
	Points       int32      `json:"points"`
	CheckedIn    bool       `json:"checked_in"`
	PointsEarned int32      `json:"points_earned"`
}

type studentCourseDetailResponse struct {
	Course   studentCourseDetailCourseRow    `json:"course"`
	Progress studentCourseProgressRow        `json:"progress"`
	Sessions []studentCourseDetailSessionRow `json:"sessions"`
}

func toStudentCourseDetail(d service.CourseDetail) studentCourseDetailResponse {
	sessions := make([]studentCourseDetailSessionRow, 0, len(d.Sessions))
	for _, sess := range d.Sessions {
		sessions = append(sessions, studentCourseDetailSessionRow{
			SessionID:    sess.SessionID,
			Seq:          sess.Seq,
			SessionName:  sess.SessionName,
			Status:       sess.Status,
			StartsAt:     sess.StartsAt,
			EndsAt:       sess.EndsAt,
			Points:       sess.Points,
			CheckedIn:    sess.CheckedIn,
			PointsEarned: sess.PointsEarned,
		})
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
		Progress: studentCourseProgressRow{
			Attended:     d.Progress.Attended,
			Held:         d.Progress.Held,
			PointsEarned: d.Progress.PointsEarned,
			Upcoming:     d.Progress.Upcoming,
		},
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

type checkInPoints struct {
	Awarded      int32  `json:"awarded"`
	Balance      int32  `json:"balance"`
	CampaignName string `json:"campaign_name"`
}

type publicCheckInResponse struct {
	CheckedIn bool           `json:"checked_in"`
	Already   bool           `json:"already"`
	Student   checkInStudent `json:"student"`
	Points    *checkInPoints `json:"points"`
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
	if outcome.Points != nil {
		out.Points = &checkInPoints{
			Awarded:      outcome.Points.Awarded,
			Balance:      outcome.Points.Balance,
			CampaignName: outcome.Points.CampaignName,
		}
	}
	return out
}

type campaignListResponse struct {
	Campaigns []campaignResponse `json:"campaigns"`
}
