package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/service"
)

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
