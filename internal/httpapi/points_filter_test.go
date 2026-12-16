package httpapi

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
)

// filterPointsSvc captures the MovementFilter the handlers build, so the
// from/to parsing can be asserted at the HTTP seam without a database.
type filterPointsSvc struct {
	got service.MovementFilter

	recipCampaignID int64
	recipAfter      *int64
	recipLimit      int
	recipRows       []service.MovementView

	movementRows []service.MovementView

	balancesRows  []domain.Student
	balancesQuery string
	balancesLimit int

	bulkPresetID int64
	bulkWcodes   []string
	bulkResult   service.BulkAdjustResult
}

func (f *filterPointsSvc) CampaignRecipients(_ context.Context, campaignID int64, afterID *int64, limit int, query string, page *domain.Page) ([]service.MovementView, error) {
	f.recipCampaignID = campaignID
	f.recipAfter = afterID
	f.recipLimit = limit
	return f.recipRows, nil
}

func (f *filterPointsSvc) Movement(_ context.Context, flt service.MovementFilter) ([]service.MovementView, error) {
	f.got = flt
	return f.movementRows, nil
}

func (f *filterPointsSvc) Balances(_ context.Context, q string, limit int, page *domain.Page) ([]domain.Student, error) {
	f.balancesQuery = q
	f.balancesLimit = limit
	return f.balancesRows, nil
}

func (f *filterPointsSvc) BulkAdjustByPreset(_ context.Context, presetID int64, wcodes []string, _ domain.User, _ uuid.UUID) (service.BulkAdjustResult, error) {
	f.bulkPresetID = presetID
	f.bulkWcodes = wcodes
	return f.bulkResult, nil
}

func (f *filterPointsSvc) Presets(context.Context) ([]service.PresetView, error) { return nil, nil }

func (f *filterPointsSvc) CreatePreset(context.Context, string, int32, domain.User) (service.PresetView, error) {
	return service.PresetView{}, nil
}

func (f *filterPointsSvc) DeletePreset(context.Context, int64, domain.User) error { return nil }

func (f *filterPointsSvc) AdjustByPreset(context.Context, uuid.UUID, int64, domain.User, uuid.UUID) (int32, error) {
	return 0, nil
}

func (f *filterPointsSvc) StudentLedger(context.Context, uuid.UUID, string) (service.LedgerView, error) {
	return service.LedgerView{}, nil
}

func filterTestServer(t *testing.T, svc *filterPointsSvc) *Server {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	return &Server{
		Config: &config.Config{Env: "dev", BangkokLocation: loc},
		Points: svc,
	}
}

func TestParseMovementFilterDateRange(t *testing.T) {
	s := filterTestServer(t, &filterPointsSvc{})

	req := httptest.NewRequest("GET", "/points/movement?from=2026-01-01&to=2026-01-31", nil)
	f, err := s.parseMovementFilter(req)
	if err != nil {
		t.Fatalf("parseMovementFilter: %v", err)
	}
	// From is Bangkok midnight at the start of the named day; To is the
	// midnight after the named end day, so the store's created_at < To
	// includes the whole last day.
	wantFrom := time.Date(2025, 12, 31, 17, 0, 0, 0, time.UTC)
	wantTo := time.Date(2026, 1, 31, 17, 0, 0, 0, time.UTC)
	if f.From == nil || !f.From.UTC().Equal(wantFrom) {
		t.Fatalf("From: got %v, want %s (2026-01-01T00:00+07:00)", f.From, wantFrom.Format(time.RFC3339))
	}
	if f.To == nil || !f.To.UTC().Equal(wantTo) {
		t.Fatalf("To: got %v, want %s (2026-02-01T00:00+07:00)", f.To, wantTo.Format(time.RFC3339))
	}

	// Absent dates stay nil: the unfiltered movement screen and its CSV.
	req = httptest.NewRequest("GET", "/points/movement", nil)
	f, err = s.parseMovementFilter(req)
	if err != nil {
		t.Fatalf("parseMovementFilter(no dates): %v", err)
	}
	if f.From != nil || f.To != nil {
		t.Fatalf("no-date range: got (%v, %v), want (nil, nil)", f.From, f.To)
	}

	// A malformed date is a field validation, not a silent unfiltered list.
	req = httptest.NewRequest("GET", "/points/movement?from=31-01-2026", nil)
	if _, err := s.parseMovementFilter(req); err == nil {
		t.Fatal("parseMovementFilter(bad from): expected an error, got nil")
	}
}

func TestMovementCSVSharesDateRangeFilter(t *testing.T) {
	svc := &filterPointsSvc{}
	s := filterTestServer(t, svc)

	req := httptest.NewRequest("GET", "/points/movement.csv?from=2026-01-01&to=2026-01-31", nil)
	rec := httptest.NewRecorder()
	s.handleMovementCSV(rec, req)

	if rec.Code != 200 {
		t.Fatalf("status: got %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	if svc.got.From == nil || svc.got.To == nil {
		t.Fatalf("CSV filter range: got (%v, %v), want both set from the query", svc.got.From, svc.got.To)
	}
	if !svc.got.To.After(*svc.got.From) {
		t.Fatalf("CSV filter range: got (%v, %v), want To after From", svc.got.From, svc.got.To)
	}
	if !strings.Contains(rec.Body.String(), "Date,Student ID,Fullname") {
		t.Fatalf("CSV body: got %q, want the movement header row", rec.Body.String())
	}
}

func TestMovementNumberedPage(t *testing.T) {
	points := &filterPointsSvc{}
	s := &Server{Points: points, Config: &config.Config{BangkokLocation: time.UTC}}
	for _, query := range []string{"page=0", "page=-1", "page=1.5", "page=999999999999999999999", "page=1&after=9"} {
		rec := httptest.NewRecorder()
		s.handleMovement(rec, httptest.NewRequest("GET", "/points/movement?"+query, nil))
		if rec.Code < 400 || rec.Code >= 500 || points.got.Page != nil {
			t.Fatalf("invalid %q: %d %s", query, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	s.handleMovement(rec, httptest.NewRequest("GET", "/points/movement?page=3&limit=10&q=Ada", nil))
	if rec.Code != 200 || points.got.Page.Offset(points.got.Limit) != 20 || points.got.StudentQuery != "Ada" || !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Fatalf("filter=%+v status=%d response=%s", points.got, rec.Code, rec.Body.String())
	}
}
