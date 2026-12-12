package service

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// failDeliverRepo delegates to the real store repo but can inject a read
// failure for one redemption, simulating the mid-batch fault of S13.
type failDeliverRepo struct {
	real    *store.Rewards
	failID  int64
	failErr error
}

func (f *failDeliverRepo) List(ctx context.Context, q string, limit int) ([]store.Reward, error) {
	return f.real.List(ctx, q, limit)
}
func (f *failDeliverRepo) Queue(ctx context.Context, flt store.RedemptionFilter) ([]store.RedemptionRow, error) {
	return f.real.Queue(ctx, flt)
}
func (f *failDeliverRepo) RedemptionByID(ctx context.Context, q store.Querier, id int64) (store.RedemptionRow, error) {
	if id == f.failID && f.failErr != nil {
		return store.RedemptionRow{}, f.failErr
	}
	return f.real.RedemptionByID(ctx, q, id)
}
func (f *failDeliverRepo) SetRedemptionStatus(ctx context.Context, q store.Querier, id int64, status domain.RedemptionStatus, reason string, actorID *uuid.UUID) error {
	return f.real.SetRedemptionStatus(ctx, q, id, status, reason, actorID)
}
func (f *failDeliverRepo) EnsureDeliveryOperation(ctx context.Context, q store.Querier, op, actor uuid.UUID, kind, hash string) (string, error) {
	return f.real.EnsureDeliveryOperation(ctx, q, op, actor, kind, hash)
}
func (f *failDeliverRepo) DeliveryTargetOutcome(ctx context.Context, q store.Querier, op, actor uuid.UUID, redemptionID int64, kind string) (string, bool, error) {
	return f.real.DeliveryTargetOutcome(ctx, q, op, actor, redemptionID, kind)
}
func (f *failDeliverRepo) InsertDeliveryTarget(ctx context.Context, q store.Querier, op, actor uuid.UUID, redemptionID int64, kind, outcome string) error {
	return f.real.InsertDeliveryTarget(ctx, q, op, actor, redemptionID, kind, outcome)
}

// S13: a failure on row two preserves row one's committed receipt, marks
// row two UNRESOLVED (never silently dropped), and a retry with the same
// operation id completes it exactly once.
func TestStaffProbePartialDelivery(t *testing.T) {
	pool := testdb.Open(t)
	db := store.New(pool)
	ctx := context.Background()
	tag := uuid.NewString()[:8]

	var actorID, studentID uuid.UUID
	if err := pool.QueryRow(ctx, `insert into users (email, full_name, password_hash, role_id)
		select $1, 'Deliver Actor', 'x', id from roles order by id limit 1 returning id`, "deliver-"+tag+"@test.local").Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	wcode := fmt.Sprintf("W%06d", uuid.New().ID()%1000000)
	if err := pool.QueryRow(ctx, `insert into students (wcode, first_name_en, last_name_en, phone) values ($1, 'Deliver', 'Kid', '0812345678') returning id`, wcode).Scan(&studentID); err != nil {
		t.Fatal(err)
	}
	var rewardID int64
	if err := pool.QueryRow(ctx, `insert into rewards (name, points, starts_on, ends_on) values ('Deliver reward ' || $1, 10, '2026-01-01', '2027-12-31') returning id`, tag).Scan(&rewardID); err != nil {
		t.Fatal(err)
	}
	ids := make([]int64, 3)
	for i := range ids {
		if err := pool.QueryRow(ctx, `insert into redemptions (student_id, reward_id, points, status) values ($1, $2, 10, 'awaiting') returning id`, studentID, rewardID).Scan(&ids[i]); err != nil {
			t.Fatal(err)
		}
	}
	actor := domain.User{ID: actorID}
	fake := &failDeliverRepo{real: db.Rewards(), failID: ids[1], failErr: errors.New("injected read failure")}
	svc := NewRewards(db, fake, nil)

	op := uuid.New()
	out, err := svc.Deliver(ctx, ids, actor, op)
	if err != nil {
		t.Fatalf("deliver with mid-batch failure: %v", err)
	}
	if len(out.Done) != 2 {
		t.Fatalf("done = %v, want rows 1 and 3 committed", out.Done)
	}
	if len(out.Failed) != 1 || out.Failed[0].Code != "UNRESOLVED" || out.Failed[0].ID != fmt.Sprint(ids[1]) {
		t.Fatalf("failed = %+v, want one UNRESOLVED for row 2", out.Failed)
	}
	status := func(id int64) string {
		var s string
		if err := pool.QueryRow(ctx, `select status from redemptions where id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if status(ids[0]) != "delivered" || status(ids[1]) != "awaiting" || status(ids[2]) != "delivered" {
		t.Fatalf("statuses after partial: %s %s %s", status(ids[0]), status(ids[1]), status(ids[2]))
	}

	// Retry with the same operation id and the fault cleared: all three
	// report delivered, each flip audited exactly once.
	fake.failErr = nil
	out, err = svc.Deliver(ctx, ids, actor, op)
	if err != nil || len(out.Done) != 3 || len(out.Failed) != 0 {
		t.Fatalf("retry: out=%+v err=%v, want all delivered", out, err)
	}
	var audits int
	if err := pool.QueryRow(ctx, `select count(*) from audit_log where action = 'redemption.deliver' and entity_id = any($1)`, []string{fmt.Sprint(ids[0]), fmt.Sprint(ids[1]), fmt.Sprint(ids[2])}).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if audits != 3 {
		t.Fatalf("deliver audits = %d, want exactly 3 (one per row)", audits)
	}

	// A new operation over an already-delivered row is refused, as before.
	out, err = svc.Deliver(ctx, []int64{ids[0]}, actor, uuid.New())
	if err != nil || len(out.Done) != 0 || len(out.Failed) != 1 || out.Failed[0].Code != "NOT_AWAITING" {
		t.Fatalf("new-op redeliver: out=%+v err=%v, want NOT_AWAITING refusal", out, err)
	}
}

// S16: movement pages by the (created_at, id) tuple. Rows inserted with
// ids and timestamps in opposite order (i1@09:00, i2@08:00, i3@10:00)
// page as i3, i1, i2 with no skip and no repeat.
func TestStaffProbeMovementTupleCursor(t *testing.T) {
	pool := testdb.Open(t)
	db := store.New(pool)
	ctx := context.Background()

	wcode := fmt.Sprintf("W%06d", uuid.New().ID()%1000000)
	var studentID uuid.UUID
	if err := pool.QueryRow(ctx, `insert into students (wcode, first_name_en, last_name_en, phone) values ($1, 'Cursor', 'Kid', '0812345678') returning id`, wcode).Scan(&studentID); err != nil {
		t.Fatal(err)
	}
	marker := "cursorprobe-" + uuid.NewString()[:8]
	insert := func(desc, ts string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `insert into points_ledger (student_id, points, origin, description, created_at) values ($1, 5, 'adjustment', $2, $3) returning id`, studentID, marker+desc, ts).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	i1 := insert(":a", "2026-12-01T09:00:00Z")
	i2 := insert(":b", "2026-12-01T08:00:00Z")
	i3 := insert(":c", "2026-12-01T10:00:00Z")

	pts := db.Points()
	page1, err := pts.Movement(ctx, store.MovementFilter{StudentQuery: wcode, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page1) != 2 || page1[0].ID != i3 || page1[1].ID != i1 {
		t.Fatalf("page1 = %v, want [%d %d]", []int64{page1ID(page1, 0), page1ID(page1, 1)}, i3, i1)
	}
	after := page1[1].ID
	page2, err := pts.Movement(ctx, store.MovementFilter{StudentQuery: wcode, AfterID: &after, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page2) != 1 || page2[0].ID != i2 {
		t.Fatalf("page2 = %v rows, want only %d (id-only cursor skipped it)", page2, i2)
	}

	// The anchor resolves independently of filters: a campaign filter
	// that excludes the anchor row still pages (empty), never errors.
	bogus := int64(4242424242)
	none, err := pts.Movement(ctx, store.MovementFilter{CampaignID: &bogus, AfterID: &after, Limit: 2})
	if err != nil || len(none) != 0 {
		t.Fatalf("anchor-independent page: rows=%d err=%v, want 0 rows no error", len(none), err)
	}
	// A cursor naming no ledger row is invalid, loudly.
	missing := int64(999999999)
	if _, err := pts.Movement(ctx, store.MovementFilter{AfterID: &missing, Limit: 2}); !errors.Is(err, store.ErrInvalidCursor) {
		t.Fatalf("missing cursor err = %v, want ErrInvalidCursor", err)
	}
}

func page1ID(rows []store.MovementRow, i int) int64 {
	if i < len(rows) {
		return rows[i].ID
	}
	return -1
}
