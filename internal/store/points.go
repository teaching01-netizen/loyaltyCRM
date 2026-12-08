package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
)

// Points reads and appends to the ledger. The ledger is append-only: there is
// no update and no delete method here, and the database refuses both.
type Points struct{ db Querier }

func NewPoints(db Querier) *Points { return &Points{db: db} }

// AppendEntry is the only write. It returns the new row's id.
func (r *Points) AppendEntry(ctx context.Context, q Querier, e domain.LedgerEntry) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `
		insert into points_ledger
			(student_id, points, origin, campaign_id, campaign_limit, course_id, session_id,
			 reward_id, description, corrects_entry_id, actor_id, redemption_id)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		returning id`,
		e.StudentID, e.Points, string(e.Origin), e.CampaignID, e.CampaignLimit,
		e.CourseID, e.SessionID, e.RewardID, e.Description, e.CorrectsEntryID, e.ActorID,
		e.RedemptionID).Scan(&id)
	return id, err
}

// AddToBalance moves the cached balance in the same transaction as the append.
func (r *Points) AddToBalance(ctx context.Context, q Querier, studentID uuid.UUID, delta int32) (int32, error) {
	var balance int32
	err := q.QueryRow(ctx, `
		update point_balances
		set balance = balance + $2, updated_at = now()
		where student_id = $1
		returning balance`, studentID, delta).Scan(&balance)
	return balance, err
}

// Balance reads a student's balance.
func (r *Points) Balance(ctx context.Context, studentID uuid.UUID) (int32, error) {
	var balance int32
	err := r.db.QueryRow(ctx,
		`select balance from point_balances where student_id = $1`, studentID).Scan(&balance)
	return balance, err
}

// EntryByID loads one ledger row, used by the correction flow.
func (r *Points) EntryByID(ctx context.Context, q Querier, id int64) (domain.LedgerEntry, error) {
	var e domain.LedgerEntry
	var origin string
	err := q.QueryRow(ctx, `
		select id, student_id, points, origin, campaign_id, campaign_limit, course_id, session_id,
		       reward_id, description, corrects_entry_id, actor_id, created_at
		from points_ledger where id = $1`, id).
		Scan(&e.ID, &e.StudentID, &e.Points, &origin, &e.CampaignID, &e.CampaignLimit,
			&e.CourseID, &e.SessionID, &e.RewardID, &e.Description, &e.CorrectsEntryID,
			&e.ActorID, &e.CreatedAt)
	if err != nil {
		return domain.LedgerEntry{}, err
	}
	e.Origin = domain.LedgerOrigin(origin)
	return e, nil
}

// LedgerMonth returns one student's movements for a half-open instant range.
// The range is computed in Go so the month boundary is the same for every
// client regardless of their timezone.
func (r *Points) LedgerMonth(ctx context.Context, studentID uuid.UUID, from, to time.Time) ([]domain.LedgerEntry, error) {
	rows, err := r.db.Query(ctx, `
		select l.id, l.student_id, l.points, l.origin,
		       l.campaign_id, coalesce(cam.name, ''),
		       l.course_id, coalesce(co.name, ''),
		       l.session_id,
		       l.reward_id, coalesce(rw.name, ''),
		       l.description, l.corrects_entry_id,
		       l.actor_id, coalesce(u.full_name, ''),
		       l.created_at
		from points_ledger l
		left join campaigns cam on cam.id = l.campaign_id
		left join courses co on co.id = l.course_id
		left join rewards rw on rw.id = l.reward_id
		left join users u on u.id = l.actor_id
		where l.student_id = $1
		  and l.created_at >= $2 and l.created_at < $3
		order by l.created_at desc, l.id desc`, studentID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.LedgerEntry, 0, 32)
	for rows.Next() {
		var e domain.LedgerEntry
		var origin string
		err := rows.Scan(&e.ID, &e.StudentID, &e.Points, &origin,
			&e.CampaignID, &e.CampaignName,
			&e.CourseID, &e.CourseName,
			&e.SessionID,
			&e.RewardID, &e.RewardName,
			&e.Description, &e.CorrectsEntryID,
			&e.ActorID, &e.ActorName,
			&e.CreatedAt)
		if err != nil {
			return nil, err
		}
		e.Origin = domain.LedgerOrigin(origin)
		out = append(out, e)
	}
	return out, rows.Err()
}

// BalanceDrift is the reconciliation query. It must return zero rows: any row
// is a balance cache that no longer equals the ledger, which is an incident.
func (r *Points) BalanceDrift(ctx context.Context) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `
		select count(*)::int from (
			select b.student_id
			from point_balances b
			left join points_ledger l on l.student_id = b.student_id
			group by b.student_id, b.balance
			having b.balance <> coalesce(sum(l.points), 0)
		) drift`).Scan(&n)
	return n, err
}

// AwardsInSessionFor returns how many points a student has from class origin in
// one session, and whether any entry exists, in one query.
func (r *Points) AwardsInSessionFor(ctx context.Context, q Querier, sessionID int64, studentID uuid.UUID) (sum int32, count int32, err error) {
	err = q.QueryRow(ctx, `
		select coalesce(sum(points), 0)::int, count(*)::int
		from points_ledger
		where session_id = $1 and student_id = $2 and origin = 'class'
		  and corrects_entry_id is null`, sessionID, studentID).Scan(&sum, &count)
	return sum, count, err
}

// SessionsClosedSince is used by the maintenance command to clean rotation rows.
func (r *Points) PurgeOldRotations(ctx context.Context, olderThan time.Duration) (int64, error) {
	tag, err := r.db.Exec(ctx,
		`delete from qr_rotations where expires_at < now() - $1::interval`, olderThan.String())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Ensure pgx is referenced for the tx-aware signature.
var _ = pgx.ErrNoRows

// RebalanceAll recomputes every cached balance from the ledger, which is the
// truth. It exists because the balance is a cache: when the two disagree, the
// ledger wins and the cache is rebuilt, never the other way round.
func (r *Points) RebalanceAll(ctx context.Context) (int, error) {
	tag, err := r.db.Exec(ctx, `
		update point_balances b
		set balance = coalesce((select sum(l.points) from points_ledger l where l.student_id = b.student_id), 0),
		    updated_at = now()
		where b.balance <> coalesce((select sum(l.points) from points_ledger l where l.student_id = b.student_id), 0)`)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// DriftRows lists the students whose balance disagrees with the ledger, so the
// repair can name them before it changes anything.
func (r *Points) DriftRows(ctx context.Context) ([]Drift, error) {
	rows, err := r.db.Query(ctx, `
		select s.wcode, b.balance, coalesce(sum(l.points), 0)::int
		from point_balances b
		join students s on s.id = b.student_id
		left join points_ledger l on l.student_id = b.student_id
		group by s.wcode, b.balance
		having b.balance <> coalesce(sum(l.points), 0)
		order by s.wcode`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Drift, 0, 4)
	for rows.Next() {
		var d Drift
		if err := rows.Scan(&d.WCode, &d.Cached, &d.Ledger); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Drift is one student whose cached balance disagrees with the ledger.
type Drift struct {
	WCode  string
	Cached int32
	Ledger int32
}
