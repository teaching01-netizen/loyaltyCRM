package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// fakeFilterRepo captures the store filter Points.Movement builds, so the
// From/To hand-off can be asserted without a database.
type fakeFilterRepo struct {
	got   store.MovementFilter
	calls int
}

func (f *fakeFilterRepo) Movement(_ context.Context, flt store.MovementFilter) ([]store.MovementRow, error) {
	f.got, f.calls = flt, f.calls+1
	return []store.MovementRow{{WCode: "W240001", FullName: "Payton Rodboon"}}, nil
}

func (f *fakeFilterRepo) Balances(context.Context, string, int, *domain.Page) ([]domain.Student, error) {
	return nil, nil
}

func (f *fakeFilterRepo) LedgerMonth(context.Context, uuid.UUID, time.Time, time.Time) ([]domain.LedgerEntry, error) {
	return nil, nil
}

func (f *fakeFilterRepo) BalanceDrift(context.Context) (int, error) { return 0, nil }

func TestMovementPassesDateRangeToStore(t *testing.T) {
	loc := timeBangkok(t)
	repo := &fakeFilterRepo{}
	p := NewPoints(nil, repo, nil, nil, loc, nil)
	ctx := context.Background()

	from := time.Date(2026, 1, 1, 0, 0, 0, 0, loc)
	// parseMovementFilter makes "to" the midnight after the named day, so
	// the store's created_at < To includes the whole end day.
	to := time.Date(2026, 2, 1, 0, 0, 0, 0, loc)

	rows, err := p.Movement(ctx, MovementFilter{From: &from, To: &to})
	if err != nil {
		t.Fatalf("Movement: %v", err)
	}
	if len(rows) != 1 || rows[0].WCode != "W240001" {
		t.Fatalf("rows: got %+v, want the store's one row", rows)
	}
	if repo.got.From == nil || !repo.got.From.Equal(from) {
		t.Fatalf("store From: got %v, want %v", repo.got.From, from)
	}
	if repo.got.To == nil || !repo.got.To.Equal(to) {
		t.Fatalf("store To: got %v, want %v", repo.got.To, to)
	}

	// No range: both stay nil so the store query matches everything.
	if _, err := p.Movement(ctx, MovementFilter{}); err != nil {
		t.Fatalf("Movement(no range): %v", err)
	}
	if repo.got.From != nil || repo.got.To != nil {
		t.Fatalf("store range without a filter range: got (%v, %v), want (nil, nil)", repo.got.From, repo.got.To)
	}

	// An empty or reversed range is a validation error on "to" and never
	// reaches the store.
	calls := repo.calls
	_, err = p.Movement(ctx, MovementFilter{From: &from, To: &from})
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeValidation || e.Fields["to"] == "" {
		t.Fatalf("empty range error: got %v, want VALIDATION on to", err)
	}
	if repo.calls != calls {
		t.Fatalf("invalid range reached the store: calls %d -> %d", calls, repo.calls)
	}
}
