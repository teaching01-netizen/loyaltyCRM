package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// AwardRequest is what the points rules are checked against. It exists so the
// rules can be tested with no database: the Eligibility module fills the
// counts, the rules judge them. Openness is derived from Session.Status —
// there is no separate flag for a caller to disagree with.
type AwardRequest struct {
	Session                    Session
	StudentID                  string
	Points                     int32
	AlreadyAwardedThisSession  int32
	AlreadyAwardedFromCampaign int32
	// Manual marks a teacher's deliberate award from the roster (the +
	// stepper), live or after the class ended. The scan door never sets
	// it, so a scan can never award into a closed class, and the campaign
	// limit that bounds the automatic award does not bind the manual one;
	// the per-class participation cap still does.
	Manual bool
	// CheckedIn reports whether the student holds a check-in in this
	// Session. A closed class awards only to students who attended it,
	// on every surface (glossary: Eligibility is one rule).
	CheckedIn bool
	// AccountBlocked reports whether the student's own record refuses
	// points (terminated or expired, see Student.BlockedAt). Every award
	// door refuses a blocked student, and the roster says so too.
	AccountBlocked bool
}

// AwardDecision is either an error code or an acceptance.
type AwardDecision struct {
	Allowed bool
	Code    string // LIMIT_REACHED, ALREADY_AWARDED, SESSION_CLOSED, VALIDATION
	Detail  string
}

// MaxAwardPoints bounds a single manual award. A teacher typing 5000 into a
// stepper is a mistake, and the design's stepper never goes past 100.
const MaxAwardPoints = 1000

// MaxPointsLimit caps a cumulative limit (a campaign's per-student award
// count, a course's per-class participation points). It is deliberately
// NOT MaxAwardPoints: that bounds ONE award, while these limits sum many
// awards of at most MaxAwardPoints each, so a course totalling more than
// 1000 participation points is legitimate. 100000 is far above any real
// course yet far below int32 overflow, so a pasted 2147483647 is refused
// as the mistake it is instead of being stored as an unreachable cap.
const MaxPointsLimit = 100000

// EligibilityRequest is what "may this student be given more points from this
// class?" needs. It names no amount, because the roster asks the question
// before anybody has typed one.
type EligibilityRequest struct {
	Session                    Session
	AlreadyAwardedThisSession  int32
	AlreadyAwardedFromCampaign int32
	CheckedIn                  bool
	AccountBlocked             bool
}

// closedDetail is the sentence a closed class gives. Both entry points use it,
// because a teacher reading the room and a teacher reading the refusal should
// be told the same thing.
const closedDetail = "This class is closed. Reopen it to award points."

// AwardEligibility answers the two caps for one more point. The roster row and
// the award path both call it, so the stepper and the refusal cannot disagree:
// an enabled stepper is an award that will be accepted.
func AwardEligibility(req EligibilityRequest) AwardDecision {
	if !req.Session.IsOpen() {
		return AwardDecision{Code: "SESSION_CLOSED", Detail: closedDetail}
	}
	if req.AccountBlocked {
		return AwardDecision{Code: "NOT_ENROLLED", Detail: blockedDetail}
	}
	return withinCaps(req.Session, req.AlreadyAwardedThisSession,
		req.AlreadyAwardedFromCampaign, 1)
}

// EvaluateAward applies the point rules in the order the design documents them.
// This is the single place the rules live; AwardEligibility is the same caps
// asked without an amount, and a test asserts the two agree.
func EvaluateAward(req AwardRequest) AwardDecision {
	if !req.Session.IsOpen() && !(req.Manual && req.Session.Status == StatusClosed) {
		return AwardDecision{Code: "SESSION_CLOSED", Detail: closedDetail}
	}
	if req.AccountBlocked {
		return AwardDecision{Code: "NOT_ENROLLED", Detail: blockedDetail}
	}
	if req.Points <= 0 {
		return AwardDecision{Code: "VALIDATION", Detail: "Points must be greater than zero."}
	}
	if req.Points > MaxAwardPoints {
		return AwardDecision{Code: "VALIDATION", Detail: fmt.Sprintf("Points must be %d or fewer.", MaxAwardPoints)}
	}
	// The manual door answers to the per-class participation cap alone.
	if req.Manual {
		// After the class ends, only students who were checked in can be
		// awarded: attendance is what the kept roster is awarding for.
		if req.Session.Status == StatusClosed && !req.CheckedIn {
			return AwardDecision{Code: "NOT_CHECKED_IN", Detail: notCheckedInDetail}
		}
		return withinClassCap(req.Session, req.AlreadyAwardedThisSession, req.Points)
	}
	return withinCaps(req.Session, req.AlreadyAwardedThisSession,
		req.AlreadyAwardedFromCampaign, req.Points)
}

const (
	blockedDetail      = "This student is not active or their account has expired."
	notCheckedInDetail = "Only students who checked in can be awarded after this class is closed."
)

// withinClassCap is the per-class participation cap: the most points this
// class may give one student, however they were earned.
func withinClassCap(session Session, alreadyThisSession, points int32) AwardDecision {
	if limit := session.LimitParticipationPoints; limit != nil {
		if alreadyThisSession+points > *limit {
			return AwardDecision{Code: "LIMIT_REACHED", Detail: "Limit reached for this class."}
		}
	}
	return AwardDecision{Allowed: true}
}

// withinCaps is the automatic (scan) door's rule: the per-class participation
// cap first, then the per-campaign limit.
func withinCaps(session Session, alreadyThisSession, alreadyFromCampaign, points int32) AwardDecision {
	if d := withinClassCap(session, alreadyThisSession, points); !d.Allowed {
		return d
	}
	if !session.Campaign.AllowsAnotherAward(alreadyFromCampaign) {
		return AwardDecision{Code: "ALREADY_AWARDED", Detail: "This student already has these points."}
	}
	return AwardDecision{Allowed: true}
}

// wCodePattern is the one W-code shape in Go. The SQL in
// store/migrationdiff.go mirrors it; keep the two in sync.
var wCodePattern = regexp.MustCompile("^W[0-9]{6}$")

// ValidWCode reports whether a string is a well-formed student number.
func ValidWCode(s string) bool {
	return wCodePattern.MatchString(s)
}

// NormalizeWCode trims and upper-cases, so a scan or a paste of "w240567" is
// accepted without a second attempt.
func NormalizeWCode(s string) string {
	return strings.ToUpper(strings.TrimSpace(s))
}

// MonthRange returns the half-open instant range for a calendar month in a
// location. The ledger query takes two instants so the boundary is the same for
// every client.
func MonthRange(year int, month time.Month, loc *time.Location) (time.Time, time.Time) {
	start := time.Date(year, month, 1, 0, 0, 0, 0, loc)
	return start, start.AddDate(0, 1, 0)
}

// RecentMonths returns the current month and the five before it, as YYYY-MM
// strings, which is the segmented control the ledger shows.
func RecentMonths(now time.Time, count int) []string {
	if count <= 0 {
		return []string{}
	}
	// Anchor on the first of the current month (in the caller's location)
	// before subtracting: AddDate from e.g. 31 Mar normalised Feb 31 to 3 Mar.
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	out := make([]string, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, first.AddDate(0, -i, 0).Format("2006-01"))
	}
	return out
}

// ParseMonth accepts YYYY-MM and reports whether it is well formed.
func ParseMonth(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// EvaluateCampaignAward applies the rules to an award from a campaign that is
// not tied to a class. The campaign's own limit is the only cap here: a
// per-class participation cap does not exist outside a class.
func EvaluateCampaignAward(c Campaign, alreadyFromCampaign int32, points int32) AwardDecision {
	if points <= 0 {
		return AwardDecision{Code: "VALIDATION", Detail: "Points must be greater than zero."}
	}
	if points > MaxAwardPoints {
		return AwardDecision{Code: "VALIDATION", Detail: fmt.Sprintf("Points must be %d or fewer.", MaxAwardPoints)}
	}
	if !c.AllowsAnotherAward(alreadyFromCampaign) {
		return AwardDecision{Code: "ALREADY_AWARDED", Detail: "This student already has these points."}
	}
	return AwardDecision{Allowed: true}
}

// ---------------------------------------------------------------------------
// Admin-record validation. Pure checks beside the points rules: each returns
// the field and the sentence for the form, and the service maps that onto
// its error type so the wire copy and codes stay in one place. Domain
// imports nothing of ours, so these take primitives, not store inputs.
// ---------------------------------------------------------------------------

// ValidationError is one refused field: which input, and what to do about it.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }

// ValidateCourse checks a course create or edit.
func ValidateCourse(name string, startsOn, endsOn time.Time, classCount int, attendanceCampaign *int64, limitPoints *int32) *ValidationError {
	if len(strings.TrimSpace(name)) < 3 {
		return &ValidationError{Field: "name", Message: "Give the course a name."}
	}
	if endsOn.Before(startsOn) {
		return &ValidationError{Field: "ends_on", Message: "The end date is before the start date."}
	}
	if classCount < 0 || classCount > 100 {
		return &ValidationError{Field: "class_count", Message: "Choose between 0 and 100 classes."}
	}
	if classCount > 0 && attendanceCampaign == nil {
		return &ValidationError{Field: "attendance_campaign_id", Message: "Choose an attendance campaign before generating classes."}
	}
	if limitPoints != nil && (*limitPoints <= 0 || *limitPoints > MaxPointsLimit) {
		return &ValidationError{Field: "limit_participation_points", Message: "A limit is a positive number, or blank for unlimited."}
	}
	return nil
}

// ValidateCampaign checks a point rule.
func ValidateCampaign(name string, kind CampaignKind, points int32, limitPerStudent *int32) *ValidationError {
	if len(strings.TrimSpace(name)) < 3 {
		return &ValidationError{Field: "name", Message: "Give the campaign a name."}
	}
	if !kind.Valid() {
		return &ValidationError{Field: "kind", Message: "Choose one of the four campaign kinds."}
	}
	if points <= 0 {
		return &ValidationError{Field: "points", Message: "Points are a positive number."}
	}
	if points > MaxAwardPoints {
		return &ValidationError{Field: "points", Message: "That is more than one award allows."}
	}
	if limitPerStudent != nil && (*limitPerStudent <= 0 || *limitPerStudent > MaxPointsLimit) {
		return &ValidationError{Field: "limit_per_student", Message: "A limit is a positive number, or blank for unlimited."}
	}
	return nil
}

// phoneDigitCount counts the digits a person typed, ignoring the spaces and
// dashes the service strips before storing.
func phoneDigitCount(s string) int {
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n++
		}
	}
	return n
}

// ValidateStudent checks a student record. The W-code is normalised before
// the shape check, so "w240567" is accepted as before.
func ValidateStudent(wcode, firstNameEN, lastNameEN, phone, parentPhone string) *ValidationError {
	if !ValidWCode(NormalizeWCode(wcode)) {
		return &ValidationError{Field: "wcode", Message: "A W-code is W and six digits, like W240567."}
	}
	if strings.TrimSpace(firstNameEN) == "" {
		return &ValidationError{Field: "first_name_en", Message: "Add the first name."}
	}
	if strings.TrimSpace(lastNameEN) == "" {
		return &ValidationError{Field: "last_name_en", Message: "Add the last name."}
	}
	if d := phoneDigitCount(phone); d != 0 && d != 10 {
		return &ValidationError{Field: "phone", Message: "A phone number is ten digits."}
	}
	if d := phoneDigitCount(parentPhone); d != 0 && d != 10 {
		return &ValidationError{Field: "parent_phone", Message: "A phone number is ten digits."}
	}
	return nil
}

// ValidateReward checks a catalogue entry.
func ValidateReward(name string, points int32, startsOn, endsOn time.Time) *ValidationError {
	if len(strings.TrimSpace(name)) < 3 {
		return &ValidationError{Field: "name", Message: "Give the reward a name."}
	}
	if points <= 0 {
		return &ValidationError{Field: "points", Message: "A reward costs a positive number of points."}
	}
	if endsOn.Before(startsOn) {
		return &ValidationError{Field: "ends_on", Message: "The end date is before the start date."}
	}
	return nil
}

// ValidatePermissions checks a permission list against the fixed ten and
// de-duplicates it. An unknown flag is refused rather than stored, because a
// typo would silently grant nothing.
func ValidatePermissions(permissions []Permission) ([]string, map[Permission]bool, *ValidationError) {
	known := make(map[Permission]bool, len(AllPermissions))
	for _, p := range AllPermissions {
		known[p] = true
	}
	seen := make(map[Permission]bool, len(permissions))
	flags := make([]string, 0, len(permissions))
	for _, p := range permissions {
		if !known[p] {
			return nil, nil, &ValidationError{Field: "permissions", Message: "That permission does not exist."}
		}
		if seen[p] {
			continue
		}
		seen[p] = true
		flags = append(flags, string(p))
	}
	return flags, seen, nil
}
