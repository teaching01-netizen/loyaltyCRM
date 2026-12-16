package service

import (
	"context"
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
	"github.com/warwick/checkin/internal/xlsx"
)

func TestImportOperationClaimsSurviveDetachedContext(t *testing.T) {
	pool := testdb.Open(t)
	fx := newRaceFixture(t, pool, nil)
	db := store.New(pool)
	imp := NewImporter(db, nil, store.NewImports(db), nil, nil)
	ctx := store.WithImportOperation(context.Background(), uuid.New(), []byte("test"))
	if _, _, err := imp.startBatch(ctx, "students", "sheet.xlsx", 2, fx.actor); err != nil {
		t.Fatal(err)
	}
	if _, _, err := imp.startBatch(ctx, "students", "sheet.xlsx", 2, fx.actor); err == nil {
		t.Fatal("duplicate batch accepted")
	}
	if _, _, err := imp.startBatch(ctx, "courses", "sheet.xlsx", 2, fx.actor); err != nil {
		t.Fatal(err)
	}
}

func TestCampaignAwardReplayAndAuditWCode(t *testing.T) {
	pool := testdb.Open(t)
	fx := newRaceFixture(t, pool, nil)
	ctx := context.Background()
	var id int64
	if err := pool.QueryRow(ctx, "insert into campaigns(name,kind,points) values($1,'normal',10) returning id", uuid.NewString()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	op := uuid.New()
	for i := 0; i < 2; i++ {
		if _, err := raceLedger(pool).AwardCampaign(ctx, id, fx.studentID, fx.actor, op); err != nil {
			t.Fatal(err)
		}
	}
	var total int
	if err := pool.QueryRow(ctx, "select sum(points) from points_ledger where student_id=$1", fx.studentID).Scan(&total); err != nil || total != 10 {
		t.Fatalf("replay: %d %v", total, err)
	}
	var wc string
	if err := pool.QueryRow(ctx, "select wcode from students where id=$1", fx.studentID).Scan(&wc); err != nil {
		t.Fatal(err)
	}
	audit := store.NewAudit(pool)
	if err := audit.Write(ctx, pool, &fx.actor.ID, "student.view", "student", fx.studentID.String(), nil, nil); err != nil {
		t.Fatal(err)
	}
	rows, err := audit.List(ctx, store.ListFilter{EntityID: wc})
	if err != nil || len(rows) == 0 || rows[0].WCode != wc || rows[0].EntityID != fx.studentID.String() {
		t.Fatalf("W-code search: %+v %v", rows, err)
	}
}

func TestImportBatchReplaysRefusals(t *testing.T) {
	pool := testdb.Open(t)
	fx := newRaceFixture(t, pool, nil)
	db := store.New(pool)
	imp := NewImporter(db, nil, store.NewImports(db), nil, nil)
	sheet, err := xlsx.Write("Campaigns", [][]string{{"code", "name", "kind", "points"}, {"A", "Example", "normal", "invalid"}})
	if err != nil {
		t.Fatal(err)
	}
	op := uuid.New()
	run := func(digest string) (ImportResult, error) {
		return imp.ImportCampaigns(store.WithImportOperation(context.Background(), op, []byte(digest)), sheet, "test.xlsx", fx.actor)
	}
	first, err := run("original")
	if err != nil || len(first.Failures) != 1 {
		t.Fatalf("initial: %+v %v", first, err)
	}
	again, err := run("original")
	if err != nil || !reflect.DeepEqual(first, again) {
		t.Fatalf("receipt: %+v %v", again, err)
	}
	if _, err := run("changed"); err == nil {
		t.Fatal("changed workbook received another receipt")
	}
}
