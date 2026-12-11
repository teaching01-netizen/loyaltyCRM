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

// Start opens a batch record and returns its id.
func (r *Imports) Start(ctx context.Context, q Querier, kind, filename string, total int, actorID *uuid.UUID) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		insert into import_batches (kind, filename, total_rows, succeeded, failed, failures, actor_id, status)
		values ($1, $2, $3, 0, 0, '[]'::jsonb, $4, 'running') returning id`,
		kind, filename, total, actorID).Scan(&id)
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
