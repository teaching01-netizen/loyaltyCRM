package store

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// AdjustmentPreset is one named, reusable correction: a reason and a signed
// point amount staff apply to a student in one tap. Applying a preset still
// writes a normal adjustment ledger row (reason + points + actor), so the
// ledger's audit trail does not depend on the preset still existing.
type AdjustmentPreset struct {
	ID        int64
	Reason    string
	Points    int32
	IsActive  bool
	CreatedBy *uuid.UUID
	CreatedAt time.Time
}

// Presets reads and writes the adjustment preset catalogue.
type Presets struct{ db Querier }

func NewPresets(db Querier) *Presets { return &Presets{db: db} }

// List returns active presets in a stable order.
func (r *Presets) List(ctx context.Context) ([]AdjustmentPreset, error) {
	rows, err := r.db.Query(ctx, `
		select id, reason, points, is_active, created_by, created_at
		from adjustment_presets where is_active order by reason, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]AdjustmentPreset, 0, 16)
	for rows.Next() {
		var p AdjustmentPreset
		if err := rows.Scan(&p.ID, &p.Reason, &p.Points, &p.IsActive, &p.CreatedBy, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ByID loads one active preset.
func (r *Presets) ByID(ctx context.Context, id int64) (AdjustmentPreset, error) {
	var p AdjustmentPreset
	err := r.db.QueryRow(ctx, `
		select id, reason, points, is_active, created_by, created_at
		from adjustment_presets where id = $1 and is_active`, id).
		Scan(&p.ID, &p.Reason, &p.Points, &p.IsActive, &p.CreatedBy, &p.CreatedAt)
	return p, err
}

// Create inserts a preset and returns its row.
func (r *Presets) Create(ctx context.Context, q Querier, reason string, points int32, actorID uuid.UUID) (AdjustmentPreset, error) {
	var p AdjustmentPreset
	err := q.QueryRow(ctx, `
		insert into adjustment_presets (reason, points, created_by)
		values ($1, $2, $3)
		returning id, reason, points, is_active, created_by, created_at`,
		reason, points, actorID).
		Scan(&p.ID, &p.Reason, &p.Points, &p.IsActive, &p.CreatedBy, &p.CreatedAt)
	return p, err
}

// Delete removes a preset. Past applications are ledger rows and stay.
func (r *Presets) Delete(ctx context.Context, q Querier, id int64) error {
	tag, err := q.Exec(ctx, `delete from adjustment_presets where id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}
