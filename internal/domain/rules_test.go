package domain

import (
	"testing"
	"time"
)

func int32ptr(v int32) *int32 { return &v }

func timeUTC(t *testing.T) *time.Location {
	t.Helper()
	return time.UTC
}

func date(y int, m time.Month, d int, loc *time.Location) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

func openSession(limit *int32, campaign Campaign) Session {
	return Session{
		ID: 42, CourseID: 2310, CampaignID: campaign.ID,
		Status: StatusLive, Campaign: campaign,
		LimitParticipationPoints: limit,
	}
}

func closedSession(limit *int32, campaign Campaign) Session {
	s := openSession(limit, campaign)
	s.Status = StatusClosed
	return s
}

func scheduledSession(limit *int32, campaign Campaign) Session {
	s := openSession(limit, campaign)
	s.Status = StatusScheduled
	return s
}

func TestEvaluateAward(t *testing.T) {
	once := Campaign{ID: 67, Name: "Class Attendance 3", Kind: KindAttendance, Points: 10, LimitPerStudent: int32ptr(1)}
	unlimited := Campaign{ID: 68, Name: "Bonus", Kind: KindNormal, Points: 20}

	tests := []struct {
		name     string
		req      AwardRequest
		wantOK   bool
		wantCode string
	}{
		{
			name:   "first award in an open class",
			req:    AwardRequest{Session: openSession(nil, once), Points: 10},
			wantOK: true,
		},
		{
			name:     "class closed",
			req:      AwardRequest{Session: closedSession(nil, once), Points: 10},
			wantCode: "SESSION_CLOSED",
		},
		{
			name:   "manual award after close, within caps",
			req:    AwardRequest{Session: closedSession(nil, once), Points: 10, Manual: true},
			wantOK: true,
		},
		{
			name:   "manual award ignores the campaign limit",
			req:    AwardRequest{Session: closedSession(nil, once), Points: 10, Manual: true, AlreadyAwardedFromCampaign: 1},
			wantOK: true,
		},
		{
			name:   "live manual award ignores the campaign limit",
			req:    AwardRequest{Session: openSession(nil, once), Points: 10, Manual: true, AlreadyAwardedFromCampaign: 1},
			wantOK: true,
		},
		{
			name:     "manual award past the class cap",
			req:      AwardRequest{Session: closedSession(int32ptr(10), once), Points: 10, Manual: true, AlreadyAwardedThisSession: 10},
			wantCode: "LIMIT_REACHED",
		},
		{
			name:     "manual award before the class has run",
			req:      AwardRequest{Session: scheduledSession(nil, once), Points: 10, Manual: true},
			wantCode: "SESSION_CLOSED",
		},
		{
			name:     "manual award on a cancelled class",
			req:      AwardRequest{Session: Session{ID: 42, CourseID: 2310, CampaignID: once.ID, Status: StatusCancelled, Campaign: once}, Points: 10, Manual: true},
			wantCode: "SESSION_CLOSED",
		},
		{
			name:     "zero points",
			req:      AwardRequest{Session: openSession(nil, once), Points: 0},
			wantCode: "VALIDATION",
		},
		{
			name:     "over the single award ceiling",
			req:      AwardRequest{Session: openSession(nil, once), Points: MaxAwardPoints + 1},
			wantCode: "VALIDATION",
		},
		{
			name:     "campaign limit of one already used",
			req:      AwardRequest{Session: openSession(nil, once), Points: 10, AlreadyAwardedFromCampaign: 1},
			wantCode: "ALREADY_AWARDED",
		},
		{
			name:   "campaign with no limit, already awarded twice",
			req:    AwardRequest{Session: openSession(nil, unlimited), Points: 20, AlreadyAwardedFromCampaign: 2},
			wantOK: true,
		},
		{
			name:     "per-class cap would be exceeded",
			req:      AwardRequest{Session: openSession(int32ptr(10), unlimited), Points: 10, AlreadyAwardedThisSession: 5},
			wantCode: "LIMIT_REACHED",
		},
		{
			name:   "per-class cap reached exactly",
			req:    AwardRequest{Session: openSession(int32ptr(10), unlimited), Points: 10, AlreadyAwardedThisSession: 0},
			wantOK: true,
		},
		{
			name:     "per-class cap exceeded by one",
			req:      AwardRequest{Session: openSession(int32ptr(20), unlimited), Points: 15, AlreadyAwardedThisSession: 10},
			wantCode: "LIMIT_REACHED",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := EvaluateAward(tc.req)
			if got.Allowed != tc.wantOK {
				t.Fatalf("Allowed = %v, want %v (code %q)", got.Allowed, tc.wantOK, got.Code)
			}
			if tc.wantCode != "" && got.Code != tc.wantCode {
				t.Fatalf("Code = %q, want %q", got.Code, tc.wantCode)
			}
		})
	}
}

func TestCampaignAllowsAnotherAward(t *testing.T) {
	unlimited := Campaign{Points: 10}
	if !unlimited.AllowsAnotherAward(99) {
		t.Fatal("nil limit must mean unlimited")
	}
	two := Campaign{Points: 10, LimitPerStudent: int32ptr(2)}
	if !two.AllowsAnotherAward(1) {
		t.Fatal("limit 2 must allow a second award")
	}
	if two.AllowsAnotherAward(2) {
		t.Fatal("limit 2 must refuse a third award")
	}
}

func TestValidWCode(t *testing.T) {
	valid := []string{"W240567", "W000001", "W999999"}
	for _, s := range valid {
		if !ValidWCode(s) {
			t.Fatalf("%q should be valid", s)
		}
	}
	invalid := []string{"w240567", "W24056", "W2405678", "W24056A", "", "240567", "W 24056"}
	for _, s := range invalid {
		if ValidWCode(s) {
			t.Fatalf("%q should be invalid", s)
		}
	}
	if got := NormalizeWCode("  w240567 "); got != "W240567" {
		t.Fatalf("NormalizeWCode = %q", got)
	}
}

func TestCourseStateAt(t *testing.T) {
	loc := timeUTC(t)
	course := Course{
		StartsOn: date(2026, 10, 30, loc),
		EndsOn:   date(2026, 12, 5, loc),
	}
	if got := course.StateAt(date(2026, 11, 15, loc)); got != CycleInCycle {
		t.Fatalf("mid cycle = %q", got)
	}
	if got := course.StateAt(date(2026, 10, 29, loc)); got != CycleUpcoming {
		t.Fatalf("before = %q", got)
	}
	if got := course.StateAt(date(2026, 12, 6, loc)); got != CycleEnded {
		t.Fatalf("after = %q", got)
	}
	// Both boundary days count as in cycle.
	if got := course.StateAt(date(2026, 10, 30, loc)); got != CycleInCycle {
		t.Fatalf("start day = %q", got)
	}
	if got := course.StateAt(date(2026, 12, 5, loc)); got != CycleInCycle {
		t.Fatalf("end day = %q", got)
	}
}

func TestRecentMonths(t *testing.T) {
	loc := timeUTC(t)
	got := RecentMonths(date(2026, 1, 15, loc), 6)
	want := []string{"2026-01", "2025-12", "2025-11", "2025-10", "2025-09", "2025-08"}
	if len(got) != len(want) {
		t.Fatalf("len = %d", len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("index %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestRewardStateAt(t *testing.T) {
	loc := timeUTC(t)
	start, end := date(2026, 1, 1, loc), date(2026, 12, 31, loc)

	if got := RewardStateAt(true, start, end, date(2026, 6, 1, loc)); got != RewardLive {
		t.Fatalf("live = %q", got)
	}
	if got := RewardStateAt(false, start, end, date(2026, 6, 1, loc)); got != RewardInactive {
		t.Fatalf("inactive = %q", got)
	}
	if got := RewardStateAt(true, start, end, date(2025, 12, 1, loc)); got != RewardUpcoming {
		t.Fatalf("upcoming = %q", got)
	}
	if got := RewardStateAt(true, start, end, date(2027, 1, 1, loc)); got != RewardEnded {
		t.Fatalf("ended = %q", got)
	}
}

// The roster row and the award path ask one rule twice: the row asks "may this
// student be given one more point?", the award asks it with an amount. They must
// answer the same, or the room shows a stepper whose award is refused.
func TestAwardEligibilityAgreesWithEvaluate(t *testing.T) {
	limitOne := int32(1)
	limitFive := int32(5)

	cases := []struct {
		name       string
		session    Session
		thisClass  int32
		campaigned int32
	}{
		{"fresh", Session{Status: StatusLive, Campaign: Campaign{}}, 0, 0},
		{"campaign limit reached", Session{Status: StatusLive, Campaign: Campaign{LimitPerStudent: &limitOne}}, 0, 1},
		{"campaign limit spare", Session{Status: StatusLive, Campaign: Campaign{LimitPerStudent: &limitFive}}, 0, 1},
		{"class cap reached", Session{Status: StatusLive, LimitParticipationPoints: &limitFive}, 5, 0},
		{"class cap spare", Session{Status: StatusLive, LimitParticipationPoints: &limitFive}, 4, 0},
		{"closed", Session{Campaign: Campaign{}}, 0, 0},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			row := AwardEligibility(EligibilityRequest{
				Session:                    c.session,
				AlreadyAwardedThisSession:  c.thisClass,
				AlreadyAwardedFromCampaign: c.campaigned,
			})
			award := EvaluateAward(AwardRequest{
				Session:                    c.session,
				Points:                     1,
				AlreadyAwardedThisSession:  c.thisClass,
				AlreadyAwardedFromCampaign: c.campaigned,
			})
			if row.Allowed != award.Allowed || row.Code != award.Code {
				t.Fatalf("row says %+v, award says %+v", row, award)
			}
		})
	}

	// The case the roster query used to get wrong: the campaign limit is one,
	// the student has it, and the row said "award me" anyway.
	reached := AwardEligibility(EligibilityRequest{
		Session:                    Session{Status: StatusLive, Campaign: Campaign{LimitPerStudent: &limitOne}},
		AlreadyAwardedFromCampaign: 1,
	})
	if reached.Allowed || reached.Code != "ALREADY_AWARDED" {
		t.Fatalf("a student at the campaign limit is not eligible, got %+v", reached)
	}
}
