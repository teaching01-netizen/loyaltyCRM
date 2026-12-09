// The wire: every response body this API sends, in one file.
//
// The shape a client reads used to be derived in four places: an inline map in
// each handler, response structs in two files, and a hand-written TypeScript
// type in web/. Nothing crossed those seams, so a field could be renamed on one
// side and only a browser would notice, and two of them had already drifted:
// the role list sent role_id while the client read id, and the absence row sent
// no checked_in while the client's type required it.
//
// One type per payload, one constructor where a service value has to be mapped,
// and one test that checks every key the TypeScript declares exists here.
package httpapi

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// --- Health ---------------------------------------------------------------

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	UptimeS int64  `json:"uptime_s"`
}

type readyResponse struct {
	Status   string `json:"status"`
	Database string `json:"database"`
}

// --- Auth -----------------------------------------------------------------

type meResponse struct {
	UserID      uuid.UUID           `json:"user_id"`
	Email       string              `json:"email"`
	FullName    string              `json:"full_name"`
	Role        string              `json:"role"`
	CSRFToken   string              `json:"csrf_token"`
	Permissions []domain.Permission `json:"permissions"`
}

// toMe reads the account out of the session. Login and the me route both send
// this body, so they are one constructor rather than two copies of six lines.
func toMe(user domain.User, csrfToken string) meResponse {
	return meResponse{
		UserID:      user.ID,
		Email:       user.Email,
		FullName:    user.FullName,
		Role:        user.Role.Name,
		CSRFToken:   csrfToken,
		Permissions: user.Role.Permissions,
	}
}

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
	AttendanceCampaignID *int64 `json:"attendance_campaign_id,omitempty"`
	EnrollmentCampaignID *int64 `json:"enrollment_campaign_id,omitempty"`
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

// --- Students -------------------------------------------------------------

type studentResponse struct {
	StudentID   uuid.UUID `json:"student_id"`
	WCode       string    `json:"wcode"`
	FullName    string    `json:"full_name"`
	FirstNameEN string    `json:"first_name_en,omitempty"`
	LastNameEN  string    `json:"last_name_en,omitempty"`
	Nickname    string    `json:"nickname,omitempty"`
	School      string    `json:"school,omitempty"`
	AvatarURL   string    `json:"avatar_url,omitempty"`
	// Phones ride the admin shape because the edit form round-trips them:
	// a field the form sends back blank is a field the update erases, and
	// the phone is half of the student's login.
	Phone       string `json:"phone,omitempty"`
	ParentPhone string `json:"parent_phone,omitempty"`
	IsActive    bool   `json:"is_active"`
	Balance     int32  `json:"balance"`
}

func toStudent(s domain.Student) studentResponse {
	return studentResponse{
		StudentID:   s.ID,
		WCode:       s.WCode,
		FullName:    s.DisplayName(),
		FirstNameEN: s.FirstNameEN,
		LastNameEN:  s.LastNameEN,
		Nickname:    s.Nickname,
		School:      s.School,
		AvatarURL:   s.AvatarURL,
		Phone:       s.Phone,
		ParentPhone: s.ParentPhone,
		IsActive:    s.IsActive,
		Balance:     s.Balance,
	}
}

type studentListResponse struct {
	Students []studentResponse `json:"students"`
}

// studentRow is a student as they see themselves: five fields rather than the
// admin table's ten, because a student does not need their own avatar flag.
type studentRow struct {
	StudentID uuid.UUID `json:"student_id"`
	WCode     string    `json:"wcode"`
	FullName  string    `json:"full_name"`
	Nickname  string    `json:"nickname"`
	School    string    `json:"school"`
	Balance   int32     `json:"balance"`
}

func toStudentRow(s domain.Student) studentRow {
	return studentRow{
		StudentID: s.ID,
		WCode:     s.WCode,
		FullName:  s.DisplayName(),
		Nickname:  s.Nickname,
		School:    s.School,
		Balance:   s.Balance,
	}
}

// checkInStudent is the two-line greeting after a scan: the number and the name,
// which is all a student needs to see that the row is theirs.
type checkInStudent struct {
	WCode    string `json:"wcode"`
	FullName string `json:"full_name"`
}

// --- Room -----------------------------------------------------------------

type qrResponse struct {
	Rotation           int16     `json:"rotation"`
	SVG                string    `json:"svg"`
	Token              string    `json:"token"`
	IssuedAt           time.Time `json:"issued_at"`
	ExpiresAt          time.Time `json:"expires_at"`
	RotationsRemaining int       `json:"rotations_remaining"`
	CycleExhausted     bool      `json:"cycle_exhausted"`
}

func toQR(payload service.QRPayload) qrResponse {
	return qrResponse{
		Rotation:           payload.Rotation,
		SVG:                payload.SVG,
		Token:              payload.Token,
		IssuedAt:           payload.IssuedAt,
		ExpiresAt:          payload.ExpiresAt,
		RotationsRemaining: payload.RotationsRemaining,
		CycleExhausted:     payload.CycleExhausted,
	}
}

type rosterResponse struct {
	StudentID     uuid.UUID  `json:"student_id"`
	WCode         string     `json:"wcode"`
	FullName      string     `json:"full_name"`
	Nickname      string     `json:"nickname,omitempty"`
	School        string     `json:"school,omitempty"`
	AvatarURL     string     `json:"avatar_url,omitempty"`
	CheckedIn     bool       `json:"checked_in"`
	CheckedInAt   *time.Time `json:"checked_in_at,omitempty"`
	Source        string     `json:"checkin_source,omitempty"`
	AddedBy       string     `json:"added_by,omitempty"`
	PointsAwarded int32      `json:"points_awarded"`
	CanAward      bool       `json:"can_award"`
}

type roomResponse struct {
	Session sessionResponse  `json:"session"`
	QR      qrResponse       `json:"qr"`
	Roster  []rosterResponse `json:"roster"`
}

func toRoom(room service.RoomView) roomResponse {
	roster := make([]rosterResponse, 0, len(room.Roster))
	for _, e := range room.Roster {
		roster = append(roster, rosterResponse{
			StudentID:     e.Student.ID,
			WCode:         e.Student.WCode,
			FullName:      e.Student.DisplayName(),
			Nickname:      e.Student.Nickname,
			School:        e.Student.School,
			AvatarURL:     e.Student.AvatarURL,
			CheckedIn:     e.CheckedIn,
			CheckedInAt:   e.CheckedInAt,
			Source:        e.Source,
			AddedBy:       e.ActorName,
			PointsAwarded: e.AwardedThisSession,
			CanAward:      e.CanAward,
		})
	}
	return roomResponse{Session: toSession(room.Session), QR: toQR(room.QR), Roster: roster}
}

// --- Points ---------------------------------------------------------------

type awardResponse struct {
	StudentID uuid.UUID `json:"student_id"`
	Points    int32     `json:"points"`
	Balance   int32     `json:"balance"`
}

type balanceResponse struct {
	Balance int32 `json:"balance"`
}

type ledgerRow struct {
	EntryID         int64               `json:"entry_id"`
	StudentID       uuid.UUID           `json:"student_id"`
	Points          int32               `json:"points"`
	Origin          domain.LedgerOrigin `json:"origin"`
	CampaignID      *int64              `json:"campaign_id,omitempty"`
	CampaignName    string              `json:"campaign_name,omitempty"`
	CourseID        *int64              `json:"course_id,omitempty"`
	CourseName      string              `json:"course_name,omitempty"`
	SessionID       *int64              `json:"session_id,omitempty"`
	RewardID        *int64              `json:"reward_id,omitempty"`
	RedemptionID    *int64              `json:"redemption_id,omitempty"`
	RewardName      string              `json:"reward_name,omitempty"`
	Description     string              `json:"description"`
	CorrectsEntryID *int64              `json:"corrects_entry_id,omitempty"`
	ActorID         *uuid.UUID          `json:"actor_id,omitempty"`
	ActorName       string              `json:"actor_name,omitempty"`
	At              time.Time           `json:"at"`
}

// toLedgerRows is the ledger's wire shape: the domain carries the movement
// and this names it, so a rename on the wire cannot change the domain.
func toLedgerRows(entries []domain.LedgerEntry) []ledgerRow {
	out := make([]ledgerRow, 0, len(entries))
	for _, e := range entries {
		out = append(out, ledgerRow{
			EntryID:         e.ID,
			StudentID:       e.StudentID,
			Points:          e.Points,
			Origin:          e.Origin,
			CampaignID:      e.CampaignID,
			CampaignName:    e.CampaignName,
			CourseID:        e.CourseID,
			CourseName:      e.CourseName,
			SessionID:       e.SessionID,
			RewardID:        e.RewardID,
			RedemptionID:    e.RedemptionID,
			RewardName:      e.RewardName,
			Description:     e.Description,
			CorrectsEntryID: e.CorrectsEntryID,
			ActorID:         e.ActorID,
			ActorName:       e.ActorName,
			At:              e.CreatedAt,
		})
	}
	return out
}

type ledgerResponse struct {
	StudentID uuid.UUID   `json:"student_id"`
	WCode     string      `json:"wcode"`
	FullName  string      `json:"full_name"`
	Balance   int32       `json:"balance"`
	Month     string      `json:"month"`
	Months    []string    `json:"months"`
	Entries   []ledgerRow `json:"entries"`
	Total     int32       `json:"total"`
}

func toLedger(l service.LedgerView) ledgerResponse {
	return ledgerResponse{
		StudentID: l.Student.ID,
		WCode:     l.Student.WCode,
		FullName:  l.Student.DisplayName(),
		Balance:   l.Student.Balance,
		Month:     l.Month,
		Months:    l.Months,
		Entries:   toLedgerRows(l.Entries),
		Total:     l.Total,
	}
}

// --- Absences -------------------------------------------------------------

type absenceRow struct {
	StudentID uuid.UUID  `json:"student_id"`
	WCode     string     `json:"wcode"`
	FullName  string     `json:"full_name"`
	School    string     `json:"school,omitempty"`
	Note      string     `json:"note,omitempty"`
	NoteBy    string     `json:"note_by,omitempty"`
	NotedAt   *time.Time `json:"noted_at,omitempty"`
}

type absenceListResponse struct {
	SessionID      int64        `json:"session_id"`
	Enrolled       int          `json:"enrolled"`
	CheckedIn      int          `json:"checked_in"`
	AttendanceRate float64      `json:"attendance_rate"`
	Absent         []absenceRow `json:"absent"`
}

func toAbsences(report service.AbsenceReport) absenceListResponse {
	absent := make([]absenceRow, 0, len(report.Absent))
	for _, a := range report.Absent {
		absent = append(absent, absenceRow{
			StudentID: a.Student.ID,
			WCode:     a.Student.WCode,
			FullName:  a.Student.DisplayName(),
			School:    a.Student.School,
			Note:      a.Note,
			NoteBy:    a.NoteBy,
			NotedAt:   a.NotedAt,
		})
	}
	return absenceListResponse{
		SessionID:      report.SessionID,
		Enrolled:       report.Enrolled,
		CheckedIn:      report.CheckedIn,
		AttendanceRate: report.AttendanceRate,
		Absent:         absent,
	}
}

// --- Rewards --------------------------------------------------------------

type rewardRow struct {
	RewardID int64  `json:"reward_id"`
	Name     string `json:"name"`
	// Description and Ordering ride along because the edit form sends
	// both back: a field the form cannot see is a field the update
	// resets to empty/zero.
	Description string             `json:"description"`
	Points      int32              `json:"points"`
	ImageURL    string             `json:"image_url"`
	StartsOn    string             `json:"starts_on"`
	EndsOn      string             `json:"ends_on"`
	IsActive    bool               `json:"is_active"`
	Ordering    int32              `json:"ordering"`
	Redeemed    int32              `json:"redeemed"`
	State       domain.RewardState `json:"state"`
}

type rewardListResponse struct {
	Rewards []rewardRow `json:"rewards"`
}

func toRewards(rows []service.RewardView) rewardListResponse {
	out := make([]rewardRow, 0, len(rows))
	for _, rw := range rows {
		out = append(out, rewardRow{
			RewardID:    rw.ID,
			Name:        rw.Name,
			Description: rw.Description,
			Points:      rw.Points,
			ImageURL:    rw.ImageURL,
			StartsOn:    rw.StartsOn.Format("2006-01-02"),
			EndsOn:      rw.EndsOn.Format("2006-01-02"),
			IsActive:    rw.IsActive,
			Ordering:    rw.Ordering,
			Redeemed:    rw.Redeemed,
			State:       rw.State,
		})
	}
	return rewardListResponse{Rewards: out}
}

type redemptionStudent struct {
	StudentID uuid.UUID `json:"student_id"`
	WCode     string    `json:"wcode"`
	FullName  string    `json:"full_name"`
}

type redemptionReward struct {
	RewardID int64  `json:"reward_id"`
	Name     string `json:"name"`
}

type redemptionRow struct {
	RedemptionID int64                   `json:"redemption_id"`
	At           time.Time               `json:"at"`
	Student      redemptionStudent       `json:"student"`
	Reward       redemptionReward        `json:"reward"`
	Points       int32                   `json:"points"`
	Status       domain.RedemptionStatus `json:"status"`
	AgeHours     int64                   `json:"age_hours"`
	Reason       string                  `json:"reason"`
}

type redemptionListResponse struct {
	Redemptions []redemptionRow `json:"redemptions"`
	NextCursor  *int64          `json:"next_cursor"`
}

func toRedemptions(rows []service.QueueRow) redemptionListResponse {
	out := make([]redemptionRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, redemptionRow{
			RedemptionID: row.ID,
			At:           row.CreatedAt,
			Student: redemptionStudent{
				StudentID: row.StudentID,
				WCode:     row.WCode,
				FullName:  row.FullName,
			},
			Reward:   redemptionReward{RewardID: row.RewardID, Name: row.RewardName},
			Points:   row.Points,
			Status:   row.Status,
			AgeHours: int64(row.AgeHours),
			Reason:   row.Reason,
		})
	}
	return redemptionListResponse{Redemptions: out, NextCursor: nextCursor(rows)}
}

// nextCursor is the id of the last row, which is what the next page starts
// after. A page that stops halfway is the only case that has one.
func nextCursor(rows []service.QueueRow) *int64 {
	if len(rows) == 0 {
		return nil
	}
	id := rows[len(rows)-1].ID
	return &id
}

// --- Bulk actions ---------------------------------------------------------

// deliverResponse names the field `delivered` rather than `done`, because the
// queue screen says "18 delivered, 2 failed" and the JSON should say the same.
// A bulk failure is one row that did not move, whichever bulk action it came
// from: a redemption, a student, an imported row. One shape, one key, one
// sentence under the row it belongs to.
type bulkFailure struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

func toBulkFailures(failed []service.BulkFailure) []bulkFailure {
	out := make([]bulkFailure, 0, len(failed))
	for _, f := range failed {
		out = append(out, bulkFailure{ID: f.ID, Code: f.Code, Detail: f.Detail})
	}
	return out
}

type deliverResponse struct {
	Delivered []string      `json:"delivered"`
	Failed    []bulkFailure `json:"failed"`
}

type campaignAwardResponse struct {
	Awarded []string      `json:"awarded"`
	Failed  []bulkFailure `json:"failed"`
}

// --- Created rows ---------------------------------------------------------

type createdCourse struct {
	CourseID int64 `json:"course_id"`
}

type createdCampaign struct {
	CampaignID int64 `json:"campaign_id"`
}

type createdStudent struct {
	StudentID uuid.UUID `json:"student_id"`
}

type createdReward struct {
	RewardID int64 `json:"reward_id"`
}

type createdStaff struct {
	UserID uuid.UUID `json:"user_id"`
}

type enrolledResponse struct {
	Added int `json:"added"`
}

// --- Audit ----------------------------------------------------------------

type auditRow struct {
	EntryID   int64      `json:"entry_id"`
	ActorID   *uuid.UUID `json:"actor_id"`
	ActorName string     `json:"actor_name"`
	Action    string     `json:"action"`
	Entity    string     `json:"entity"`
	EntityID  string     `json:"entity_id"`
	Before    any        `json:"before"`
	After     any        `json:"after"`
	At        time.Time  `json:"at"`
}

type auditListResponse struct {
	Entries    []auditRow `json:"entries"`
	NextCursor *int64     `json:"next_cursor"`
}

func toAudit(entries []store.Entry) auditListResponse {
	out := make([]auditRow, 0, len(entries))
	for _, e := range entries {
		out = append(out, auditRow{
			EntryID:   e.ID,
			ActorID:   e.ActorID,
			ActorName: e.ActorName,
			Action:    e.Action,
			Entity:    e.Entity,
			EntityID:  e.EntityID,
			Before:    jsonOrNil(e.Before),
			After:     jsonOrNil(e.After),
			At:        e.At,
		})
	}
	if len(out) == 0 {
		return auditListResponse{Entries: out}
	}
	last := out[len(out)-1].EntryID
	return auditListResponse{Entries: out, NextCursor: &last}
}

type auditActionsResponse struct {
	Actions []string `json:"actions"`
}

// jsonOrNil keeps a stored payload as JSON rather than as a base64 string,
// which is what encoding/json does with a []byte that is not wrapped.
func jsonOrNil(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

// --- Roles and staff ------------------------------------------------------

type roleResponse struct {
	RoleID      int64               `json:"role_id"`
	Name        string              `json:"name"`
	Permissions []domain.Permission `json:"permissions"`
}

func toRole(role domain.Role) roleResponse {
	return roleResponse{RoleID: role.ID, Name: role.Name, Permissions: role.Permissions}
}

func toRoles(roles []domain.Role) []roleResponse {
	out := make([]roleResponse, 0, len(roles))
	for _, role := range roles {
		out = append(out, toRole(role))
	}
	return out
}

type roleListResponse struct {
	Roles          []roleResponse      `json:"roles"`
	AllPermissions []domain.Permission `json:"all_permissions"`
}

type staffRow struct {
	UserID      uuid.UUID           `json:"user_id"`
	Email       string              `json:"email"`
	FullName    string              `json:"full_name"`
	RoleID      int64               `json:"role_id"`
	Role        string              `json:"role"`
	Permissions []domain.Permission `json:"permissions"`
	IsActive    bool                `json:"is_active"`
	CreatedAt   time.Time           `json:"created_at"`
}

func toStaffRows(rows []service.StaffView) []staffRow {
	out := make([]staffRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, staffRow{
			UserID:      row.ID,
			Email:       row.Email,
			FullName:    row.FullName,
			RoleID:      row.RoleID,
			Role:        row.RoleName,
			Permissions: row.Permissions,
			IsActive:    row.IsActive,
			CreatedAt:   row.CreatedAt,
		})
	}
	return out
}

type staffListResponse struct {
	Staff []staffRow     `json:"staff"`
	Roles []roleResponse `json:"roles"`
}

// --- Sessions -------------------------------------------------------------

type sessionRow struct {
	SessionID   string    `json:"session_id"`
	IP          string    `json:"ip"`
	UserAgent   string    `json:"user_agent"`
	CreatedAt   time.Time `json:"created_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
	ExpiresAt   time.Time `json:"expires_at"`
	ThisSession bool      `json:"this_session"`
}

type mySessionsResponse struct {
	Sessions []sessionRow `json:"sessions"`
}

func toSessions(rows []store.SessionRow, current string) mySessionsResponse {
	out := make([]sessionRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, sessionRow{
			SessionID:   row.ID,
			IP:          row.IP,
			UserAgent:   row.UserAgent,
			CreatedAt:   row.CreatedAt,
			LastSeenAt:  row.LastSeenAt,
			ExpiresAt:   row.ExpiresAt,
			ThisSession: row.ID == current,
		})
	}
	return mySessionsResponse{Sessions: out}
}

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
	Balance int32              `json:"balance"`
	Rewards []studentRewardRow `json:"rewards"`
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
		Balance: c.Balance,
		Rewards: rewards,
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
}

func toProfile(p service.Profile) profileResponse {
	bag := make([]bagRow, 0, len(p.Bag))
	for _, row := range p.Bag {
		bag = append(bag, bagRow{
			RedemptionID: row.ID,
			Reward:       redemptionReward{RewardID: row.RewardID, Name: row.RewardName},
			Points:       row.Points,
			Status:       row.Status,
			At:           row.CreatedAt,
			Reason:       row.Reason,
		})
	}
	return profileResponse{
		Student: toStudentRow(p.Student),
		Months:  p.Months,
		Month:   p.Month,
		Entries: toLedgerRows(p.Entries),
		Bag:     bag,
		You:     toSessionState(p.You),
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
	Student studentRow `json:"student"`
	Classes []classRow `json:"classes"`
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
	return homeResponse{Student: toStudentRow(h.Student), Classes: classes}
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
