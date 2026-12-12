package store

import (
	"context"

	"github.com/google/uuid"
)

// Delivery operation receipts (S13): a bulk delivery is one deliberate
// action with a client-generated operation id. Each row's receipt commits
// in the same transaction as its status flip (or refusal), so a response
// lost mid-batch can be retried with the same id and already-committed
// rows report as delivered instead of vanishing or prompting a second
// handover. The same id with a different payload hash conflicts.

// EnsureDeliveryOperation records the operation if new and returns the
// stored request hash.
func (r *Rewards) EnsureDeliveryOperation(ctx context.Context, q Querier, operationID, actorID uuid.UUID, kind, hash string) (string, error) {
	if _, err := q.Exec(ctx, `
		insert into delivery_operations (operation_id, actor_id, kind, request_hash)
		values ($1, $2, $3, $4) on conflict do nothing`, operationID, actorID, kind, hash); err != nil {
		return "", err
	}
	var existing string
	err := q.QueryRow(ctx, `
		select request_hash from delivery_operations
		where operation_id = $1 and actor_id = $2 and kind = $3`, operationID, actorID, kind).Scan(&existing)
	return existing, err
}

// DeliveryTargetOutcome returns the recorded outcome for one redemption
// under this operation, if any.
func (r *Rewards) DeliveryTargetOutcome(ctx context.Context, q Querier, operationID, actorID uuid.UUID, redemptionID int64, kind string) (string, bool, error) {
	var outcome string
	err := q.QueryRow(ctx, `
		select outcome from delivery_operation_targets
		where operation_id = $1 and actor_id = $2 and kind = $3 and redemption_id = $4`,
		operationID, actorID, kind, redemptionID).Scan(&outcome)
	if IsNotFound(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return outcome, true, nil
}

// InsertDeliveryTarget records one row's outcome inside its transaction.
// On conflict it may move ONLY out of 'unresolved' (S13): an unresolved
// first attempt means "never confirmed", so a retry that now knows the
// outcome (delivered or refused) replaces it — but a confirmed outcome
// is never rewritten by a later attempt.
func (r *Rewards) InsertDeliveryTarget(ctx context.Context, q Querier, operationID, actorID uuid.UUID, redemptionID int64, kind, outcome string) error {
	_, err := q.Exec(ctx, `
		insert into delivery_operation_targets (operation_id, actor_id, kind, redemption_id, outcome)
		values ($1, $2, $3, $4, $5)
		on conflict (operation_id, actor_id, kind, redemption_id)
		do update set outcome = excluded.outcome
		where delivery_operation_targets.outcome = 'unresolved'`, operationID, actorID, kind, redemptionID, outcome)
	return err
}
