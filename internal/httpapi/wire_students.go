package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
)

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
	Phone       string     `json:"phone,omitempty"`
	ParentPhone string     `json:"parent_phone,omitempty"`
	IsActive    bool       `json:"is_active"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	Balance     int32      `json:"balance"`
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
		ExpiresAt:   s.ExpiresAt,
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
