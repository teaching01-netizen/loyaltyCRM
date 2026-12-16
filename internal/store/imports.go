package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

// ImportFailure is one rejected row of an import: its sheet row number
// (1-based, header is row 1) and the sentence shown to the uploader.
type ImportFailure struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

// Imports records import batches. The ledger is never touched here; a batch
// row is the evidence that an import ran and what it refused.
//
// An import's lifecycle is Start (status 'running', before the first row)
// then Finish ('completed' or 'failed' with the final counts). Recording
// the batch up front is what makes an interrupted import visible: rows
// committed before a disconnect or deadline are partial success, and the
// running/failed batch row is the evidence that the partial state is
// expected rather than corrupt.
type Imports struct{ db Querier }

func NewImports(db Querier) *Imports { return &Imports{db: db} }

type importOperationKey struct{}

type importOperation struct {
	ID     uuid.UUID
	Digest []byte
}

func WithImportOperation(ctx context.Context, id uuid.UUID, digest []byte) context.Context {
	return context.WithValue(ctx, importOperationKey{}, importOperation{id, digest})
}

// ImportReceipt reads the exact counts committed with this batch, including
// the enrolment breakdown that is only present in its audit event.
func ImportReceipt(ctx context.Context, q Querier, actor uuid.UUID, kind string, action string) ([]byte, error) {
	op, ok := ctx.Value(importOperationKey{}).(importOperation)
	if !ok || op.ID == uuid.Nil {
		// No operation was bound to this request, so there is no receipt to
		// return; callers treat nil as "nothing to replay".
		return nil, nil
	}
	var receipt []byte
	err := q.QueryRow(ctx, `
 select case when b.operation_digest = $4 then a.after || jsonb_build_object(
 'batch_id', b.id, 'total', b.total_rows, 'failures', b.failures) end
 from import_batches b
 left join audit_log a on a.entity = 'import' and a.entity_id = b.id::text
 and a.action = $5 and a.actor_id = b.actor_id
 where b.actor_id = $1 and b.kind = $2 and b.operation_id = $3`,
		actor, kind, op.ID, op.Digest, action).Scan(&receipt)
	return receipt, err
}

// Start opens a batch record and returns its id.
func (r *Imports) Start(ctx context.Context, q Querier, kind, filename string, total int, actorID *uuid.UUID) (int64, error) {
	op, _ := ctx.Value(importOperationKey{}).(importOperation)
	var id int64
	err := q.QueryRow(ctx, `
		insert into import_batches (kind, filename, total_rows, succeeded, failed, failures, actor_id, status, operation_id, operation_digest)
		values ($1, $2, $3, 0, 0, '[]'::jsonb, $4, 'running', nullif($5::uuid, '00000000-0000-0000-0000-000000000000'), $6) returning id`,
		kind, filename, total, actorID, op.ID, op.Digest).Scan(&id)
	return id, err
}

// Finish closes a batch started by Start with its final counts and status
// ('completed' or 'failed').
func (r *Imports) Finish(ctx context.Context, q Querier, id int64, total, succeeded int, failures []ImportFailure, status string) error {
	if failures == nil {
		failures = []ImportFailure{}
	}
	raw, err := json.Marshal(failures)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `
		update import_batches
		set total_rows = $2, succeeded = $3, failed = $4, failures = $5, status = $6
		where id = $1`,
		id, total, succeeded, len(failures), raw, status)
	return err
}
