package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
)

// Rewards reads rewards and manages the redemption queue.
type Rewards struct{ db Querier }

func NewRewards(db Querier) *Rewards { return &Rewards{db: db} }

// Reward is a redeemable item.
type Reward struct {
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
}

// List returns rewards matching a search, in display order.
func (r *Rewards) List(ctx context.Context, q string, limit int, page *domain.Page) ([]Reward, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := queryPage(ctx, r.db, page, limit, `
		select rw.id, rw.name, coalesce(rw.description, ''), coalesce(rw.image_url, ''),
		       rw.points, rw.starts_on::timestamptz, rw.ends_on::timestamptz,
		       rw.is_active, rw.ordering,
		       (select count(*) from redemptions rd where rd.reward_id = rw.id)::int
		`, `from rewards rw
		where ($1 = '' or rw.name ilike '%' || $1 || '%')`, `order by rw.ordering, rw.id`, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Reward, 0, 16)
	for rows.Next() {
		var rw Reward
		if err := rows.Scan(&rw.ID, &rw.Name, &rw.Description, &rw.ImageURL,
			&rw.Points, &rw.StartsOn, &rw.EndsOn, &rw.IsActive, &rw.Ordering, &rw.Redeemed); err != nil {
			return nil, err
		}
		out = append(out, rw)
	}
	return out, rows.Err()
}

// RewardByID loads one reward.
func (r *Rewards) RewardByID(ctx context.Context, id int64) (Reward, error) {
	return r.RewardByIDTx(ctx, r.db, id)
}

// RewardByIDTx loads one reward inside the caller's transaction, so a spend
// judges liveness on the same snapshot it writes against.
func (r *Rewards) RewardByIDTx(ctx context.Context, q Querier, id int64) (Reward, error) {
	var rw Reward
	err := q.QueryRow(ctx, `
		select rw.id, rw.name, coalesce(rw.description, ''), coalesce(rw.image_url, ''),
		       rw.points, rw.starts_on::timestamptz, rw.ends_on::timestamptz,
		       rw.is_active, rw.ordering,
		       (select count(*) from redemptions rd where rd.reward_id = rw.id)::int
		from rewards rw where rw.id = $1`, id).
		Scan(&rw.ID, &rw.Name, &rw.Description, &rw.ImageURL, &rw.Points,
			&rw.StartsOn, &rw.EndsOn, &rw.IsActive, &rw.Ordering, &rw.Redeemed)
	return rw, err
}

// RedemptionRow is one row of the fulfilment queue.
type RedemptionRow struct {
	ID             int64
	StudentID      uuid.UUID
	WCode          string
	FullName       string
	RewardID       int64
	RewardName     string
	RewardImageURL string
	Points         int32
	Status         domain.RedemptionStatus
	Reason         string
	CreatedAt      time.Time
	ResolvedAt     *time.Time
	ResolvedBy     string
}

// RedemptionFilter is the queue's filter. The zero value is "awaiting".
type RedemptionFilter struct {
	Page     *domain.Page
	Status   *domain.RedemptionStatus
	RewardID *int64
	Query    string
	From     *time.Time
	To       *time.Time
	AfterID  *int64
	Limit    int
}

// ErrInvalidCursor is returned by Queue when AfterID names no redemption:
// the public numeric cursor cannot be resolved to a (created_at, id)
// boundary, so guessing a position would either restart the walk and
// duplicate rows or invent a boundary and hide rows. Callers should
// restart from the first page instead.
var ErrInvalidCursor = errors.New("store: redemption cursor does not name a redemption")

// Queue returns redemptions, oldest first, because the queue is worked from the
// front. Cursor pagination, not offset: the queue shrinks as it is worked.
//
// AfterID is the public numeric cursor (the last row's id). It is resolved
// to that row's immutable (created_at, id) pair with no status or other
// filter applied, so a boundary row that has since been delivered still
// anchors the next page. Paging then compares the whole tuple:
// (rd.created_at, rd.id) > (cursor.created_at, cursor.id), matching the
// ORDER BY. Filtering by id alone would skip and repeat rows whenever id
// order and created_at order disagree (backdated/imported rows).
func (r *Rewards) Queue(ctx context.Context, f RedemptionFilter) ([]RedemptionRow, error) {
	if f.Limit <= 0 {
		f.Limit = 50
	}
	// 10001, not 10000: the CSV export probe asks for one row past its
	// 10000 ceiling in a single query (S17). The screen path clamps its
	// own limit to 10000 in the service layer, so this wider store cap
	// is reachable only by that probe.
	if f.Limit > 10001 {
		f.Limit = 10001
	}
	var cursorCreatedAt *time.Time
	var cursorID *int64
	if f.AfterID != nil {
		var createdAt time.Time
		err := r.db.QueryRow(ctx, `select created_at from redemptions where id = $1`, *f.AfterID).Scan(&createdAt)
		if errors.Is(err, ErrNoRows) {
			return nil, ErrInvalidCursor
		}
		if err != nil {
			return nil, err
		}
		cursorCreatedAt = &createdAt
		id := *f.AfterID
		cursorID = &id
	}
	rows, err := queryPage(ctx, r.db, f.Page, f.Limit, `
		select `+redemptionColumns+`
		`, `from redemptions rd
		join students s on s.id = rd.student_id
		join rewards rw on rw.id = rd.reward_id
		left join users u on u.id = rd.resolved_by
		where ($1::text is null or rd.status = $1)
		  and ($2::bigint is null or rd.reward_id = $2)
		  and ($3 = '' or s.full_name ilike '%' || $3 || '%' or s.wcode ilike '%' || $3 || '%')
		  and ($4::timestamptz is null or (rd.created_at, rd.id) > ($4::timestamptz, $5::bigint))
		  and ($6::timestamptz is null or rd.created_at >= $6)
		  and ($7::timestamptz is null or rd.created_at < $7)`, `order by rd.created_at, rd.id`,
		f.Status, f.RewardID, f.Query, cursorCreatedAt, cursorID, f.From, f.To)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]RedemptionRow, 0, f.Limit)
	for rows.Next() {
		var row RedemptionRow
		var status string
		if err := rows.Scan(&row.ID, &row.StudentID, &row.WCode, &row.FullName,
			&row.RewardID, &row.RewardName, &row.Points, &status, &row.Reason,
			&row.CreatedAt, &row.ResolvedAt, &row.ResolvedBy, &row.RewardImageURL); err != nil {
			return nil, err
		}
		row.Status = domain.RedemptionStatus(status)
		out = append(out, row)
	}
	return out, rows.Err()
}

// RedemptionByID loads one redemption for a status transition.
func (r *Rewards) RedemptionByID(ctx context.Context, q Querier, id int64) (RedemptionRow, error) {
	var row RedemptionRow
	var status string
	err := q.QueryRow(ctx, `
		select `+redemptionColumns+`
		from redemptions rd
		join students s on s.id = rd.student_id
		join rewards rw on rw.id = rd.reward_id
		left join users u on u.id = rd.resolved_by
		where rd.id = $1`, id).
		Scan(&row.ID, &row.StudentID, &row.WCode, &row.FullName,
			&row.RewardID, &row.RewardName, &row.Points, &status, &row.Reason,
			&row.CreatedAt, &row.ResolvedAt, &row.ResolvedBy, &row.RewardImageURL)
	if err != nil {
		return RedemptionRow{}, err
	}
	row.Status = domain.RedemptionStatus(status)
	return row, nil
}

// ErrNotAwaiting is returned by SetRedemptionStatus when the row is no
// longer awaiting a decision: a concurrent actor (student cancel, staff
// deliver/reject) won the transition first. The guard lives in the UPDATE
// itself, not in a caller's earlier read, so the check and the flip are one
// atomic step even across processes.
var ErrNotAwaiting = errors.New("redemption is no longer awaiting")

// SetRedemptionStatus moves a redemption out of 'awaiting'. The UPDATE is
// guarded on status='awaiting' and reports ErrNotAwaiting when another
// actor already decided the row. The database trigger is the second line of
// defence (it refuses transitions out of terminal states); the guard here
// is the one callers can rely on for every source state, including
// 'cancelled', which did not become terminal until migration 0012.
func (r *Rewards) SetRedemptionStatus(ctx context.Context, q Querier, id int64, status domain.RedemptionStatus, reason string, actorID *uuid.UUID) error {
	tag, err := q.Exec(ctx, `
		update redemptions
		set status = $2,
		    reason = nullif($3, ''),
		    resolved_by = $4,
		    resolved_at = case when $2 = 'awaiting' then null else now() end
		where id = $1 and status = 'awaiting'`, id, string(status), reason, actorID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotAwaiting
	}
	return err
}

// ActiveRedemptionExists reports whether a student already has this reward
// in an awaiting or delivered redemption — the same status predicate the
// student catalogue uses to flag a reward as redeemed (RewardsForStudent).
// The spend path runs it inside its transaction, after the balance lock, so
// two concurrent spends of the same reward serialise on that lock and the
// loser sees the winner's row here instead of inserting a duplicate.
func (r *Rewards) ActiveRedemptionExists(ctx context.Context, q Querier, studentID uuid.UUID, rewardID int64) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx, `
		select exists (
			select 1 from redemptions
			where student_id = $1 and reward_id = $2
			  and status in ('awaiting','delivered')
		)`, studentID, rewardID).Scan(&exists)
	return exists, err
}

// CreateRedemption inserts a redemption and returns its id.
func (r *Rewards) CreateRedemption(ctx context.Context, q Querier, studentID uuid.UUID, rewardID int64, points int32) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		insert into redemptions (student_id, reward_id, points)
		values ($1, $2, $3)
		returning id`, studentID, rewardID, points).Scan(&id)
	return id, err
}

func (r *Rewards) MyBag(ctx context.Context, studentID uuid.UUID) ([]RedemptionRow, error) {
	rows, err := r.db.Query(ctx, `
		select `+redemptionColumns+`
		from redemptions rd
		join students s on s.id = rd.student_id
		join rewards rw on rw.id = rd.reward_id
		left join users u on u.id = rd.resolved_by
		where rd.student_id = $1
		order by rd.created_at desc, rd.id desc
		limit 100`, studentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]RedemptionRow, 0, 8)
	for rows.Next() {
		var row RedemptionRow
		var status string
		if err := rows.Scan(&row.ID, &row.StudentID, &row.WCode, &row.FullName,
			&row.RewardID, &row.RewardName, &row.Points, &status, &row.Reason,
			&row.CreatedAt, &row.ResolvedAt, &row.ResolvedBy, &row.RewardImageURL); err != nil {
			return nil, err
		}
		row.Status = domain.RedemptionStatus(status)
		out = append(out, row)
	}
	return out, rows.Err()
}

// RewardsForStudent returns the live catalogue with what this student already has
// and what they cannot afford, in one query. The two flags are computed here so
// the catalogue cannot disagree with the spend that follows.
func (r *Rewards) RewardsForStudent(ctx context.Context, studentID uuid.UUID, now time.Time) ([]StudentReward, error) {
	rows, err := r.db.Query(ctx, `
		select rw.id, rw.name, coalesce(rw.description, ''), coalesce(rw.image_url, ''),
		       rw.points, rw.starts_on::timestamptz, rw.ends_on::timestamptz,
		       coalesce(b.balance, 0),
		       exists (
		         select 1 from redemptions rd
		         where rd.student_id = $1 and rd.reward_id = rw.id
		           and rd.status in ('awaiting','delivered')
		       ) as redeemed
		from rewards rw
		left join point_balances b on b.student_id = $1
		where rw.is_active
		  and rw.starts_on <= $2::date and rw.ends_on >= $2::date
		order by rw.ordering, rw.id`, studentID, now.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]StudentReward, 0, 8)
	for rows.Next() {
		var rw StudentReward
		if err := rows.Scan(&rw.ID, &rw.Name, &rw.Description, &rw.ImageURL,
			&rw.Points, &rw.StartsOn, &rw.EndsOn, &rw.Balance, &rw.Redeemed); err != nil {
			return nil, err
		}
		rw.InsufficientPoint = !rw.Redeemed && rw.Balance < rw.Points
		out = append(out, rw)
	}
	return out, rows.Err()
}

// StudentReward is a catalogue row as one student sees it.
type StudentReward struct {
	ID                int64
	Name              string
	Description       string
	ImageURL          string
	Points            int32
	StartsOn          time.Time
	EndsOn            time.Time
	Balance           int32
	Redeemed          bool
	InsufficientPoint bool
}

// RedemptionForStudent loads one redemption and refuses it for anyone else. A
// student id is not a capability: the lookup is what stops one student
// cancelling another's redemption.
func (r *Rewards) RedemptionForStudent(ctx context.Context, q Querier, id int64, studentID uuid.UUID) (RedemptionRow, error) {
	row, err := r.RedemptionByID(ctx, q, id)
	if err != nil {
		return RedemptionRow{}, err
	}
	if row.StudentID != studentID {
		return RedemptionRow{}, ErrNotYours
	}
	return row, nil
}

// ErrNotYours is returned when a redemption belongs to another student.
var ErrNotYours = errors.New("store: redemption belongs to another student")

// SpendEntryID returns the ledger row that paid for a redemption, which a
// cancellation corrects rather than reversing by guesswork. A row written before
// the column existed is matched by student and reward instead, which is the most
// that history can say.
func (r *Rewards) SpendEntryID(ctx context.Context, q Querier, redemptionID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		select l.id
		from redemptions rd
		join lateral (
			select l.id
			from points_ledger l
			where l.student_id = rd.student_id
			  and l.reward_id = rd.reward_id
			  and l.points < 0
			  and l.corrects_entry_id is null
			  and (l.redemption_id = rd.id or l.redemption_id is null)
			order by (l.redemption_id = rd.id) desc nulls last, l.id desc
			limit 1
		) l on true
		where rd.id = $1`, redemptionID).Scan(&id)
	return id, err
}
