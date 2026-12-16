package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/google/uuid"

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

// EntryByID loads one ledger row, used by the correction flow.
func (r *Points) EntryByID(ctx context.Context, q Querier, id int64) (domain.LedgerEntry, error) {
	var e domain.LedgerEntry
	var origin string
	err := q.QueryRow(ctx, `
		select id, student_id, points, origin, campaign_id, campaign_limit, course_id, session_id,
		       reward_id, description, corrects_entry_id, actor_id, created_at, redemption_id
		from points_ledger where id = $1`, id).
		Scan(&e.ID, &e.StudentID, &e.Points, &origin, &e.CampaignID, &e.CampaignLimit,
			&e.CourseID, &e.SessionID, &e.RewardID, &e.Description, &e.CorrectsEntryID,
			&e.ActorID, &e.CreatedAt, &e.RedemptionID)
	if err != nil {
		return domain.LedgerEntry{}, err
	}
	e.Origin = domain.LedgerOrigin(origin)
	return e, nil
}

// ExistsCorrectionForEntry reports whether a ledger row already has a
// correction. The correction flow probes under the balance lock, so two
// concurrent correctors cannot both pass.
func (r *Points) ExistsCorrectionForEntry(ctx context.Context, q Querier, entryID int64) (bool, error) {
	var exists bool
	err := q.QueryRow(ctx,
		`select exists (select 1 from points_ledger where corrects_entry_id = $1)`,
		entryID).Scan(&exists)
	return exists, err
}

// EnrollmentAwardPaid reports whether the current enrollment episode already
// paid this campaign's enrollment award to this student. It is the idempotency
// probe that makes enrolment awards retry-safe: enrol commits first and the
// award follows in its own transaction, so a crash in between must be
// completable by simply calling enrol again. The probe is scoped to the
// episode (award created at or after this enrollment row) so an
// unenroll/re-enroll cycle pays again, while a retry of the same episode
// never double-pays -- including for unlimited campaigns, where the
// eligibility count alone cannot dedupe. The caller runs it under the
// balance lock, so concurrent attempts serialise.
func (r *Points) EnrollmentAwardPaid(ctx context.Context, q Querier, studentID uuid.UUID, campaignID, courseID int64) (bool, error) {
	var paid bool
	err := q.QueryRow(ctx, `
		select exists (
			select 1
			from points_ledger l
			join enrollments e
			  on e.student_id = l.student_id and e.course_id = l.course_id
			where l.student_id = $1 and l.campaign_id = $2 and l.course_id = $3
			  and l.origin = 'campaign' and l.corrects_entry_id is null
			  and l.created_at >= e.enrolled_at
		)`, studentID, campaignID, courseID).Scan(&paid)
	return paid, err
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
         l.created_at, original.created_at,
         (select coalesce(sum(prev.points),0) from points_ledger prev where prev.student_id=$1 and prev.created_at < $2)
           + sum(l.points) over (order by l.created_at,l.id)
  from points_ledger l
  left join points_ledger original on original.id = l.corrects_entry_id and original.student_id = l.student_id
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
		var originalAt *time.Time
		var e domain.LedgerEntry
		var origin string
		err := rows.Scan(&e.ID, &e.StudentID, &e.Points, &origin,
			&e.CampaignID, &e.CampaignName,
			&e.CourseID, &e.CourseName,
			&e.SessionID,
			&e.RewardID, &e.RewardName,
			&e.Description, &e.CorrectsEntryID,
			&e.ActorID, &e.ActorName,
			&e.CreatedAt, &originalAt, &e.BalanceAfter)
		if err != nil {
			return nil, err
		}
		if originalAt != nil {
			e.CorrectsMonth = originalAt.In(from.Location()).Format("2006-01")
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

// RebalanceAll recomputes every cached balance from the ledger, which is the
// truth. It exists because the balance is a cache: when the two disagree, the
// ledger wins and the cache is rebuilt, never the other way round.
//
// A student whose ledger sums below zero cannot be represented: the
// point_balances check refuses a negative balance. Those students are left
// untouched (repairing them is a human decision on the ledger itself) and
// named in a *NegativeLedgerError after every representable balance has been
// rebuilt, so one impossible row neither blocks the rest of the repair nor
// hides behind a raw constraint violation.
func (r *Points) RebalanceAll(ctx context.Context) (int, error) {
	pool, ok := r.db.(interface {
		Begin(context.Context) (pgx.Tx, error)
	})
	if !ok {
		return 0, errors.New("balance repair requires a transaction-capable pool")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `select student_id from point_balances order by student_id for update`); err != nil {
		return 0, err
	}

	rows, err := tx.Query(ctx, `
		select s.wcode
		from point_balances b
		join students s on s.id = b.student_id
		join points_ledger l on l.student_id = b.student_id
		group by s.wcode, b.student_id
		having sum(l.points) < 0
		order by s.wcode`)
	if err != nil {
		return 0, err
	}
	var negative []string
	for rows.Next() {
		var wcode string
		if err := rows.Scan(&wcode); err != nil {
			rows.Close()
			return 0, err
		}
		negative = append(negative, wcode)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	tag, err := tx.Exec(ctx, `
        update point_balances b
		set balance = coalesce((select sum(l.points) from points_ledger l where l.student_id = b.student_id), 0),
		    updated_at = now()
		where b.balance <> coalesce((select sum(l.points) from points_ledger l where l.student_id = b.student_id), 0)
		  and coalesce((select sum(l.points) from points_ledger l where l.student_id = b.student_id), 0) >= 0`)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	if len(negative) > 0 {
		return int(tag.RowsAffected()), &NegativeLedgerError{WCodes: negative}
	}
	return int(tag.RowsAffected()), nil
}

// NegativeLedgerError reports students whose ledger entries sum below zero:
// the cache cannot hold a negative balance, so reconcile -fix rebuilt every
// other balance and stopped short of inventing one for these.
type NegativeLedgerError struct {
	WCodes []string
}

func (e *NegativeLedgerError) Error() string {
	const shown = 10
	names := e.WCodes
	suffix := ""
	if len(names) > shown {
		names = names[:shown]
		suffix = fmt.Sprintf(" (and %d more)", len(e.WCodes)-shown)
	}
	return fmt.Sprintf("%d student(s) have a ledger sum below zero and need a correction before their balance can be rebuilt: %s%s",
		len(e.WCodes), strings.Join(names, ", "), suffix)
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

// MovementFilter is the global ledger screen's filter. Every field is
// optional; the zero value is the most recent movement overall.
type MovementFilter struct {
	Page         *domain.Page
	StudentQuery string
	CampaignID   *int64
	CourseID     *int64
	From         *time.Time
	To           *time.Time
	Adjusted     *bool
	AfterID      *int64
	Limit        int
}

// MovementRow is one ledger entry with the student it belongs to and whether
// it is an adjustment or a correction rather than a fresh award or spend.
type MovementRow struct {
	domain.LedgerEntry
	WCode    string
	FullName string
	Adjusted bool
}

// Movement returns ledger entries newest first across all students.
// "Adjusted" means the row is a manual adjustment or a correction of an
// earlier row — the global screen's Yes/No filter, made a column here so the
// CSV and the screen can never disagree about it.
func (r *Points) Movement(ctx context.Context, f MovementFilter) ([]MovementRow, error) {
	if f.Limit <= 0 {
		f.Limit = 100
	}
	if f.Limit > 10000 {
		f.Limit = 10000
	}
	// S16: AfterID is the public numeric cursor (the last row's id). It is
	// resolved to that row's immutable (created_at, id) pair, independent
	// of the mutable filters, and paging compares the whole tuple —
	// filtering by id alone skips rows whenever id order and timestamp
	// order disagree (backfilled rows ordered 10, 4, 8 by time).
	var cursorCreatedAt *time.Time
	var cursorID *int64
	if f.AfterID != nil {
		var createdAt time.Time
		err := r.db.QueryRow(ctx, `select created_at from points_ledger where id = $1`, *f.AfterID).Scan(&createdAt)
		if IsNotFound(err) {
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
		select l.id, l.student_id, s.wcode, s.full_name, l.points, l.origin,
		       l.campaign_id, coalesce(cam.name, ''),
		       l.course_id, coalesce(co.name, ''),
		       l.session_id,
		       l.reward_id, coalesce(rw.name, ''),
		       l.redemption_id,
		       l.description, l.corrects_entry_id,
		       l.actor_id, coalesce(u.full_name, ''),
		       l.created_at,
		       (l.corrects_entry_id is not null or l.origin = 'adjustment') as adjusted
		`, `from points_ledger l
		join students s on s.id = l.student_id
		left join campaigns cam on cam.id = l.campaign_id
		left join courses co on co.id = l.course_id
		left join rewards rw on rw.id = l.reward_id
		left join users u on u.id = l.actor_id
		where ($1 = '' or s.wcode ilike '%' || $1 || '%' or s.full_name ilike '%' || $1 || '%')
		  and ($2::bigint is null or l.campaign_id = $2)
		  and ($3::bigint is null or l.course_id = $3)
		  and ($4::timestamptz is null or l.created_at >= $4)
		  and ($5::timestamptz is null or l.created_at < $5)
		  and ($6::boolean is null or ((l.corrects_entry_id is not null or l.origin = 'adjustment') = $6))
		  and ($7::timestamptz is null or (l.created_at, l.id) < ($7::timestamptz, $8::bigint))`, `order by l.created_at desc, l.id desc`,
		// Plan against the actual filters. A generic plan can scan every
		// student's history even for the unfiltered first 100 movements.
		f.StudentQuery, f.CampaignID, f.CourseID, f.From, f.To, f.Adjusted, cursorCreatedAt, cursorID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MovementRow, 0, 32)
	for rows.Next() {
		var row MovementRow
		var origin string
		err := rows.Scan(&row.ID, &row.StudentID, &row.WCode, &row.FullName,
			&row.Points, &origin,
			&row.CampaignID, &row.CampaignName,
			&row.CourseID, &row.CourseName,
			&row.SessionID,
			&row.RewardID, &row.RewardName,
			&row.RedemptionID,
			&row.Description, &row.CorrectsEntryID,
			&row.ActorID, &row.ActorName,
			&row.CreatedAt, &row.Adjusted)
		if err != nil {
			return nil, err
		}
		row.Origin = domain.LedgerOrigin(origin)
		out = append(out, row)
	}
	return out, rows.Err()
}

// Balances returns students with their cached balance, for the balances list.
// The balance is the cache column, which the reconcile command keeps honest.
func (r *Points) Balances(ctx context.Context, q string, limit int, page *domain.Page) ([]domain.Student, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 10000 {
		limit = 10000
	}
	rows, err := queryPage(ctx, r.db, page, limit, `
		select `+studentColumns+`,
		       coalesce(b.balance, 0)
		`, `from students s
		left join point_balances b on b.student_id = s.id
		where $1 = ''
		   or s.wcode ilike '%' || $1 || '%'
		   or s.full_name ilike '%' || $1 || '%'
		   or coalesce(s.nickname, '') ilike '%' || $1 || '%'`, `order by coalesce(b.balance, 0) desc, s.full_name, s.id`, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]domain.Student, 0, 32)
	for rows.Next() {
		s, err := scanStudent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
