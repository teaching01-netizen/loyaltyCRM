package service_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/store"
)

// Linked bundle integrity (S09-S12) against a real database: a redemption
// and its spend land together or not at all, corrections insert with
// their original reference (never an UPDATE), terminal redemptions are
// frozen, and a re-keyed ledger copy is quarantined instead of applied.
func TestStaffProbeLinkedBundleIntegrity(t *testing.T) {
	pool := openIsolatedMigDB(t)
	db := store.New(pool)
	ctx := context.Background()

	mkStudent := func(tag string) uuid.UUID {
		var id uuid.UUID
		wcode := fmt.Sprintf("W%06d", uuid.New().ID()%1000000)
		if err := pool.QueryRow(ctx, `insert into students (wcode, first_name_en, last_name_en, phone) values ($1, 'Link', $2, '0812345678') returning id`, wcode, tag).Scan(&id); err != nil {
			t.Fatalf("student %s: %v", tag, err)
		}
		if _, err := pool.Exec(ctx, `insert into point_balances (student_id, balance) values ($1, 0) on conflict do nothing`, id); err != nil {
			t.Fatalf("balance row %s: %v", tag, err)
		}
		return id
	}
	stuA, stuB := mkStudent("A"), mkStudent("B")

	var rewardID int64
	if err := pool.QueryRow(ctx, `insert into rewards (name, points, starts_on, ends_on) values ('Link reward', 30, '2026-01-01', '2027-12-31') returning id`).Scan(&rewardID); err != nil {
		t.Fatalf("reward seed: %v", err)
	}

	// ledgerRow builds one stg_ledger row in BundleSpecs column order.
	ledgerRow := func(id, student, points, origin, reward, redemption, desc, corrects, ts string) []string {
		return []string{id, student, points, origin, "", "", "", reward, redemption, desc, "", corrects, "", ts}
	}
	redemptionRow := func(id, student, points, status, ts string) []string {
		return []string{id, student, fmt.Sprint(rewardID), points, status, "", ts, ts, ""}
	}
	apply := func(files map[string][][]string) []store.ApplyEntityResult {
		uploadID := uuid.New()
		if err := db.StageBundleRows(ctx, uploadID, files); err != nil {
			t.Fatalf("stage: %v", err)
		}
		res, err := db.ApplyBundle(ctx, uploadID, nil, false)
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		return res
	}
	entityErr := func(res []store.ApplyEntityResult, entity string) string {
		for _, r := range res {
			if r.Entity == entity {
				return r.Err
			}
		}
		return "missing"
	}
	count := func(q string, args ...any) int {
		var n int
		if err := pool.QueryRow(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("count %q: %v", q, err)
		}
		return n
	}
	ts := "2026-12-01T10:00:00Z"

	// Seed stuA with +30 so the spend lands on a zero floor.
	if _, err := pool.Exec(ctx, `insert into points_ledger (student_id, points, origin, description, created_at) values ($1, 30, 'adjustment', 'seed credit', $2)`, stuA, ts); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `update point_balances set balance = 30 where student_id = $1`, stuA); err != nil {
		t.Fatal(err)
	}

	// S09 good pair: redemption + spend land together.
	res := apply(map[string][][]string{
		"redemptions.csv":   {redemptionRow("900101", stuA.String(), "30", "delivered", ts)},
		"points_ledger.csv": {ledgerRow("900102", stuA.String(), "-30", "redemption", fmt.Sprint(rewardID), "900101", "spend", "", ts)},
	})
	if entityErr(res, "redemptions") != "" || entityErr(res, "ledger") != "" {
		t.Fatalf("linked pair apply errors: %+v", res)
	}
	if n := count(`select count(*) from redemptions where id = 900101`); n != 1 {
		t.Fatalf("redemption live = %d, want 1", n)
	}
	if n := count(`select count(*) from points_ledger where id = 900102 and redemption_id = 900101`); n != 1 {
		t.Fatalf("spend live = %d, want 1", n)
	}
	if n := count(`select balance from point_balances where student_id = $1`, stuA); n != 0 {
		t.Fatalf("balance after spend = %d, want 0", n)
	}

	// S09 bad pair: the spend cannot land (zero points guard), so the
	// redemption must roll back with it — no half-committed pair.
	res = apply(map[string][][]string{
		"redemptions.csv":   {redemptionRow("900201", stuA.String(), "20", "delivered", ts)},
		"points_ledger.csv": {ledgerRow("900202", stuA.String(), "0", "redemption", fmt.Sprint(rewardID), "900201", "bad spend", "", ts)},
	})
	if entityErr(res, "ledger") == "" {
		t.Fatalf("bad linked pair must be rejected: %+v", res)
	}
	if n := count(`select count(*) from redemptions where id = 900201`); n != 0 {
		t.Fatalf("orphan redemption committed: %d, want 0", n)
	}

	// S10 corrections: original seeded live, bundle carries a correction
	// and a correction of that correction. Both insert with their
	// reference intact; no UPDATE ever touches the original.
	if _, err := pool.Exec(ctx, `insert into points_ledger (id, student_id, points, origin, description, created_at) values (900401, $1, 10, 'adjustment', 'orig', $2)`, stuA, ts); err != nil {
		t.Fatal(err)
	}
	res = apply(map[string][][]string{
		"points_ledger.csv": {
			ledgerRow("900402", stuA.String(), "-10", "adjustment", "", "", "corr1", "900401", ts),
			ledgerRow("900403", stuA.String(), "3", "adjustment", "", "", "corr2", "900402", ts),
		},
	})
	if entityErr(res, "ledger") != "" {
		t.Fatalf("corrections apply: %+v", res)
	}
	var correctsID *int64
	if err := pool.QueryRow(ctx, `select corrects_entry_id from points_ledger where id = 900403`).Scan(&correctsID); err != nil {
		t.Fatal(err)
	}
	if correctsID == nil || *correctsID != 900402 {
		t.Fatalf("corr2 corrects_entry_id = %v, want 900402", correctsID)
	}
	if n := count(`select balance from point_balances where student_id = $1`, stuA); n != 3 {
		t.Fatalf("balance after corrections = %d, want 3", n)
	}

	// S10 missing original: rejected, nothing lands.
	res = apply(map[string][][]string{
		"points_ledger.csv": {ledgerRow("900501", stuA.String(), "5", "adjustment", "", "", "orphan corr", "999999001", ts)},
	})
	if entityErr(res, "ledger") == "" {
		t.Fatalf("missing-original correction must be rejected")
	}
	if n := count(`select count(*) from points_ledger where id = 900501`); n != 0 {
		t.Fatalf("orphan correction landed: %d", n)
	}

	// S11 terminal freeze: a delivered redemption re-staged under a
	// different student/amount must not mutate.
	if _, err := pool.Exec(ctx, `insert into redemptions (id, student_id, reward_id, points, status, created_at, resolved_at) values (900601, $1, $2, 30, 'delivered', $3, $3)`, stuA, rewardID, ts); err != nil {
		t.Fatal(err)
	}
	apply(map[string][][]string{
		"redemptions.csv": {redemptionRow("900601", stuB.String(), "99", "delivered", ts)},
	})
	var owner uuid.UUID
	var pts int
	if err := pool.QueryRow(ctx, `select student_id, points from redemptions where id = 900601`).Scan(&owner, &pts); err != nil {
		t.Fatal(err)
	}
	if owner != stuA || pts != 30 {
		t.Fatalf("terminal redemption mutated: owner=%s pts=%d, want stuA/30", owner, pts)
	}

	// S12 re-keyed copy: same business tuple, different source id.
	// Preview quarantines it and apply does not double-apply it.
	ts2 := "2026-12-02T09:00:00Z"
	if _, err := pool.Exec(ctx, `insert into points_ledger (id, student_id, points, origin, description, created_at) values (900701, $1, 15, 'adjustment', 'rekey probe', $2)`, stuB, ts2); err != nil {
		t.Fatal(err)
	}
	uploadID := uuid.New()
	rekey := map[string][][]string{
		"points_ledger.csv": {ledgerRow("900702", stuB.String(), "15", "adjustment", "", "", "rekey probe", "", ts2)},
	}
	if err := db.StageBundleRows(ctx, uploadID, rekey); err != nil {
		t.Fatal(err)
	}
	diffs, err := db.DiffBundle(ctx, uploadID, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range diffs {
		if d.Entity == "ledger" && d.Quarantined != 1 {
			t.Fatalf("rekeyed row diff = %+v, want quarantined=1", d)
		}
	}
	if _, err := db.ApplyBundle(ctx, uploadID, nil, false); err != nil {
		t.Fatal(err)
	}
	if n := count(`select count(*) from points_ledger where description = 'rekey probe'`); n != 1 {
		t.Fatalf("rekeyed row applied again: count=%d, want 1", n)
	}

	// S12 exact replay (same id, same tuple) is a harmless no-op, and two
	// intentionally identical adjustments with distinct ids in one bundle
	// both survive.
	apply(map[string][][]string{
		"points_ledger.csv": {ledgerRow("900701", stuB.String(), "15", "adjustment", "", "", "rekey probe", "", ts2)},
	})
	if n := count(`select count(*) from points_ledger where description = 'rekey probe'`); n != 1 {
		t.Fatalf("exact replay doubled: count=%d, want 1", n)
	}
	apply(map[string][][]string{
		"points_ledger.csv": {
			ledgerRow("900801", stuB.String(), "7", "adjustment", "", "", "twin probe", "", ts2),
			ledgerRow("900802", stuB.String(), "7", "adjustment", "", "", "twin probe", "", ts2),
		},
	})
	if n := count(`select count(*) from points_ledger where description = 'twin probe'`); n != 2 {
		t.Fatalf("identical twins in one bundle: count=%d, want 2", n)
	}
}
