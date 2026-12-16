package store_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

func TestNumberedStaffPages(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Open(t)
	db := store.New(pool)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	term := "รางวัล" + uuid.NewString()[:8]
	_, err = tx.Exec(ctx, `insert into rewards (name,points,starts_on,ends_on)
 select $1::text || i, 10, current_date, current_date+1 from generate_series(1,11) i`, term+"ABC")
	if err != nil {
		t.Fatal(err)
	}
	page := &domain.Page{Number: 2}
	rewards := store.NewRewards(tx)
	rows, err := rewards.List(ctx, term+"abc", 10, page)
	if err != nil || page.Total != 11 || len(rows) != 1 || rows[0].Name != term+"ABC11" {
		t.Fatalf("last page: total=%d rows=%v err=%v", page.Total, rows, err)
	}
	page.Number = 3
	rows, err = rewards.List(ctx, term, 10, page)
	if err != nil || page.Total != 11 || len(rows) != 0 {
		t.Fatalf("past end: total=%d rows=%v err=%v", page.Total, rows, err)
	}
	// Exercise the count and row queries for each distinct filter signature.
	if _, err = db.Students().Search(ctx, term, 10, page); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Points().Balances(ctx, term, 10, page); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Points().Movement(ctx, store.MovementFilter{StudentQuery: term, Page: page, Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Rewards().Queue(ctx, store.RedemptionFilter{Query: term, Page: page, Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Audit().List(ctx, store.ListFilter{EntityID: term, Page: page, Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.JobHistory(ctx, 10, term, page); err != nil {
		t.Fatal(err)
	}
	f := store.CourseListFilter{Page: page, Query: term, Live: true, Limit: 10}
	if _, err = db.Courses().List(ctx, f); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Courses().Count(ctx, f); err != nil {
		t.Fatal(err)
	}
}
