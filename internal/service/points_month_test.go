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

// fakeMonthRepo captures the instant range Points asks the store for, so
// the month window can be asserted without a database.
type fakeMonthRepo struct {
	from, to time.Time
	gotID    uuid.UUID
	calls    int
	entries  []domain.LedgerEntry
	err      error
}

func (f *fakeMonthRepo) Movement(context.Context, store.MovementFilter) ([]store.MovementRow, error) {
	return nil, nil
}

func (f *fakeMonthRepo) Balances(context.Context, string, int, *domain.Page) ([]domain.Student, error) {
	return nil, nil
}

func (f *fakeMonthRepo) LedgerMonth(_ context.Context, id uuid.UUID, from, to time.Time) ([]domain.LedgerEntry, error) {
	f.gotID, f.from, f.to, f.calls = id, from, to, f.calls+1
	return f.entries, f.err
}

func (f *fakeMonthRepo) BalanceDrift(context.Context) (int, error) { return 0, nil }

// monthPointsService builds Points over the fake repo, in Bangkok, with
// the clock pinned in UTC at a moment that is already February in Bangkok
// (2026-01-31T23:30Z is 2026-02-01T06:30+07:00). The month window must
// follow Bangkok, not the host's zone.
func monthPointsService(t *testing.T, repo *fakeMonthRepo) *Points {
	t.Helper()
	p := NewPoints(nil, repo, nil, nil, timeBangkok(t), nil)
	p.now = func() time.Time { return time.Date(2026, 1, 31, 23, 30, 0, 0, time.UTC) }
	return p
}

func TestEntriesForMonthHostZoneIndependence(t *testing.T) {
	id := uuid.New()
	repo := &fakeMonthRepo{entries: []domain.LedgerEntry{{Points: 7}}}
	p := monthPointsService(t, repo)
	ctx := context.Background()

	// Empty month: the current month in Bangkok, not in the clock's UTC.
	got, err := p.EntriesForMonth(ctx, id, "")
	if err != nil {
		t.Fatalf("EntriesForMonth(\"\"): %v", err)
	}
	if got.Month != "2026-02" {
		t.Fatalf("empty month: got %q, want %q (Bangkok month of 2026-01-31T23:30Z)", got.Month, "2026-02")
	}
	if len(got.Months) != 6 || got.Months[0] != "2026-02" {
		t.Fatalf("months: got %v, want 6 entries starting 2026-02", got.Months)
	}
	if len(got.Entries) != 1 || got.Entries[0].Points != 7 {
		t.Fatalf("entries: got %+v, want the store's one 7-point entry", got.Entries)
	}
	wantFrom := time.Date(2026, 1, 31, 17, 0, 0, 0, time.UTC) // 2026-02-01T00:00+07:00
	wantTo := time.Date(2026, 2, 28, 17, 0, 0, 0, time.UTC)   // 2026-03-01T00:00+07:00
	if repo.gotID != id || !repo.from.Equal(wantFrom) || !repo.to.Equal(wantTo) {
		t.Fatalf("store range: got (%s, %s, %s), want (%s, %s, %s)",
			repo.gotID, repo.from.UTC().Format(time.RFC3339), repo.to.UTC().Format(time.RFC3339),
			id, wantFrom.Format(time.RFC3339), wantTo.Format(time.RFC3339))
	}

	// Explicit month: its own Bangkok window, same recent-months control.
	got, err = p.EntriesForMonth(ctx, id, "2025-12")
	if err != nil {
		t.Fatalf("EntriesForMonth(2025-12): %v", err)
	}
	if got.Month != "2025-12" || len(got.Months) != 6 || got.Months[0] != "2026-02" {
		t.Fatalf("explicit month: got month=%q months=%v, want 2025-12 with control starting 2026-02", got.Month, got.Months)
	}
	wantFrom = time.Date(2025, 11, 30, 17, 0, 0, 0, time.UTC)
	wantTo = time.Date(2025, 12, 31, 17, 0, 0, 0, time.UTC)
	if !repo.from.Equal(wantFrom) || !repo.to.Equal(wantTo) {
		t.Fatalf("store range for 2025-12: got (%s, %s), want (%s, %s)",
			repo.from.UTC().Format(time.RFC3339), repo.to.UTC().Format(time.RFC3339),
			wantFrom.Format(time.RFC3339), wantTo.Format(time.RFC3339))
	}

	// Invalid month: a field validation on "month", and the store is
	// never asked.
	calls := repo.calls
	_, err = p.EntriesForMonth(ctx, id, "2026-13")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeValidation || e.Fields["month"] != "That month is not valid." {
		t.Fatalf("invalid month error: got %v, want VALIDATION on month", err)
	}
	if repo.calls != calls {
		t.Fatalf("invalid month reached the store: calls %d -> %d", calls, repo.calls)
	}

	// Store failure: reported as internal, not disguised as validation.
	repo.err = errors.New("boom")
	_, err = p.EntriesForMonth(ctx, id, "2026-02")
	if !errors.As(err, &e) || e.Code != errs.CodeInternal {
		t.Fatalf("store error: got %v, want INTERNAL", err)
	}
}
