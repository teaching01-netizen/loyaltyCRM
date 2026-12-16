package service_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/service"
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
		ph0812 := service.TestPhoneCrypto().Hash("0812345678")
		pe0812, _ := service.TestPhoneCrypto().Encrypt("0812345678")
		if err := pool.QueryRow(ctx, `insert into students (wcode, first_name_en, last_name_en, phone_hash, phone_enc) values ($1, 'Link', $2, $3, $4) returning id`, wcode, tag, ph0812, pe0812).Scan(&id); err != nil {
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
		if err := db.StageBundleRows(ctx, uploadID, files, service.TestPhoneCrypto(), service.SanitizeRichText); err != nil {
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
	entityResult := func(res []store.ApplyEntityResult, entity string) store.ApplyEntityResult {
		for _, r := range res {
			if r.Entity == entity {
				return r
			}
		}
		return store.ApplyEntityResult{Entity: entity, Err: "missing"}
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

	// S12: the seeded live row is app-created (unmapped), so a bundle
	// twin with a new source id applies and is mapped; a rekey of that
	// bundle-applied row is quarantined in preview and blocked in apply.
	ts2 := "2026-12-02T09:00:00Z"
	if _, err := pool.Exec(ctx, `insert into points_ledger (id, student_id, points, origin, description, created_at) values (900701, $1, 15, 'adjustment', 'rekey probe', $2)`, stuB, ts2); err != nil {
		t.Fatal(err)
	}
	res = apply(map[string][][]string{
		"points_ledger.csv": {ledgerRow("900702", stuB.String(), "15", "adjustment", "", "", "rekey probe", "", ts2)},
	})
	if entityErr(res, "ledger") != "" {
		t.Fatalf("bundle twin of unmapped row apply: %+v", res)
	}
	if n := count(`select count(*) from points_ledger where description = 'rekey probe'`); n != 2 {
		t.Fatalf("bundle twin of unmapped row: count=%d, want 2 (both survive)", n)
	}
	if n := count(`select count(*) from mig_ledger_map where source_space = 'bundle' and source_id = 900702 and ledger_id = 900702`); n != 1 {
		t.Fatalf("mapping for 900702: count=%d, want 1", n)
	}
	uploadID := uuid.New()
	rekey := map[string][][]string{
		"points_ledger.csv": {ledgerRow("900703", stuB.String(), "15", "adjustment", "", "", "rekey probe", "", ts2)},
	}
	if err := db.StageBundleRows(ctx, uploadID, rekey, service.TestPhoneCrypto(), service.SanitizeRichText); err != nil {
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
	if n := count(`select count(*) from points_ledger where description = 'rekey probe'`); n != 2 {
		t.Fatalf("rekeyed row applied again: count=%d, want 2", n)
	}
	if n := count(`select count(*) from mig_ledger_map where source_id = 900703`); n != 0 {
		t.Fatalf("rekeyed row mapped: count=%d, want 0", n)
	}

	// S12 exact replay (same id, same tuple) is a harmless no-op, and two
	// intentionally identical adjustments with distinct ids in one bundle
	// both survive.
	apply(map[string][][]string{
		"points_ledger.csv": {ledgerRow("900701", stuB.String(), "15", "adjustment", "", "", "rekey probe", "", ts2)},
	})
	if n := count(`select count(*) from points_ledger where description = 'rekey probe'`); n != 2 {
		t.Fatalf("exact replay doubled: count=%d, want 2", n)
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

	stuC, stuD := mkStudent("C"), mkStudent("D")

	// S09: a staged redemption with no staged spend and no live spend is
	// an orphan and must be rejected (nothing lands).
	res = apply(map[string][][]string{
		"redemptions.csv": {redemptionRow("901101", stuC.String(), "30", "delivered", ts)},
	})
	if entityErr(res, "redemptions") == "" && entityErr(res, "ledger") == "" {
		t.Fatalf("orphan redemption (no spend) must be rejected: %+v", res)
	}
	if n := count(`select count(*) from redemptions where id = 901101`); n != 0 {
		t.Fatalf("orphan redemption landed: %d", n)
	}

	// S09: spend for the wrong student is rejected with its redemption.
	res = apply(map[string][][]string{
		"redemptions.csv":   {redemptionRow("901201", stuC.String(), "25", "delivered", ts)},
		"points_ledger.csv": {ledgerRow("901202", stuD.String(), "-25", "redemption", fmt.Sprint(rewardID), "901201", "wrong student spend", "", ts)},
	})
	if entityErr(res, "ledger") == "" {
		t.Fatalf("wrong-student spend must be rejected: %+v", res)
	}
	if n := count(`select count(*) from redemptions where id = 901201`); n != 0 {
		t.Fatalf("wrong-student pair redemption landed: %d", n)
	}
	if n := count(`select count(*) from points_ledger where id = 901202`); n != 0 {
		t.Fatalf("wrong-student spend landed: %d", n)
	}

	// S09: spend for the wrong amount is rejected with its redemption.
	res = apply(map[string][][]string{
		"redemptions.csv":   {redemptionRow("901301", stuC.String(), "25", "delivered", ts)},
		"points_ledger.csv": {ledgerRow("901302", stuC.String(), "-24", "redemption", fmt.Sprint(rewardID), "901301", "wrong amount spend", "", ts)},
	})
	if entityErr(res, "ledger") == "" {
		t.Fatalf("wrong-amount spend must be rejected: %+v", res)
	}
	if n := count(`select count(*) from redemptions where id = 901301`); n != 0 {
		t.Fatalf("wrong-amount pair redemption landed: %d", n)
	}

	// S10: a correction for a different student than the original is
	// rejected.
	if _, err := pool.Exec(ctx, `insert into points_ledger (id, student_id, points, origin, description, created_at) values (901401, $1, 10, 'adjustment', 'corr orig', $2)`, stuC, ts); err != nil {
		t.Fatal(err)
	}
	res = apply(map[string][][]string{
		"points_ledger.csv": {ledgerRow("901402", stuD.String(), "-10", "adjustment", "", "", "wrong student corr", "901401", ts)},
	})
	if entityErr(res, "ledger") == "" {
		t.Fatalf("wrong-student correction must be rejected: %+v", res)
	}
	if n := count(`select count(*) from points_ledger where id = 901402`); n != 0 {
		t.Fatalf("wrong-student correction landed: %d", n)
	}

	// S10: more than one staged correction for the same original is
	// rejected.
	if _, err := pool.Exec(ctx, `insert into points_ledger (id, student_id, points, origin, description, created_at) values (901501, $1, 10, 'adjustment', 'dup corr orig', $2)`, stuC, ts); err != nil {
		t.Fatal(err)
	}
	res = apply(map[string][][]string{
		"points_ledger.csv": {
			ledgerRow("901502", stuC.String(), "-5", "adjustment", "", "", "dup corr a", "901501", ts),
			ledgerRow("901503", stuC.String(), "-6", "adjustment", "", "", "dup corr b", "901501", ts),
		},
	})
	if entityErr(res, "ledger") == "" {
		t.Fatalf("duplicate corrections must be rejected: %+v", res)
	}
	if n := count(`select count(*) from points_ledger where id in (901502, 901503)`); n != 0 {
		t.Fatalf("duplicate corrections landed: %d", n)
	}

	// S10: a chain of five corrections lands with links intact.
	if _, err := pool.Exec(ctx, `insert into points_ledger (id, student_id, points, origin, description, created_at) values (901601, $1, 10, 'adjustment', 'chain orig', $2)`, stuC, ts); err != nil {
		t.Fatal(err)
	}
	res = apply(map[string][][]string{
		"points_ledger.csv": {
			ledgerRow("901602", stuC.String(), "-10", "adjustment", "", "", "chain1", "901601", ts),
			ledgerRow("901603", stuC.String(), "10", "adjustment", "", "", "chain2", "901602", ts),
			ledgerRow("901604", stuC.String(), "-10", "adjustment", "", "", "chain3", "901603", ts),
			ledgerRow("901605", stuC.String(), "10", "adjustment", "", "", "chain4", "901604", ts),
			ledgerRow("901606", stuC.String(), "-10", "adjustment", "", "", "chain5", "901605", ts),
		},
	})
	if entityErr(res, "ledger") != "" {
		t.Fatalf("chain of 5 corrections apply: %+v", res)
	}
	if n := count(`select count(*) from points_ledger where id between 901602 and 901606`); n != 5 {
		t.Fatalf("chain correction rows live = %d, want 5", n)
	}
	var chainLink *int64
	if err := pool.QueryRow(ctx, `select corrects_entry_id from points_ledger where id = 901606`).Scan(&chainLink); err != nil {
		t.Fatal(err)
	}
	if chainLink == nil || *chainLink != 901605 {
		t.Fatalf("chain5 corrects_entry_id = %v, want 901605", chainLink)
	}

	// S11: rejected and cancelled terminal rows staged with different
	// identity are recorded as conflicts and left unchanged; an exact
	// repeat is a clean no-op.
	for _, seed := range []struct {
		id     int64
		spend  int64
		status string
	}{
		{901701, 901702, "rejected"},
		{901703, 901704, "cancelled"},
	} {
		if _, err := pool.Exec(ctx, `insert into redemptions (id, student_id, reward_id, points, status, reason, created_at, resolved_at) values ($1, $2, $3, 40, $4, case when $4 = 'rejected' then 'no stock' else null end, $5, $5)`, seed.id, stuC, rewardID, seed.status, ts); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `insert into points_ledger (id, student_id, points, origin, reward_id, redemption_id, description, created_at) values ($1, $2, -40, 'redemption', $3, $4, 'terminal spend', $5)`, seed.spend, stuC, rewardID, seed.id, ts); err != nil {
			t.Fatal(err)
		}
	}
	res = apply(map[string][][]string{
		"redemptions.csv": {
			redemptionRow("901701", stuD.String(), "99", "delivered", ts),
			redemptionRow("901703", stuD.String(), "88", "delivered", ts),
		},
	})
	rr := entityResult(res, "redemptions")
	if rr.Err != "" {
		t.Fatalf("terminal-diff apply err = %q, want clean (conflicts recorded separately)", rr.Err)
	}
	if rr.ConflictCount != 2 || len(rr.Conflicts) != 2 {
		t.Fatalf("terminal conflicts = %+v, want count=2 keys=2", rr)
	}
	seen := map[string]bool{}
	for _, k := range rr.Conflicts {
		seen[k] = true
	}
	if !seen["901701"] || !seen["901703"] {
		t.Fatalf("terminal conflict keys = %v, want 901701+901703", rr.Conflicts)
	}
	for _, id := range []int64{901701, 901703} {
		var owner uuid.UUID
		var pts int
		var st string
		if err := pool.QueryRow(ctx, `select student_id, points, status from redemptions where id = $1`, id).Scan(&owner, &pts, &st); err != nil {
			t.Fatal(err)
		}
		if owner != stuC || pts != 40 {
			t.Fatalf("terminal redemption %d mutated: owner=%s pts=%d status=%s", id, owner, pts, st)
		}
	}
	res = apply(map[string][][]string{
		"redemptions.csv": {redemptionRow("901703", stuC.String(), "40", "cancelled", ts)},
	})
	if rr2 := entityResult(res, "redemptions"); rr2.ConflictCount != 0 || len(rr2.Conflicts) != 0 || rr2.Err != "" {
		t.Fatalf("exact terminal repeat must be a clean no-op: %+v", rr2)
	}

	// S12: cross-bundle twins — first copy app-created (unmapped), the
	// bundle twin applies and maps; a second bundle twin (rekey of the
	// bundle-applied row) is blocked; exact replay is a no-op.
	if _, err := pool.Exec(ctx, `insert into points_ledger (id, student_id, points, origin, description, created_at) values (901801, $1, 15, 'adjustment', 'cross twin', $2)`, stuD, ts2); err != nil {
		t.Fatal(err)
	}
	res = apply(map[string][][]string{
		"points_ledger.csv": {ledgerRow("901802", stuD.String(), "15", "adjustment", "", "", "cross twin", "", ts2)},
	})
	if entityErr(res, "ledger") != "" {
		t.Fatalf("cross-bundle twin apply: %+v", res)
	}
	if n := count(`select count(*) from points_ledger where description = 'cross twin'`); n != 2 {
		t.Fatalf("cross twin count = %d, want 2 (both survive)", n)
	}
	if n := count(`select count(*) from mig_ledger_map where source_space = 'bundle' and source_id = 901802 and ledger_id = 901802`); n != 1 {
		t.Fatalf("cross twin mapping: count=%d, want 1", n)
	}
	uploadID2 := uuid.New()
	if err := db.StageBundleRows(ctx, uploadID2, map[string][][]string{
		"points_ledger.csv": {ledgerRow("901803", stuD.String(), "15", "adjustment", "", "", "cross twin", "", ts2)},
	}, service.TestPhoneCrypto(), service.SanitizeRichText); err != nil {
		t.Fatal(err)
	}
	diffs2, err := db.DiffBundle(ctx, uploadID2, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range diffs2 {
		if d.Entity == "ledger" && d.Quarantined != 1 {
			t.Fatalf("second bundle twin diff = %+v, want quarantined=1", d)
		}
	}
	if _, err := db.ApplyBundle(ctx, uploadID2, nil, false); err != nil {
		t.Fatal(err)
	}
	if n := count(`select count(*) from points_ledger where description = 'cross twin'`); n != 2 {
		t.Fatalf("second bundle twin applied: count=%d, want 2", n)
	}
	apply(map[string][][]string{
		"points_ledger.csv": {ledgerRow("901802", stuD.String(), "15", "adjustment", "", "", "cross twin", "", ts2)},
	})
	if n := count(`select count(*) from points_ledger where description = 'cross twin'`); n != 2 {
		t.Fatalf("exact replay doubled: count=%d, want 2", n)
	}

	rw := fmt.Sprint(rewardID)
	res = apply(map[string][][]string{
		"redemptions.csv":   {redemptionRow("920001", stuA.String(), "30", "cancelled", ts)},
		"points_ledger.csv": {ledgerRow("920002", stuA.String(), "-30", "redemption", rw, "920001", "purchase", "", ts), ledgerRow("920003", stuA.String(), "30", "redemption", rw, "920001", "refund", "920002", ts)},
	})
	if entityErr(res, "ledger") != "" || count("select count(*) from points_ledger where redemption_id=920001") != 2 {
		t.Fatalf("refund round trip: %+v", res)
	}
	res = apply(map[string][][]string{
		"redemptions.csv":   {redemptionRow("920004", stuA.String(), "30", "delivered", ts)},
		"points_ledger.csv": {ledgerRow("900401", stuA.String(), "-30", "redemption", rw, "920004", "collision", "", ts)},
	})
	if entityErr(res, "ledger") == "" || count("select count(*) from redemptions where id=920004") != 0 {
		t.Fatal("colliding spend committed")
	}
}
