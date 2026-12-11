package store

import (
	"context"
	"time"
)

// CreateReward and UpdateReward live here so the catalogue is creatable.
func (r *Admin) CreateReward(ctx context.Context, q Querier, in RewardInput) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		insert into rewards (name, description, image_url, points, starts_on, ends_on, is_active, ordering)
		values ($1, nullif($2,''), nullif($3,''), $4, $5::date, $6::date, $7, $8)
		returning id`,
		in.Name, in.Description, in.ImageURL, in.Points,
		in.StartsOn.Format("2006-01-02"), in.EndsOn.Format("2006-01-02"),
		in.IsActive, in.Ordering).Scan(&id)
	return id, err
}

// UpdateReward edits a catalogue entry.
func (r *Admin) UpdateReward(ctx context.Context, q Querier, id int64, in RewardInput) error {
	tag, err := q.Exec(ctx, `
		update rewards set
			name = $2, description = nullif($3,''), image_url = nullif($4,''),
			points = $5, starts_on = $6::date, ends_on = $7::date,
			is_active = $8, ordering = $9
		where id = $1`,
		id, in.Name, in.Description, in.ImageURL, in.Points,
		in.StartsOn.Format("2006-01-02"), in.EndsOn.Format("2006-01-02"),
		in.IsActive, in.Ordering)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoRows
	}
	return nil
}

// RewardInput is the editable shape of a reward.
type RewardInput struct {
	Name        string
	Description string
	ImageURL    string
	Points      int32
	StartsOn    time.Time
	EndsOn      time.Time
	IsActive    bool
	Ordering    int32
}
