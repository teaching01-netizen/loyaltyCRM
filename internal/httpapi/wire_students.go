package httpapi

import (
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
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
	// Phones are masked at rest-display (SEC-002): even PermStudent
	// consumers see only the last four digits. The admin edit form leaves
	// the field blank to keep the current number; a typed number replaces
	// it (and revokes the student's sessions server-side).
	Phone       string     `json:"phone,omitempty"`
	ParentPhone string     `json:"parent_phone,omitempty"`
	IsActive    bool       `json:"is_active"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	Balance     int32      `json:"balance"`
}

// toStudentRedacted is the field-level gate (SEC-001): the same row with
// the login-credential phones stripped. The full shape stays for
// PermStudent editors, whose form round-trips the phones.
func toStudentRedacted(s domain.Student) studentResponse {
	out := toStudent(s, nil)
	out.Phone = ""
	out.ParentPhone = ""
	return out
}

func toStudent(s domain.Student, crypto *service.PhoneCrypto) studentResponse {
	return studentResponse{
		StudentID:   s.ID,
		WCode:       s.WCode,
		FullName:    s.DisplayName(),
		FirstNameEN: s.FirstNameEN,
		LastNameEN:  s.LastNameEN,
		Nickname:    s.Nickname,
		School:      s.School,
		AvatarURL:   s.AvatarURL,
		Phone:       crypto.Mask(s.PhoneEnc),
		ParentPhone: crypto.Mask(s.ParentPhoneEnc),
		IsActive:    s.IsActive,
		ExpiresAt:   s.ExpiresAt,
		Balance:     s.Balance,
	}
}

type studentListResponse struct {
	Total    *int              `json:"total,omitempty"`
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
