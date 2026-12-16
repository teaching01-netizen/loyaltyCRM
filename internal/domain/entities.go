// Package domain holds entities and rules. It imports nothing of ours, which
// is what makes the points rules testable without a database or a request.
package domain

import (
	"time"

	"github.com/google/uuid"
)

// Permission flags. The same ten the Warwick admin exposed, so a migrated role
// keeps its meaning.
type Permission string

const (
	PermHome            Permission = "home"
	PermClassAttendance Permission = "class_attendance"
	PermCourse          Permission = "course"
	PermCampaign        Permission = "campaign"
	PermStudent         Permission = "student"
	PermReward          Permission = "reward"
	PermRedemption      Permission = "redemption"
	PermPoint           Permission = "point"
	PermRolePermission  Permission = "role_permission"
	PermAdministrator   Permission = "administrator"
)

// AllPermissions is the fixed set a role editor offers.
var AllPermissions = []Permission{
	PermHome, PermClassAttendance, PermCourse, PermCampaign, PermStudent,
	PermReward, PermRedemption, PermPoint, PermRolePermission, PermAdministrator,
}

// Role is a named permission set.
// The json tags are the wire shape. Audit, realtime and bundle paths never
// marshal a Role directly (they use explicit maps/CSV rows), so tagging here
// changes no stored or streamed bytes beyond the API response.
type Role struct {
	ID          int64        `json:"role_id"`
	Name        string       `json:"name"`
	Permissions []Permission `json:"permissions"`
}

// Has reports whether the role grants a permission.
func (r Role) Has(p Permission) bool {
	for _, granted := range r.Permissions {
		if granted == p {
			return true
		}
	}
	return false
}

// User is a staff account.
type User struct {
	ID           uuid.UUID
	Email        string
	FullName     string
	PasswordHash string
	Role         Role
	IsActive     bool
	// MustChangePassword marks an initial credential (seed bootstrap or an
	// administrator-set temporary password). The HTTP layer restricts such
	// a session to changing the password until it is replaced.
	MustChangePassword bool
}

// Can is the one authorisation question the HTTP layer asks.
func (u User) Can(p Permission) bool {
	return u.IsActive && u.Role.Has(p)
}

// Student is the public identity. The W-code is what humans use; the ID is what
// the database uses, and the two never get confused in a payload.
type Student struct {
	ID          uuid.UUID
	WCode       string
	FirstNameEN string
	LastNameEN  string
	Nickname    string
	FullName    string
	School      string
	// Phone material at rest (SEC-002): keyed hashes for verification by
	// recomputation, encrypted copies for admin masking and bundle export
	// recovery. Plaintext phones are never stored.
	PhoneHash       string
	ParentPhoneHash string
	PhoneEnc        string
	ParentPhoneEnc  string
	AvatarURL       string
	IsActive        bool
	ExpiresAt       *time.Time
	Balance         int32
}

// DisplayName is the name a roster shows, falling back to the W-code so a row
// is never blank.
func (s Student) DisplayName() string {
	if s.FullName != "" {
		return s.FullName
	}
	return s.WCode
}

// BlockedAt reports whether the student's own account state refuses points
// and check-ins: terminated (inactive) or past its account expiry. It is the
// one expression of that fact, so the roster's stepper and the award write
// path cannot disagree.
func (s Student) BlockedAt(now time.Time) bool {
	return !s.IsActive || (s.ExpiresAt != nil && !s.ExpiresAt.After(now))
}

// CampaignKind is the point rule family.
type CampaignKind string

const (
	KindAttendance    CampaignKind = "attendance"
	KindEnrollment    CampaignKind = "enrollment"
	KindNormal        CampaignKind = "normal"
	KindSpecifyCourse CampaignKind = "specify_course"
)

// Valid reports whether a string is a known kind.
func (k CampaignKind) Valid() bool {
	switch k {
	case KindAttendance, KindEnrollment, KindNormal, KindSpecifyCourse:
		return true
	}
	return false
}

// Campaign is a point rule. A course's attendance campaign is also its class
// key, which is why a session carries the campaign id.
type Campaign struct {
	ID              int64        `json:"campaign_id"`
	Code            string       `json:"code,omitempty"`
	Name            string       `json:"name"`
	Kind            CampaignKind `json:"kind"`
	Points          int32        `json:"points"`
	LimitPerStudent *int32       `json:"limit_per_student,omitempty"` // nil means unlimited
	IsActive        bool         `json:"is_active"`
}

// AllowsAnotherAward reports whether the limit permits one more award for a
// student who already has `already` awards from this campaign.
func (c Campaign) AllowsAnotherAward(already int32) bool {
	if c.LimitPerStudent == nil {
		return true
	}
	return already < *c.LimitPerStudent
}

// Course is a class offering.
type Course struct {
	ID                       int64
	Name                     string
	Detail                   string
	ImageURL                 string
	TeacherID                *uuid.UUID
	TeacherName              string
	StartsOn                 time.Time
	EndsOn                   time.Time
	IsActive                 bool
	LimitParticipationPoints *int32 // nil means unlimited per class
	Enrolled                 int32
}

// CycleState is computed server-side so every client agrees, and no one
// recomputes it against a different clock.
type CycleState string

const (
	CycleInCycle  CycleState = "in_cycle"
	CycleUpcoming CycleState = "upcoming"
	CycleEnded    CycleState = "ended"
)

// StateAt reports where the course sits relative to a date.
func (c Course) StateAt(now time.Time) CycleState {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := time.Date(c.StartsOn.Year(), c.StartsOn.Month(), c.StartsOn.Day(), 0, 0, 0, 0, now.Location())
	end := time.Date(c.EndsOn.Year(), c.EndsOn.Month(), c.EndsOn.Day(), 0, 0, 0, 0, now.Location())

	switch {
	case day.Before(start):
		return CycleUpcoming
	case day.After(end):
		return CycleEnded
	default:
		return CycleInCycle
	}
}

// SessionStatus is the class meeting state.
type SessionStatus string

const (
	StatusScheduled SessionStatus = "scheduled"
	StatusLive      SessionStatus = "live"
	StatusClosed    SessionStatus = "closed"
	StatusCancelled SessionStatus = "cancelled"
)

// Session is one class meeting. It carries both the course and the attendance
// campaign, which removes the Warwick trap of passing the wrong id to an award.
type Session struct {
	ID                       int64
	CourseID                 int64
	CourseName               string
	CampaignID               int64
	Campaign                 Campaign
	Seq                      int16
	Name                     string
	StartsAt                 *time.Time
	EndsAt                   *time.Time
	Status                   SessionStatus
	Enrolled                 int32
	CheckedIn                int32
	LimitParticipationPoints *int32
}

// IsOpen reports whether the room accepts scans and awards.
func (s Session) IsOpen() bool { return s.Status == StatusLive }

// ClassAward is one manual class award the room offers to correct.
type ClassAward struct {
	EntryID   int64     `json:"entry_id"`
	Points    int32     `json:"points"`
	CreatedAt time.Time `json:"created_at"`
}

// RosterEntry is one row of the room.
//
// The query returns what happened (counts, check-in, student state);
// service.Eligibility turns that into CanAward through EvaluateAward, so the
// row and the award path ask one rule rather than two. CanAward is filled by
// the service, never by SQL.
type RosterEntry struct {
	CorrectableAwards   []ClassAward
	Student             Student
	CheckedIn           bool
	CheckedInAt         *time.Time
	Source              string
	ActorName           string
	AwardedThisSession  int32
	AwardedFromCampaign int32
	CanAward            bool
}

// LedgerOrigin is where a point movement came from. One ledger, four origins.
type LedgerOrigin string

const (
	OriginClass      LedgerOrigin = "class"
	OriginCampaign   LedgerOrigin = "campaign"
	OriginAdjustment LedgerOrigin = "adjustment"
	OriginRedemption LedgerOrigin = "redemption"
)

// LedgerEntry is one append-only movement.
//
// The wire names are snake_case and match the Warwick documents, so the ledger
// reads the same in the API, the export and a person's head.
type LedgerEntry struct {
	CorrectsMonth   string
	BalanceAfter    *int64
	ID              int64
	StudentID       uuid.UUID
	Points          int32
	Origin          LedgerOrigin
	CampaignID      *int64
	CampaignLimit   *int32
	CampaignName    string
	CourseID        *int64
	CourseName      string
	SessionID       *int64
	RewardID        *int64
	RedemptionID    *int64
	RewardName      string
	Description     string
	CorrectsEntryID *int64
	ActorID         *uuid.UUID
	ActorName       string
	CreatedAt       time.Time
}

// RedemptionStatus is the fulfilment state.
type RedemptionStatus string

const (
	RedemptionAwaiting  RedemptionStatus = "awaiting"
	RedemptionDelivered RedemptionStatus = "delivered"
	RedemptionRejected  RedemptionStatus = "rejected"
	RedemptionCancelled RedemptionStatus = "cancelled"
)

// CanDeliver reports whether a redemption may move to delivered.
func (s RedemptionStatus) CanDeliver() bool { return s == RedemptionAwaiting }

// CanReject reports whether a redemption may move to rejected.
func (s RedemptionStatus) CanReject() bool { return s == RedemptionAwaiting }

// CanCancel reports whether the student may still cancel it.
func (s RedemptionStatus) CanCancel() bool { return s == RedemptionAwaiting }

// RewardState is computed from the validity window and the active flag.
type RewardState string

const (
	RewardLive     RewardState = "live"
	RewardUpcoming RewardState = "upcoming"
	RewardEnded    RewardState = "ended"
	RewardInactive RewardState = "inactive"
)

// StateAt reports whether a reward can be redeemed right now.
func RewardStateAt(isActive bool, startsOn, endsOn, now time.Time) RewardState {
	if !isActive {
		return RewardInactive
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	start := time.Date(startsOn.Year(), startsOn.Month(), startsOn.Day(), 0, 0, 0, 0, now.Location())
	end := time.Date(endsOn.Year(), endsOn.Month(), endsOn.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case day.Before(start):
		return RewardUpcoming
	case day.After(end):
		return RewardEnded
	default:
		return RewardLive
	}
}
