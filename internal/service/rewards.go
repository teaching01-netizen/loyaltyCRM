package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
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
	List(ctx context.Context, q string, limit int, page *domain.Page) ([]store.Reward, error)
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
	rewards  rewardsRepo
	db       rewardsAuditer
	ledger   *Ledger
	now      func() time.Time
	receipts deliveryReceiptStore
}

// DeliveryKindBulkDeliver is the operation kind a bulk delivery records
// its receipts under (S13).
const DeliveryKindBulkDeliver = "bulk_deliver"

// deliveryReceiptStore is the seam Deliver's receipts need; the production
// rewards repository implements it. Nil receipts still preserve per-row
// outcomes within one call, just without cross-retry memory.
type deliveryReceiptStore interface {
	EnsureDeliveryOperation(ctx context.Context, q store.Querier, operationID, actorID uuid.UUID, kind, hash string) (string, error)
	DeliveryTargetOutcome(ctx context.Context, q store.Querier, operationID, actorID uuid.UUID, redemptionID int64, kind string) (string, bool, error)
	InsertDeliveryTarget(ctx context.Context, q store.Querier, operationID, actorID uuid.UUID, redemptionID int64, kind, outcome string) error
}

// NewRewards wires the rewards service over an injected repository.
func NewRewards(tx rewardsAuditer, rewards rewardsRepo, ledger *Ledger) *Rewards {
	r := &Rewards{
		rewards: rewards,
		db:      tx,
		ledger:  ledger,
		now:     time.Now,
	}
	if rec, ok := rewards.(deliveryReceiptStore); ok {
		r.receipts = rec
	}
	return r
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
func (r *Rewards) List(ctx context.Context, query string, limit int, page *domain.Page) ([]RewardView, error) {
	rows, err := r.rewards.List(ctx, query, limit, page)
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
	Page     *domain.Page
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

// Queue returns the fulfilment queue. The screen ceiling is its own:
// a caller asking for more than the export ceiling gets the ceiling,
// never the export probe row (S17). ExportQueue uses queue() directly
// with its 10001 probe limit, bypassing this clamp.
func (r *Rewards) Queue(ctx context.Context, f QueueFilter) ([]QueueRow, error) {
	if f.Limit > exportQueueCeiling {
		f.Limit = exportQueueCeiling
	}
	return r.queue(ctx, f)
}

func (r *Rewards) queue(ctx context.Context, f QueueFilter) ([]QueueRow, error) {
	if f.From != nil && f.To != nil && !f.To.After(*f.From) {
		return nil, errs.FieldValidation("to", "The end of the range is before its start.")
	}
	filter := store.RedemptionFilter{
		Page:     f.Page,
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

// exportQueueCeiling is the redemption CSV export ceiling (S17). An
// export matching more rows fails whole instead of truncating silently.
const exportQueueCeiling = 10000

// ExportQueue returns the filtered queue for CSV export, capped at the
// store's export ceiling. It shares Queue's validation so the screen and
// its export can never disagree about what the filters mean. The probe
// is a SINGLE query for ceiling+1 rows (S17): the store clamp admits
// 10001, and receiving that extra row proves more match than the
// ceiling holds — refuse with guidance rather than shipping a partial
// file. (The previous two-query tuple-cursor probe also worked; it cost
// a second round trip on exactly the largest exports.)
func (r *Rewards) ExportQueue(ctx context.Context, f QueueFilter) ([]QueueRow, error) {
	f.Limit = exportQueueCeiling + 1
	rows, err := r.queue(ctx, f)
	if err != nil {
		return nil, err
	}
	if len(rows) > exportQueueCeiling {
		return nil, errs.FieldValidation("export", "Too many rows to export at once (over 10000). Narrow the filters or the date range and export again.")
	}
	return rows, nil
}

// Deliver marks redemptions delivered as one deliberate, retry-safe batch
// (S13). It reports per row: a row that was already delivered by anyone is
// a failure the queue shows, and a row whose outcome could not be
// confirmed comes back UNRESOLVED — never as a whole-call error that
// throws away the rows already committed beside it. Each row's flip, audit
// and receipt commit together; retrying with the same operation id reports
// the committed rows as delivered without touching them again, while a new
// id is a new intentional batch. The same id with a different payload is a
// whole-call conflict.
func (r *Rewards) Deliver(ctx context.Context, ids []int64, actor domain.User, operationID uuid.UUID) (BulkResult, error) {
	if operationID == uuid.Nil {
		return BulkResult{}, errs.FieldValidation("operation_id", "This delivery needs an operation id so a retry cannot hand over twice. Refresh the page and try again.")
	}
	if len(ids) == 0 {
		return BulkResult{}, errs.Validation("Select at least one redemption.")
	}
	if len(ids) > 200 {
		return BulkResult{}, errs.Validation("Deliver at most 200 at a time.")
	}

	opHash := deliveryHash(ids, actor.ID)
	out := NewBulkResult(len(ids))
	for _, id := range ids {
		key := strconv.FormatInt(id, 10)
		kind, status, err := r.deliverOne(ctx, id, actor, operationID, opHash)
		if err != nil {
			if errs.As(err).Code == errs.CodeConflict {
				return BulkResult{}, errs.As(err)
			}
			out.AddFailure(key, "UNRESOLVED", "This delivery could not be confirmed. Reload the queue before retrying, so a delivered row is not handed over twice.")
			continue
		}
		switch kind {
		case "delivered":
			out.Add(key, nil)
		case "notfound":
			out.AddFailure(key, "NOT_FOUND", "That redemption no longer exists.")
		default: // refused
			if status != "" {
				out.AddFailure(key, "NOT_AWAITING", fmt.Sprintf("That redemption is already %s.", status))
			} else {
				out.AddFailure(key, "NOT_AWAITING", "That redemption has already been decided.")
			}
		}
	}
	return out, nil
}

// deliverOne delivers (or refuses, or finds already-delivered) one row in
// its own audited transaction together with its receipt. Unexpected errors
// roll the row back untouched and are reported by the caller as
// UNRESOLVED; the error is returned only for the whole-call conflict
// (operation-id reuse with a different payload).
func (r *Rewards) deliverOne(ctx context.Context, id int64, actor domain.User, operationID uuid.UUID, opHash string) (kind, status string, err error) {
	key := strconv.FormatInt(id, 10)
	prevOutcome := ""
	err = r.db.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if r.receipts != nil {
			existingHash, err := r.receipts.EnsureDeliveryOperation(ctx, tx, operationID, actor.ID, DeliveryKindBulkDeliver, opHash)
			if err != nil {
				return nil, err
			}
			if existingHash != opHash {
				return nil, errs.Conflict("That operation was already used for a different request. Start a new delivery to hand over again.")
			}
			if prev, found, err := r.receipts.DeliveryTargetOutcome(ctx, tx, operationID, actor.ID, id, DeliveryKindBulkDeliver); err != nil {
				return nil, err
			} else if found {
				prevOutcome = prev
			}
			if prevOutcome == "delivered" {
				kind = "delivered"
				return nil, nil
			} else if prevOutcome == "refused" {
				kind = "refused"
				return nil, nil
			}
			// prev == "unresolved": fall through and re-judge the row
			// against its live status below (S13).
		}
		row, err := r.rewards.RedemptionByID(ctx, tx, id)
		if err != nil {
			if store.IsNotFound(err) {
				kind = "notfound"
				return nil, nil
			}
			return nil, err
		}
		insertOutcome := func(outcome string) error {
			if r.receipts == nil {
				return nil
			}
			return r.receipts.InsertDeliveryTarget(ctx, tx, operationID, actor.ID, id, DeliveryKindBulkDeliver, outcome)
		}
		if !row.Status.CanDeliver() {
			status = string(row.Status)
			// S13: prevOutcome=="unresolved" + live status delivered
			// is a REFUSAL, not a confirmation. Our own flip, receipt
			// and audit commit atomically, so had THIS operation
			// delivered the row its receipt would say "delivered"
			// (handled above) — an unresolved receipt plus a
			// delivered row means another actor delivered it after
			// our attempt failed unconfirmed. The caller reports
			// NOT_AWAITING with this status, and the receipt moves
			// unresolved -> refused (see InsertDeliveryTarget).
			if err := insertOutcome("refused"); err != nil {
				return nil, err
			}
			kind = "refused"
			return nil, nil
		}
		// Status flip, receipt and audit row commit together per row: a
		// failed audit rolls this row's flip back instead of delivering
		// it unaudited. Other rows already delivered stand.
		if err := r.rewards.SetRedemptionStatus(ctx, tx, id,
			domain.RedemptionDelivered, "", &actor.ID); err != nil {
			// ErrNotAwaiting: a concurrent decision won. The guarded
			// update is the authority.
			if errors.Is(err, store.ErrNotAwaiting) || store.IsCheckViolation(err) {
				if ierr := insertOutcome("refused"); ierr != nil {
					return nil, ierr
				}
				kind = "refused"
				return nil, nil
			}
			return nil, err
		}
		if err := insertOutcome("delivered"); err != nil {
			return nil, err
		}
		kind = "delivered"
		return &store.AuditSpec{Actor: &actor.ID, Action: ActDeliver, Entity: "redemption", EntityID: key, Before: map[string]any{"status": "awaiting"}, After: map[string]any{"status": "delivered"}}, nil
	})
	if err != nil {
		if errs.As(err).Code != errs.CodeConflict && r.receipts != nil {
			// Best effort: remember the uncertainty so a retry with this
			// operation id knows this row was never confirmed. Ensure
			// the operation row FIRST (S13): the failed transaction
			// rolled its own Ensure back, so the target insert alone
			// would violate the FK and the unresolved marker would be
			// lost exactly when it is needed.
			_ = r.db.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
				_, _ = r.receipts.EnsureDeliveryOperation(ctx, tx, operationID, actor.ID, DeliveryKindBulkDeliver, opHash)
				_ = r.receipts.InsertDeliveryTarget(ctx, tx, operationID, actor.ID, id, DeliveryKindBulkDeliver, "unresolved")
				return nil, nil
			})
		}
		return kind, status, err
	}
	return kind, status, nil
}

// deliveryHash binds an operation id to its exact payload: the sorted
// redemption ids and the acting staff member.
func deliveryHash(ids []int64, actorID uuid.UUID) string {
	sorted := append([]int64{}, ids...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	parts := make([]string, len(sorted))
	for i, id := range sorted {
		parts[i] = strconv.FormatInt(id, 10)
	}
	h := sha256.New()
	h.Write([]byte("bulk_deliver|"))
	h.Write([]byte(strings.Join(parts, ",")))
	h.Write([]byte("|"))
	h.Write([]byte(actorID.String()))
	return hex.EncodeToString(h.Sum(nil))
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
