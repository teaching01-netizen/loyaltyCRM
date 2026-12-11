package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
)

// withChiParam sets a chi URL param the way the router would, so handlers
// reading chi.URLParam can be exercised without the full router.
func withChiParam(req *http.Request, name, value string) *http.Request {
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add(name, value)
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

func TestHandleCampaignRecipients(t *testing.T) {
	studentID := uuid.New()
	at := time.Date(2026, 1, 5, 10, 30, 0, 0, time.UTC)
	fake := &filterPointsSvc{recipRows: []service.MovementView{{
		LedgerEntry: domain.LedgerEntry{ID: 42, StudentID: studentID, Points: 10, ActorName: "Teacher A", CreatedAt: at},
		WCode:       "W000001",
		FullName:    "Stu Dent",
	}}}
	srv := filterTestServer(t, fake)

	req := withChiParam(httptest.NewRequest(http.MethodGet, "/campaigns/7/recipients?after=99&limit=5", nil), "campaignID", "7")
	rec := httptest.NewRecorder()
	srv.handleCampaignRecipients(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	if fake.recipCampaignID != 7 || fake.recipAfter == nil || *fake.recipAfter != 99 || fake.recipLimit != 5 {
		t.Fatalf("service args = campaign %d after %v limit %d, want 7/99/5", fake.recipCampaignID, fake.recipAfter, fake.recipLimit)
	}
	body := rec.Body.String()
	for _, want := range []string{`"entry_id":42`, `"wcode":"W000001"`, `"full_name":"Stu Dent"`, `"points":10`, `"by":"Teacher A"`, `"next_cursor":42`} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %s: %s", want, body)
		}
	}
}

func TestHandleCampaignRecipientsRejectsBadLimit(t *testing.T) {
	srv := filterTestServer(t, &filterPointsSvc{})
	req := withChiParam(httptest.NewRequest(http.MethodGet, "/campaigns/7/recipients?limit=abc", nil), "campaignID", "7")
	rec := httptest.NewRecorder()
	srv.handleCampaignRecipients(rec, req)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body %s", rec.Code, rec.Body.String())
	}
}
