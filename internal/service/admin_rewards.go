package service

import (
	"context"
	"strconv"
	"strings"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// AdminRewards is the reward-catalogue aggregate of Admin. The Admin
// facade delegates here.

// adminRewardsRepo is exactly the store.Admin methods this aggregate calls.
type adminRewardsRepo interface {
	CreateReward(ctx context.Context, q store.Querier, in store.RewardInput) (int64, error)
	UpdateReward(ctx context.Context, q store.Querier, id int64, in store.RewardInput) error
}

type AdminRewards struct {
	tx   adminAuditer
	repo adminRewardsRepo
}

// RewardDraft is a validated catalogue entry. It is the store's
// RewardInput under the service's name: one shape, not two copies.
type RewardDraft = store.RewardInput

// CreateReward writes a catalogue entry and its audit row in one transaction.
func (a *AdminRewards) CreateReward(ctx context.Context, d RewardDraft, actor domain.User) (int64, error) {
	if verr := domain.ValidateReward(d.Name, d.Points, d.StartsOn, d.EndsOn); verr != nil {
		return 0, errs.FieldValidation(verr.Field, verr.Message)
	}
	d.Name = strings.TrimSpace(d.Name)
	// SEC-006: sanitize at the write boundary so raw markup never persists,
	// whoever calls the API.
	d.Description = SanitizeRichText(strings.TrimSpace(d.Description))
	d.ImageURL = strings.TrimSpace(d.ImageURL)
	var id int64
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		var err error
		id, err = a.repo.CreateReward(ctx, tx, d)
		if err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActRewardCreate, Entity: "reward", EntityID: strconv.FormatInt(id, 10), Before: nil, After: map[string]any{"name": d.Name, "points": d.Points}}, nil
	})
	if err != nil {
		return 0, errs.Internal(err)
	}
	return id, nil
}

// UpdateReward edits a catalogue entry and its audit row in one transaction.
func (a *AdminRewards) UpdateReward(ctx context.Context, id int64, d RewardDraft, actor domain.User) error {
	if verr := domain.ValidateReward(d.Name, d.Points, d.StartsOn, d.EndsOn); verr != nil {
		return errs.FieldValidation(verr.Field, verr.Message)
	}
	d.Name = strings.TrimSpace(d.Name)
	d.Description = SanitizeRichText(strings.TrimSpace(d.Description))
	d.ImageURL = strings.TrimSpace(d.ImageURL)
	err := a.tx.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := a.repo.UpdateReward(ctx, tx, id, d); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActRewardUpdate, Entity: "reward", EntityID: strconv.FormatInt(id, 10), Before: nil, After: map[string]any{"name": d.Name, "points": d.Points}}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("reward")
		}
		return errs.Internal(err)
	}
	return nil
}
