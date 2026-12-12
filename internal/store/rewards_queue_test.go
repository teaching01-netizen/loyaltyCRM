package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/testdb"
)

// Finding 12: queue pagination orders by (created_at, id) but the old cursor
// filtered by id alone (rd.id > after). When id order and created_at order
// disagree (imported/backdated rows), pages skip or repeat rows. The cursor
// stays a numeric redemption id publicly, but must resolve to that row's
// (created_at, id) tuple and page by tuple comparison.

func queueCursorStudentReward(t *testing.T, pool *pgxpool.Pool) (uuid.UUID, int64) {
	t.Helper()
	ctx := context.Background()
	tag := uuid.NewString()[:8]
	if _, err := pool.Exec(ctx, `create sequence if not exists test_wcode_seq`); err != nil {
		t.Fatalf("wcode sequence: %v", err)
	}
	var seq int64
	if err := pool.QueryRow(ctx, `select nextval('test_wcode_seq')`).Scan(&seq); err != nil {
		t.Fatalf("wcode nextval: %v", err)
	}
	var studentID uuid.UUID
	if err := pool.QueryRow(ctx, `
		insert into students (wcode, first_name_en, last_name_en)
		values ($1, 'Queue', $2) returning id`, fmt.Sprintf("W%06d", seq%1000000), tag).Scan(&studentID); err != nil {
		t.Fatalf("student: %v", err)
	}
	var rewardID int64
	if err := pool.QueryRow(ctx, `
		insert into rewards (name, points, starts_on, ends_on, is_active)
		values ('Queue cursor reward ' || $1, 10, current_date - 1, current_date + 30, true)
		returning id`, tag).Scan(&rewardID); err != nil {
		t.Fatalf("reward: %v", err)
	}
	return studentID, rewardID
}

func queueCursorInsert(t *testing.T, pool *pgxpool.Pool, studentID uuid.UUID, rewardID int64, createdAt time.Time, status string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(), `
		insert into redemptions (student_id, reward_id, points, status, created_at)
		values ($1, $2, 10, $3, $4) returning id`, studentID, rewardID, status, createdAt).Scan(&id); err != nil {
		t.Fatalf("redemption: %v", err)
	}
	return id
}

func queueCursorIDs(rows []RedemptionRow) []int64 {
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

func queueCursorEqual(t *testing.T, what string, got, want []int64) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got ids %v, want %v", what, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s: got ids %v, want %v", what, got, want)
		}
	}
}

// walkQueue follows next cursors at pageSize until an empty page, returning
// every id seen in order. The empty final page is part of the walk.
func walkQueue(t *testing.T, q *Rewards, f RedemptionFilter, pageSize int) []int64 {
	t.Helper()
	ctx := context.Background()
	var got []int64
	var after *int64
	for i := 0; i < 50; i++ {
		page := f
		page.AfterID = after
		page.Limit = pageSize
		rows, err := q.Queue(ctx, page)
		if err != nil {
			t.Fatalf("queue page after %v: %v", after, err)
		}
		if len(rows) == 0 {
			return got
		}
		got = append(got, queueCursorIDs(rows)...)
		last := rows[len(rows)-1].ID
		after = &last
	}
	t.Fatalf("queue walk did not terminate within 50 pages, got %v", got)
	return got
}

func TestQueueCursorInvertedCreationAndTies(t *testing.T) {
	pool := testdb.Open(t)
	studentID, rewardID := queueCursorStudentReward(t, pool)
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	// Ids rise in insertion order while created_at goes backwards, with a
	// timestamp tie between the second and fourth inserted rows.
	r1 := queueCursorInsert(t, pool, studentID, rewardID, base.Add(3*time.Hour), "awaiting")
	r2 := queueCursorInsert(t, pool, studentID, rewardID, base, "awaiting")
	r3 := queueCursorInsert(t, pool, studentID, rewardID, base.Add(time.Hour), "awaiting")
	r4 := queueCursorInsert(t, pool, studentID, rewardID, base, "awaiting")
	// Tuple order (created_at, id): r2, r4 (tie at base, id order), r3, r1.
	want := []int64{r2, r4, r3, r1}

	q := NewRewards(pool)
	// One row at a time across the tie and the inverted segment.
	got := walkQueue(t, q, RedemptionFilter{RewardID: &rewardID}, 1)
	queueCursorEqual(t, "page-size-1 walk", got, want)
	// Two at a time: the boundary falls inside the r2/r4 tie.
	got = walkQueue(t, q, RedemptionFilter{RewardID: &rewardID}, 2)
	queueCursorEqual(t, "page-size-2 walk", got, want)

	// Final page after the last tuple row is empty, not an error.
	rows, err := q.Queue(context.Background(), RedemptionFilter{RewardID: &rewardID, AfterID: &r1, Limit: 10})
	if err != nil {
		t.Fatalf("queue after last row: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("queue after last row: got %v, want empty", queueCursorIDs(rows))
	}
}

func TestQueueCursorStatusChangeBetweenPages(t *testing.T) {
	pool := testdb.Open(t)
	studentID, rewardID := queueCursorStudentReward(t, pool)
	ctx := context.Background()
	base := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	// Insertion (id) order is the reverse of created_at order.
	s1 := queueCursorInsert(t, pool, studentID, rewardID, base.Add(5*time.Hour), "awaiting")
	s2 := queueCursorInsert(t, pool, studentID, rewardID, base.Add(4*time.Hour), "awaiting")
	s3 := queueCursorInsert(t, pool, studentID, rewardID, base.Add(3*time.Hour), "awaiting")
	s4 := queueCursorInsert(t, pool, studentID, rewardID, base.Add(2*time.Hour), "awaiting")
	s5 := queueCursorInsert(t, pool, studentID, rewardID, base, "awaiting")
	q := NewRewards(pool)
	awaiting := domain.RedemptionAwaiting

	rows, err := q.Queue(ctx, RedemptionFilter{Status: &awaiting, RewardID: &rewardID, Limit: 2})
	if err != nil {
		t.Fatalf("page 1: %v", err)
	}
	queueCursorEqual(t, "page 1", queueCursorIDs(rows), []int64{s5, s4})

	// Between pages the boundary row (s4) and the next row (s3) are
	// delivered. The cursor must still anchor on s4's immutable
	// (created_at, id) even though s4 no longer matches the awaiting
	// filter, and the still-awaiting stable rows follow exactly once.
	if _, err := pool.Exec(ctx, `update redemptions set status = 'delivered' where id = $1`, s4); err != nil {
		t.Fatalf("deliver boundary: %v", err)
	}
	if _, err := pool.Exec(ctx, `update redemptions set status = 'delivered' where id = $1`, s3); err != nil {
		t.Fatalf("deliver next: %v", err)
	}
	rows, err = q.Queue(ctx, RedemptionFilter{Status: &awaiting, RewardID: &rewardID, AfterID: &s4, Limit: 2})
	if err != nil {
		t.Fatalf("page 2: %v", err)
	}
	queueCursorEqual(t, "page 2", queueCursorIDs(rows), []int64{s2, s1})

	rows, err = q.Queue(ctx, RedemptionFilter{Status: &awaiting, RewardID: &rewardID, AfterID: &s1, Limit: 2})
	if err != nil {
		t.Fatalf("final page: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("final page: got %v, want empty", queueCursorIDs(rows))
	}
}

func TestQueueCursorInvalidCursor(t *testing.T) {
	pool := testdb.Open(t)
	_, rewardID := queueCursorStudentReward(t, pool)
	q := NewRewards(pool)
	// Invalid-cursor semantics: a numeric after id that names no redemption
	// row cannot be resolved to a (created_at, id) boundary, so Queue
	// returns an error rather than guessing a position (which would either
	// restart the walk and duplicate rows, or hide rows after an invented
	// boundary). A valid final row, by contrast, pages to empty above.
	bogus := int64(9223372036854775807)
	rows, err := q.Queue(context.Background(), RedemptionFilter{RewardID: &rewardID, AfterID: &bogus, Limit: 10})
	if !errors.Is(err, ErrInvalidCursor) {
		t.Fatalf("queue with bogus cursor: got ids %v err %v; want ErrInvalidCursor", queueCursorIDs(rows), err)
	}
}

func TestQueueCursorFilteredExportOrdering(t *testing.T) {
	pool := testdb.Open(t)
	studentID, rewardID := queueCursorStudentReward(t, pool)
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	e1 := queueCursorInsert(t, pool, studentID, rewardID, base.Add(2*time.Hour), "awaiting")
	e2 := queueCursorInsert(t, pool, studentID, rewardID, base, "awaiting")
	e3 := queueCursorInsert(t, pool, studentID, rewardID, base.Add(time.Hour), "awaiting")
	// The CSV export path (service ExportQueue) is this same Queue with the
	// export limit and no cursor, so it must emit the same tuple order the
	// paged screen walks.
	q := NewRewards(pool)
	awaiting := domain.RedemptionAwaiting
	rows, err := q.Queue(context.Background(), RedemptionFilter{Status: &awaiting, RewardID: &rewardID, Limit: 10000})
	if err != nil {
		t.Fatalf("export queue: %v", err)
	}
	queueCursorEqual(t, "filtered export order", queueCursorIDs(rows), []int64{e2, e3, e1})
}
