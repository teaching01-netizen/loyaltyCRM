package domain

import (
	"fmt"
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

// EligibilityRequest is what "may this student be given more points from this
// class?" needs. It names no amount, because the roster asks the question
// before anybody has typed one.
type EligibilityRequest struct {
	Session                    Session
	AlreadyAwardedThisSession  int32
	AlreadyAwardedFromCampaign int32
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
	return withinCaps(req.Session, req.AlreadyAwardedThisSession,
		req.AlreadyAwardedFromCampaign, 1)
}

// EvaluateAward applies the point rules in the order the design documents them.
// This is the single place the rules live; AwardEligibility is the same caps
// asked without an amount, and a test asserts the two agree.
func EvaluateAward(req AwardRequest) AwardDecision {
	if !req.Session.IsOpen() {
		return AwardDecision{Code: "SESSION_CLOSED", Detail: closedDetail}
	}
	if req.Points <= 0 {
		return AwardDecision{Code: "VALIDATION", Detail: "Points must be greater than zero."}
	}
	if req.Points > MaxAwardPoints {
		return AwardDecision{Code: "VALIDATION", Detail: fmt.Sprintf("Points must be %d or fewer.", MaxAwardPoints)}
	}
	return withinCaps(req.Session, req.AlreadyAwardedThisSession,
		req.AlreadyAwardedFromCampaign, req.Points)
}

// withinCaps is the per-class participation cap and the per-campaign cap, in
// that order: the class first, because it is the one a teacher set on the
// course in front of them.
func withinCaps(session Session, alreadyThisSession, alreadyFromCampaign, points int32) AwardDecision {
	if limit := session.LimitParticipationPoints; limit != nil {
		if alreadyThisSession+points > *limit {
			return AwardDecision{Code: "LIMIT_REACHED", Detail: "Limit reached for this class."}
		}
	}
	if !session.Campaign.AllowsAnotherAward(alreadyFromCampaign) {
		return AwardDecision{Code: "ALREADY_AWARDED", Detail: "This student already has these points."}
	}
	return AwardDecision{Allowed: true}
}

// ValidWCode reports whether a string is a well-formed student number.
func ValidWCode(s string) bool {
	if len(s) != 7 || s[0] != 'W' {
		return false
	}
	for _, r := range s[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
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
	out := make([]string, 0, count)
	for i := 0; i < count; i++ {
		out = append(out, now.AddDate(0, -i, 0).Format("2006-01"))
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
