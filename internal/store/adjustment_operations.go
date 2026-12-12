package store

import (
	"context"

	"github.com/google/uuid"
)

// Adjustment operation receipts (S04): a deliberate bulk adjustment carries
// a client-generated operation id. The receipt row and its per-student
// target commit in the same transaction as that student's ledger entry,
// balance move and audit row, so a lost response can be retried with the
// same id and resumes only uncommitted targets. The same id with a
// different payload hash is a conflict, never a second effect.

// EnsureAdjustmentOperation records the operation if new and returns the
// stored request hash (the one just written, or the existing row's).
func (r *Points) EnsureAdjustmentOperation(ctx context.Context, q Querier, operationID, actorID uuid.UUID, kind, hash string) (string, error) {
	if _, err := q.Exec(ctx, `
		insert into adjustment_operations (operation_id, actor_id, kind, request_hash)
		values ($1, $2, $3, $4) on conflict do nothing`, operationID, actorID, kind, hash); err != nil {
		return "", err
	}
	var existing string
	err := q.QueryRow(ctx, `
		select request_hash from adjustment_operations
		where operation_id = $1 and actor_id = $2 and kind = $3`, operationID, actorID, kind).Scan(&existing)
	return existing, err
}

// AdjustmentTargetLedgerID returns the ledger entry a completed target
// produced, if this operation already applied to the student.
func (r *Points) AdjustmentTargetLedgerID(ctx context.Context, q Querier, operationID, actorID, studentID uuid.UUID, kind string) (int64, bool, error) {
	var ledgerID int64
	err := q.QueryRow(ctx, `
		select coalesce(ledger_id, 0) from adjustment_operation_targets
		where operation_id = $1 and actor_id = $2 and kind = $3 and student_id = $4`,
		operationID, actorID, kind, studentID).Scan(&ledgerID)
	if IsNotFound(err) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return ledgerID, true, nil
}

// InsertAdjustmentTarget records one applied target inside the same
// transaction as its ledger entry.
func (r *Points) InsertAdjustmentTarget(ctx context.Context, q Querier, operationID, actorID, studentID uuid.UUID, kind string, ledgerID int64, points int32) error {
	_, err := q.Exec(ctx, `
		insert into adjustment_operation_targets (operation_id, actor_id, kind, student_id, ledger_id, points, outcome)
		values ($1, $2, $3, $4, $5, $6, 'applied')`, operationID, actorID, kind, studentID, ledgerID, points)
	return err
}
