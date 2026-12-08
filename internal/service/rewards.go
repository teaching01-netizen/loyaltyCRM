package service

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Rewards is the catalogue and the redemption queue.
type Rewards struct {
	rewards  *store.Rewards
	points   *store.Points
	students *store.Students
	attend   *store.Attendance
	db       *store.Store
	audit    *Audit
	now      func() time.Time
}

// NewRewards wires the rewards service.
func NewRewards(db *store.Store) *Rewards {
	return &Rewards{
		rewards:  store.NewRewards(db.Pool()),
		points:   store.NewPoints(db.Pool()),
		students: store.NewStudents(db.Pool()),
		attend:   store.NewAttendance(db.Pool()),
		db:       db,
		audit:    NewAudit(db),
		now:      time.Now,
	}
}

// RewardView adds the state the client would otherwise compute against its own
// clock, which is how two people see different things about one reward.
type RewardView struct {
	store.Reward
	State domain.RewardState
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
			Reward: rw,
			State:  domain.RewardStateAt(rw.IsActive, rw.StartsOn, rw.EndsOn, now),
		})
	}
	return out, nil
}

// Queue returns redemptions, oldest first.
type QueueFilter struct {
	Status   string
	RewardID *int64
	Query    string
	AfterID  *int64
	Limit    int
}

// QueueRow is a redemption with its age, which the design shows in the row
// rather than in a tooltip.
type QueueRow struct {
	store.RedemptionRow
	AgeHours float64
}

// Queue returns the fulfilment queue.
func (r *Rewards) Queue(ctx context.Context, f QueueFilter) ([]QueueRow, error) {
	filter := store.RedemptionFilter{
		RewardID: f.RewardID,
		Query:    f.Query,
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
		return nil, errs.Internal(err)
	}

	now := r.now()
	out := make([]QueueRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, QueueRow{
			RedemptionRow: row,
			AgeHours:      now.Sub(row.CreatedAt).Hours(),
		})
	}
	return out, nil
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
		row, err := r.rewards.RedemptionByID(ctx, r.db.Pool(), id)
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

		err = r.rewards.SetRedemptionStatus(ctx, r.db.Pool(), id,
			domain.RedemptionDelivered, "", &actor.ID)
		if err != nil {
			if store.IsCheckViolation(err) {
				out.AddFailure(key, "NOT_AWAITING",
					"That redemption has already been decided.")
				continue
			}
			return BulkResult{}, errs.Internal(err)
		}
		if err := r.audit.Record(ctx, actor, ActDeliver, "redemption", key,
			map[string]any{"status": "awaiting"}, map[string]any{"status": "delivered"}); err != nil {
			return BulkResult{}, err
		}
		out.Add(key, nil)
	}

	return out, nil
}

// Reject refuses a redemption. The reason is required by the data model, and the
// design makes it a field in a sheet rather than a bare confirm.
func (r *Rewards) Reject(ctx context.Context, id int64, reason string, actor domain.User) error {
	if len(reason) < 3 {
		return errs.FieldValidation("reason", "Add a reason for rejecting this redemption.")
	}

	row, err := r.rewards.RedemptionByID(ctx, r.db.Pool(), id)
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("redemption")
		}
		return errs.Internal(err)
	}
	if !row.Status.CanReject() {
		return errs.Conflict(fmt.Sprintf("That redemption is already %s.", row.Status))
	}

	if err := r.audit.Record(ctx, actor, ActReject, "redemption", strconv.FormatInt(id, 10),
		map[string]any{"status": row.Status}, map[string]any{"status": "rejected", "reason": reason}); err != nil {
		return err
	}

	if err := r.rewards.SetRedemptionStatus(ctx, r.db.Pool(), id,
		domain.RedemptionRejected, reason, &actor.ID); err != nil {
		if store.IsCheckViolation(err) {
			return errs.FieldValidation("reason", "Add a reason for rejecting this redemption.")
		}
		return errs.Internal(err)
	}
	return nil
}

// Redeem spends a student's points on a reward. It is the one place a redemption
// and its spend row are written together.
type Redeemed struct {
	RedemptionID int64
	Points       int32
	Balance      int32
}

// Redeem writes the redemption and the spend row in one transaction.
func (r *Rewards) Redeem(ctx context.Context, studentID uuid.UUID, rewardID int64) (Redeemed, error) {
	return redeemFor(ctx, redeemDeps{
		db: r.db, rewards: r.rewards, points: r.points, attend: r.attend, now: r.now,
	}, studentID, rewardID)
}

// redeemDeps is what a spend needs. One implementation, called by the staff
// route and the student route, so the two cannot drift apart.
type redeemDeps struct {
	db      *store.Store
	rewards *store.Rewards
	points  *store.Points
	attend  *store.Attendance
	now     func() time.Time
}

func redeemFor(ctx context.Context, d redeemDeps, studentID uuid.UUID, rewardID int64) (Redeemed, error) {
	var out Redeemed

	err := d.db.InTx(ctx, func(tx pgx.Tx) error {
		reward, err := d.rewards.RewardByID(ctx, rewardID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("reward")
			}
			return err
		}

		now := d.now()
		state := domain.RewardStateAt(reward.IsActive, reward.StartsOn, reward.EndsOn, now)
		if state != domain.RewardLive {
			return errs.Conflict("That reward is not available right now.")
		}

		balance, err := d.attend.LockBalance(ctx, tx, studentID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("student")
			}
			return err
		}
		if balance < reward.Points {
			return errs.InsufficientPoints()
		}

		redemptionID, err2 := d.rewards.CreateRedemption(ctx, tx, studentID, rewardID, reward.Points)
		if err2 != nil {
			return err2
		}

		// The spend row names the redemption it paid for, so a cancellation can
		// correct that exact row instead of guessing from student and reward.
		if _, err2 := d.points.AppendEntry(ctx, tx, domain.LedgerEntry{
			StudentID:    studentID,
			Points:       -reward.Points,
			Origin:       domain.OriginRedemption,
			RewardID:     &rewardID,
			RedemptionID: &redemptionID,
			Description:  "Redeemed: " + reward.Name,
		}); err2 != nil {
			return err2
		}

		newBalance, err := d.points.AddToBalance(ctx, tx, studentID, -reward.Points)
		if err != nil {
			return err
		}

		out = Redeemed{RedemptionID: redemptionID, Points: reward.Points, Balance: newBalance}
		return nil
	})

	if err != nil {
		return Redeemed{}, errs.As(err)
	}
	return out, nil
}
