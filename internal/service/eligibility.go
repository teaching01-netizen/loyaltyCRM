package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/store"
)

// Eligibility is the one module that answers "may this Student be awarded
// points, and for how much room?" for both the roster read path and the award
// write path. It owns the two counts behind the caps and delegates the caps
// themselves to the pure domain rules, so the stepper the room draws and the
// refusal the award returns are the same answer computed by the same module.
//
// Two questions, deliberately different scopes:
//
//   - Class award: the Campaign limit counts awards within this one Session
//     (class). A course's classes share one attendance Campaign in this
//     design, so scoping by session keeps "limit 1" meaning once per class —
//     the meaning the source system had when every class carried its own
//     campaign. The per-class participation cap bounds the total points.
//   - Campaign award (Give Points): the Campaign limit counts across every
//     Session carrying the Campaign, because no class is in front of the
//     teacher.
//
// Correction rows never reduce either count: both count queries filter
// corrects_entry_id is null, so a corrected award still counts toward the
// caps even though Balance was reversed. Correction reverses points; it does
// not reopen eligibility.
type Eligibility struct {
	points eligibilityPoints
	attend eligibilityAttendance
}

// Consumer interfaces for Eligibility: exactly the count queries it calls.
type eligibilityPoints interface {
	AwardsInSessionFor(ctx context.Context, q store.Querier, sessionID int64, studentID uuid.UUID) (int32, int32, error)
}

type eligibilityAttendance interface {
	AwardsFromCampaign(ctx context.Context, q store.Querier, campaignID int64, studentID uuid.UUID) (int32, error)
	AwardsFromCampaignInSession(ctx context.Context, q store.Querier, campaignID, sessionID int64, studentID uuid.UUID) (int32, error)
}

// NewEligibility wires the module over injected repositories.
func NewEligibility(points eligibilityPoints, attend eligibilityAttendance) *Eligibility {
	return &Eligibility{
		points: points,
		attend: attend,
	}
}

// CountsForClassAward returns the two counts a class-award decision needs:
// class-origin points already awarded to the Student in this Session, and
// Campaign awards to the Student within this Session. The caller passes the
// Session it already loaded (the award path re-reads it inside the
// transaction, under the Balance lock); q is that transaction on the write
// path and the pool on read paths that need fresh counts.
func (e *Eligibility) CountsForClassAward(ctx context.Context, q store.Querier, session domain.Session, studentID uuid.UUID) (thisSessionPoints int32, fromCampaignInSession int32, err error) {
	thisSessionPoints, _, err = e.points.AwardsInSessionFor(ctx, q, session.ID, studentID)
	if err != nil {
		return 0, 0, err
	}
	fromCampaignInSession, err = e.attend.AwardsFromCampaignInSession(ctx, q, session.CampaignID, session.ID, studentID)
	if err != nil {
		return 0, 0, err
	}
	return thisSessionPoints, fromCampaignInSession, nil
}

// DecideClassAward judges one class award of points against the caps, using
// counts from CountsForClassAward (or the roster row's equivalent counts on
// the read path). Session openness is derived from the Session itself; there
// is no separate flag for a caller to disagree with. accountBlocked is the
// student's own allowed-in fact (terminated or expired), read inside the same
// transaction that writes. Passing points == 1 asks the count-only question
// the roster asks ("one more point?").
func (e *Eligibility) DecideClassAward(session domain.Session, thisSessionPoints int32, fromCampaignInSession int32, points int32, accountBlocked bool) domain.AwardDecision {
	return domain.EvaluateAward(domain.AwardRequest{
		Session:                    session,
		Points:                     points,
		AlreadyAwardedThisSession:  thisSessionPoints,
		AlreadyAwardedFromCampaign: fromCampaignInSession,
		AccountBlocked:             accountBlocked,
	})
}

// DecideManualClassAward judges a teacher's manual award from the roster:
// the + stepper during the class, or participation points given from the
// kept roster after it ended (closed). Two differences from the scan door:
// a closed class may still be awarded, and the campaign limit does not
// bind — it bounds the automatic award a scan earns, while the manual
// award answers to the per-class participation cap alone. After the class
// is closed, only a student who checked in may be awarded, and the roster
// and this write path both pass that fact to the same rule.
func (e *Eligibility) DecideManualClassAward(session domain.Session, thisSessionPoints int32, fromCampaignInSession int32, points int32, checkedIn, accountBlocked bool) domain.AwardDecision {
	return domain.EvaluateAward(domain.AwardRequest{
		Session:                    session,
		Points:                     points,
		AlreadyAwardedThisSession:  thisSessionPoints,
		AlreadyAwardedFromCampaign: fromCampaignInSession,
		Manual:                     true,
		CheckedIn:                  checkedIn,
		AccountBlocked:             accountBlocked,
	})
}

// CountForCampaignAward counts a Student's awards from a Campaign across
// every Session carrying it — the global scope, for campaign awards that are
// not tied to a class.
func (e *Eligibility) CountForCampaignAward(ctx context.Context, q store.Querier, campaignID int64, studentID uuid.UUID) (int32, error) {
	return e.attend.AwardsFromCampaign(ctx, q, campaignID, studentID)
}

// DecideCampaignAward judges a campaign award against the Campaign's own
// limit. The amount is always the campaign's, never the caller's.
func (e *Eligibility) DecideCampaignAward(campaign domain.Campaign, alreadyFromCampaign int32) domain.AwardDecision {
	return domain.EvaluateCampaignAward(campaign, alreadyFromCampaign, campaign.Points)
}
