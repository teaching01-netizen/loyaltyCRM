package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Rewards is the catalogue and the redemption queue.
// rewardsRepo is the consumer interface for Rewards: exactly the reward
// repository methods it calls, copied from the store repository.
type rewardsRepo interface {
	List(ctx context.Context, q string, limit int) ([]store.Reward, error)
	Queue(ctx context.Context, f store.RedemptionFilter) ([]store.RedemptionRow, error)
	RedemptionByID(ctx context.Context, q store.Querier, id int64) (store.RedemptionRow, error)
	SetRedemptionStatus(ctx context.Context, q store.Querier, id int64, status domain.RedemptionStatus, reason string, actorID *uuid.UUID) error
}

// rewardsAuditer is the Rewards module's transaction seam: audited
// transactions plus pool reads outside one. *store.Store satisfies it.
type rewardsAuditer interface {
	store.Querier
	Audited(ctx context.Context, fn func(q store.Querier) (*store.AuditSpec, error)) error
}

type Rewards struct {
	rewards rewardsRepo
	db      rewardsAuditer
	ledger  *Ledger
	now     func() time.Time
}

// NewRewards wires the rewards service over an injected repository.
func NewRewards(tx rewardsAuditer, rewards rewardsRepo, ledger *Ledger) *Rewards {
	return &Rewards{
		rewards: rewards,
		db:      tx,
		ledger:  ledger,
		now:     time.Now,
	}
}

// RewardView adds the state the client would otherwise compute against its own
// clock, which is how two people see different things about one reward. The
// service owns this shape; the store row it maps from stays in the store.
type RewardView struct {
	ID          int64
	Name        string
	Description string
	ImageURL    string
	Points      int32
	StartsOn    time.Time
	EndsOn      time.Time
	IsActive    bool
	Ordering    int32
	Redeemed    int32
	State       domain.RewardState
}

// List returns the catalogue.
func (r *Rewards) List(ctx context.Context, query string, limit int) ([]RewardView, error) {
	rows, err := r.rewards.List(ctx, query, limit)
	if err != nil {
		return nil, errs.Internal(err)
	}

	now := r.now()
	out := make([]RewardView, 0, len(rows))
	for _, rw := range rows {
		out = append(out, RewardView{
			ID: rw.ID, Name: rw.Name, Description: rw.Description, ImageURL: rw.ImageURL,
			Points: rw.Points, StartsOn: rw.StartsOn, EndsOn: rw.EndsOn, IsActive: rw.IsActive,
			Ordering: rw.Ordering, Redeemed: rw.Redeemed,
			State: domain.RewardStateAt(rw.IsActive, rw.StartsOn, rw.EndsOn, now),
		})
	}
	return out, nil
}

// Queue returns redemptions, oldest first.
type QueueFilter struct {
	Status   string
	RewardID *int64
	Query    string
	From     *time.Time
	To       *time.Time
	AfterID  *int64
	Limit    int
}

// QueueRow is a redemption with its age, which the design shows in the row
// rather than in a tooltip. The service owns this shape; the store row it
// maps from stays in the store.
type QueueRow struct {
	ID         int64
	StudentID  uuid.UUID
	WCode      string
	FullName   string
	RewardID   int64
	RewardName string
	Points     int32
	Status     domain.RedemptionStatus
	Reason     string
	CreatedAt  time.Time
	ResolvedAt *time.Time
	ResolvedBy string
	AgeHours   float64
}

// Queue returns the fulfilment queue.
func (r *Rewards) Queue(ctx context.Context, f QueueFilter) ([]QueueRow, error) {
	if f.From != nil && f.To != nil && !f.To.After(*f.From) {
		return nil, errs.FieldValidation("to", "The end of the range is before its start.")
	}
	filter := store.RedemptionFilter{
		RewardID: f.RewardID,
		Query:    f.Query,
		From:     f.From,
		To:       f.To,
		AfterID:  f.AfterID,
		Limit:    f.Limit,
	}
	if f.Status != "" {
		status := domain.RedemptionStatus(f.Status)
		switch status {
		case domain.RedemptionAwaiting, domain.RedemptionDelivered,
			domain.RedemptionRejected, domain.RedemptionCancelled:
			filter.Status = &status
		default:
			return nil, errs.FieldValidation("status", "That status is not valid.")
		}
	}

	rows, err := r.rewards.Queue(ctx, filter)
	if err != nil {
		if errors.Is(err, store.ErrInvalidCursor) {
			return nil, errs.FieldValidation("after", "That page cursor is no longer valid. Restart from the first page.")
		}
		return nil, errs.Internal(err)
	}

	now := r.now()
	out := make([]QueueRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, QueueRow{
			ID: row.ID, StudentID: row.StudentID, WCode: row.WCode, FullName: row.FullName,
			RewardID: row.RewardID, RewardName: row.RewardName, Points: row.Points,
			Status: row.Status, Reason: row.Reason, CreatedAt: row.CreatedAt,
			ResolvedAt: row.ResolvedAt, ResolvedBy: row.ResolvedBy,
			AgeHours: now.Sub(row.CreatedAt).Hours(),
		})
	}
	return out, nil
}

// ExportQueue returns the filtered queue for CSV export, capped at the
// store's export ceiling. It shares Queue's validation so the screen and
// its export can never disagree about what the filters mean.
func (r *Rewards) ExportQueue(ctx context.Context, f QueueFilter) ([]QueueRow, error) {
	f.Limit = 10000
	return r.Queue(ctx, f)
}

// Deliver marks redemptions delivered. It is idempotent and reports per row:
// a row that was already delivered is a failure the queue shows, not an error
// that throws away the rows beside it.
func (r *Rewards) Deliver(ctx context.Context, ids []int64, actor domain.User) (BulkResult, error) {
	if len(ids) == 0 {
		return BulkResult{}, errs.Validation("Select at least one redemption.")
	}
	if len(ids) > 200 {
		return BulkResult{}, errs.Validation("Deliver at most 200 at a time.")
	}

	out := NewBulkResult(len(ids))

	for _, id := range ids {
		key := strconv.FormatInt(id, 10)
		row, err := r.rewards.RedemptionByID(ctx, r.db, id)
		if err != nil {
			if store.IsNotFound(err) {
				out.AddFailure(key, "NOT_FOUND", "That redemption no longer exists.")
				continue
			}
			return BulkResult{}, errs.Internal(err)
		}

		if !row.Status.CanDeliver() {
			out.AddFailure(key, "NOT_AWAITING",
				fmt.Sprintf("That redemption is already %s.", row.Status))
			continue
		}

		// Status flip and audit row commit together per row: a failed audit
		// rolls this row's flip back instead of delivering it unaudited.
		// Other rows already delivered stand; a retry reports them as
		// NOT_AWAITING failures rather than double-delivering.
		err = r.db.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
			if err := r.rewards.SetRedemptionStatus(ctx, tx, id,
				domain.RedemptionDelivered, "", &actor.ID); err != nil {
				return nil, err
			}
			return &store.AuditSpec{Actor: &actor.ID, Action: ActDeliver, Entity: "redemption", EntityID: key, Before: map[string]any{"status": "awaiting"}, After: map[string]any{"status": "delivered"}}, nil
		})
		if err != nil {
			// ErrNotAwaiting: a concurrent decision (student cancel, another
			// staff member) won after our pre-check read. The guarded update
			// is the authority; the pre-check only fast-paths the message.
			if errors.Is(err, store.ErrNotAwaiting) || store.IsCheckViolation(err) {
				out.AddFailure(key, "NOT_AWAITING",
					"That redemption has already been decided.")
				continue
			}
			return BulkResult{}, errs.Internal(err)
		}
		out.Add(key, nil)
	}

	return out, nil
}

// Reject refuses a redemption and refunds the spend (finding 07, resolved
// by policy decision): a rejected redemption delivered nothing, so the
// charge is reversed through the redemption transition itself -- one
// correction entry linked to the original spend, for the amount stored on
// the redemption (what the student was charged), in the same transaction as
// the status flip and its audit row. A redemption with no findable spend
// fails closed and rolls back rather than rejecting without refunding.
// The reason is required by the data model, and the design makes it a
// field in a sheet rather than a bare confirm.
func (r *Rewards) Reject(ctx context.Context, id int64, reason string, actor domain.User) error {
	if len(reason) < 3 {
		return errs.FieldValidation("reason", "Add a reason for rejecting this redemption.")
	}
	if r.ledger == nil {
		return errs.Internal(fmt.Errorf("reject redemption %d: ledger not wired", id))
	}

	// Status flip, refund correction and audit row commit together.
	// Auditing first (the old pool write) recorded rejections that then
	// failed to land.
	err := r.db.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		first, err := r.rewards.RedemptionByID(ctx, tx, id)
		if err != nil {
			if store.IsNotFound(err) {
				return nil, errs.NotFound("redemption")
			}
			return nil, err
		}
		// Take the balance lock before re-reading the redemption, the
		// same order Ledger.Refund uses, so a staff rejection and a
		// student cancel serialise on the student's balance row and
		// exactly one of them refunds. (Deliver takes no balance lock;
		// the guarded status update below arbitrates against it.)
		if _, err := r.ledger.lockBalance(ctx, tx, first.StudentID); err != nil {
			return nil, err
		}
		row, err := r.rewards.RedemptionByID(ctx, tx, id)
		if err != nil {
			if store.IsNotFound(err) {
				return nil, errs.NotFound("redemption")
			}
			return nil, err
		}
		if !row.Status.CanReject() {
			return nil, errs.Conflict(fmt.Sprintf("That redemption is already %s.", row.Status))
		}
		spendID, err := r.ledger.rewards.SpendEntryID(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		already, err := r.ledger.points.ExistsCorrectionForEntry(ctx, tx, spendID)
		if err != nil {
			return nil, err
		}
		if already {
			return nil, errs.Conflict("That redemption has already been decided.")
		}
		if err := r.rewards.SetRedemptionStatus(ctx, tx, id,
			domain.RedemptionRejected, reason, &actor.ID); err != nil {
			// Lost a concurrent decision race after the status read above:
			// the row is already decided, which is a conflict about the
			// redemption, not about the reason.
			if errors.Is(err, store.ErrNotAwaiting) || store.IsCheckViolation(err) {
				return nil, errs.Conflict("That redemption has already been decided.")
			}
			return nil, err
		}
		rewardID := row.RewardID
		redemptionID := id
		_, balance, err := r.ledger.appendAndBalance(ctx, tx, domain.LedgerEntry{
			StudentID:       row.StudentID,
			Points:          row.Points,
			Origin:          domain.OriginRedemption,
			RewardID:        &rewardID,
			RedemptionID:    &redemptionID,
			Description:     "Rejected: " + row.RewardName,
			CorrectsEntryID: &spendID,
		})
		if err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActReject, Entity: "redemption", EntityID: strconv.FormatInt(id, 10), Before: map[string]any{"status": row.Status}, After: map[string]any{"status": "rejected", "reason": reason, "refunded": row.Points, "balance": balance}}, nil
	})
	if err != nil {
		return errs.As(err)
	}
	return nil
}

// Redeemed is what a successful spend did, as the pocket and staff doors
// show it. Produced by the Ledger module's Redeem.
type Redeemed struct {
	RedemptionID int64
	Points       int32
	Balance      int32
}
