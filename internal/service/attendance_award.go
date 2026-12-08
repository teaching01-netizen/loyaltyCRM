// The award: the single write path for class points, and its correction.
package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Award is the module the ledger is written through. Every path that gives
// points takes the balance lock here, so the limit is one rule rather than one
// per caller.
type Award struct{ deps }

// AwardedPoints is the points moment on the student surface.
type AwardedPoints struct {
	Awarded      int32
	Balance      int32
	CampaignName string
}

// forScan gives the class points when the campaign allows exactly one and
// the student has none yet.
func (a *Award) forScan(ctx context.Context, session domain.Session, studentID uuid.UUID) (*AwardedPoints, error) {
	if session.Campaign.Kind != domain.KindAttendance {
		return nil, nil
	}
	if session.Campaign.LimitPerStudent == nil || *session.Campaign.LimitPerStudent != 1 {
		return nil, nil
	}

	balance, err := a.award(ctx, session, studentID, session.Campaign.Points, nil, "Checked in")
	if err != nil {
		return nil, err
	}
	return &AwardedPoints{
		Awarded:      session.Campaign.Points,
		Balance:      balance,
		CampaignName: session.Campaign.Name,
	}, nil
}

// Class gives a student class points from the room, with the rules enforced
// under a row lock.
func (a *Award) Class(ctx context.Context, sessionID int64, studentID uuid.UUID, pts int32, actor domain.User) (int32, error) {
	session, err := a.session(ctx, sessionID)
	if err != nil {
		return 0, err
	}
	if !session.IsOpen() {
		return 0, errs.SessionClosed()
	}

	balance, err := a.award(ctx, session, studentID, pts, &actor.ID, "")
	if err != nil {
		return 0, err
	}

	a.hub.Publish(sessionID, "checkin", map[string]any{
		"student_id":     studentID,
		"points_awarded": pts,
		"awarded_by":     actor.FullName,
	})
	return balance, nil
}

// award is the single write path for class points. Everything the design's
// rules require happens in this one transaction:
//
//  1. resolve the session to its course and attendance campaign
//  2. lock the balance row so two teachers cannot both pass the limit
//  3. check the per-class cap and the per-campaign cap
//  4. append a signed ledger row
//  5. move the cached balance
func (a *Award) award(ctx context.Context, session domain.Session, studentID uuid.UUID, pts int32, actorID *uuid.UUID, description string) (int32, error) {
	var balance int32

	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		// The lock is the rule: two teachers read the same counts only after
		// one of them waits here.
		if _, err := a.attend.LockBalance(ctx, tx, studentID); err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("student")
			}
			return err
		}

		awardedThisSession, _, err := a.points.AwardsInSessionFor(ctx, tx, session.ID, studentID)
		if err != nil {
			return err
		}
		awardedFromCampaign, err := a.attend.AwardsFromCampaign(ctx, tx, session.CampaignID, studentID)
		if err != nil {
			return err
		}

		decision := domain.EvaluateAward(domain.AwardRequest{
			Session:                    session,
			StudentID:                  studentID.String(),
			Points:                     pts,
			AlreadyAwardedThisSession:  awardedThisSession,
			AlreadyAwardedFromCampaign: awardedFromCampaign,
			SessionIsOpen:              session.IsOpen(),
		})
		if !decision.Allowed {
			switch decision.Code {
			case "LIMIT_REACHED":
				return errs.LimitReached()
			case "ALREADY_AWARDED":
				return errs.AlreadyAwarded()
			case "SESSION_CLOSED":
				return errs.SessionClosed()
			default:
				return errs.Validation(decision.Detail)
			}
		}

		if description == "" {
			description = fmt.Sprintf("Class attendance: %s", session.Name)
		}

		campaignID := session.CampaignID
		courseID := session.CourseID
		sessionID := session.ID

		if _, err := a.points.AppendEntry(ctx, tx, domain.LedgerEntry{
			StudentID:   studentID,
			Points:      pts,
			Origin:      domain.OriginClass,
			CampaignID:  &campaignID,
			CourseID:    &courseID,
			SessionID:   &sessionID,
			Description: description,
			ActorID:     actorID,
		}); err != nil {
			return err
		}

		newBalance, err := a.points.AddToBalance(ctx, tx, studentID, pts)
		if err != nil {
			return err
		}
		balance = newBalance

		// The act and its record commit together, so an unaudited award cannot
		// exist. A nil actor is an import or a scan, and is recorded as null.
		return note(ctx, tx, actorID, ActAward, "student", studentID.String(), nil,
			map[string]any{
				"points": pts, "session_id": session.ID,
				"campaign_id": session.CampaignID, "balance": newBalance,
			})
	})

	if err != nil {
		return 0, errs.As(err)
	}
	return balance, nil
}

// Correct reverses a ledger entry. It appends a negative row pointing at the
// original; the database refuses any update or delete on the ledger.
func (a *Award) Correct(ctx context.Context, entryID int64, reason string, actor domain.User) (int32, error) {
	var balance int32

	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		original, err := a.points.EntryByID(ctx, tx, entryID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("award")
			}
			return err
		}
		if original.CorrectsEntryID != nil {
			return errs.Conflict("A correction cannot itself be corrected. Award again instead.")
		}

		// A second correction of the same row would double the reversal.
		var alreadyCorrected bool
		if err := tx.QueryRow(ctx,
			`select exists (select 1 from points_ledger where corrects_entry_id = $1)`,
			entryID).Scan(&alreadyCorrected); err != nil {
			return err
		}
		if alreadyCorrected {
			return errs.Conflict("This award was already corrected.")
		}

		if _, err := a.attend.LockBalance(ctx, tx, original.StudentID); err != nil {
			return err
		}

		delta := -original.Points
		correctsID := original.ID
		desc := "Correction: " + original.Description
		if reason != "" {
			desc = "Correction: " + reason
		}

		if _, err := a.points.AppendEntry(ctx, tx, domain.LedgerEntry{
			StudentID:       original.StudentID,
			Points:          delta,
			Origin:          original.Origin,
			CampaignID:      original.CampaignID,
			CampaignLimit:   original.CampaignLimit,
			CourseID:        original.CourseID,
			SessionID:       original.SessionID,
			RewardID:        original.RewardID,
			Description:     desc,
			CorrectsEntryID: &correctsID,
			ActorID:         &actor.ID,
		}); err != nil {
			return err
		}

		newBalance, err := a.points.AddToBalance(ctx, tx, original.StudentID, delta)
		if err != nil {
			return err
		}
		balance = newBalance

		return note(ctx, tx, &actor.ID, ActCorrect, "student", original.StudentID.String(),
			map[string]any{"entry_id": original.ID, "points": original.Points},
			map[string]any{"reversal": delta, "reason": desc, "balance": newBalance})
	})

	if err != nil {
		return 0, errs.As(err)
	}
	return balance, nil
}

// CampaignAward is one student's award from a campaign that is not tied to a
// class: the Give Points page. It takes the same balance lock as a class award,
// so the campaign limit is counted under the lock rather than raced.
func (a *Award) Campaign(ctx context.Context, campaignID int64, studentID uuid.UUID, actor domain.User) (int32, error) {
	var balance int32

	err := a.db.InTx(ctx, func(tx pgx.Tx) error {
		campaign, err := a.attend.CampaignByID(ctx, tx, campaignID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("campaign")
			}
			return err
		}
		if !campaign.IsActive {
			return errs.Conflict("That campaign is not active.")
		}
		if campaign.Kind == domain.KindAttendance {
			return errs.Conflict("An attendance campaign awards through a class, not directly.")
		}

		if _, err := a.attend.LockBalance(ctx, tx, studentID); err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("student")
			}
			return err
		}

		already, err := a.attend.AwardsFromCampaign(ctx, tx, campaignID, studentID)
		if err != nil {
			return err
		}

		// The points are the campaign's, so a caller cannot name an amount.
		pts := campaign.Points

		decision := domain.EvaluateCampaignAward(campaign, already, pts)
		if !decision.Allowed {
			switch decision.Code {
			case "ALREADY_AWARDED":
				return errs.AlreadyAwarded()
			default:
				return errs.Validation(decision.Detail)
			}
		}

		if _, err := a.points.AppendEntry(ctx, tx, domain.LedgerEntry{
			StudentID:     studentID,
			Points:        pts,
			Origin:        domain.OriginCampaign,
			CampaignID:    &campaignID,
			CampaignLimit: campaign.LimitPerStudent,
			Description:   "Campaign: " + campaign.Name,
			ActorID:       &actor.ID,
		}); err != nil {
			return err
		}

		newBalance, err := a.points.AddToBalance(ctx, tx, studentID, pts)
		if err != nil {
			return err
		}
		balance = newBalance

		return note(ctx, tx, &actor.ID, ActCampaignAward, "student", studentID.String(), nil,
			map[string]any{"campaign_id": campaignID, "points": pts, "balance": newBalance})
	})
	if err != nil {
		return 0, errs.As(err)
	}
	return balance, nil
}
