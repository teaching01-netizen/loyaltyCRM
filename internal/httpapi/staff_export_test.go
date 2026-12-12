package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
)

// S17: CSV exports refuse whole (before any CSV header/body) when the
// match exceeds the export ceiling, and complete at exactly the ceiling.
func TestStaffProbeCSVExportOverflow(t *testing.T) {
	movementRows := func(n int) []service.MovementView {
		rows := make([]service.MovementView, n)
		for i := range rows {
			rows[i].WCode = "W240001"
		}
		return rows
	}
	balanceRows := func(n int) []domain.Student {
		rows := make([]domain.Student, n)
		for i := range rows {
			rows[i].WCode = "W240001"
		}
		return rows
	}

	over := &filterPointsSvc{}
	over.movementRows = movementRows(501)
	over.balancesRows = balanceRows(501)
	srv := filterTestServer(t, over)

	rec := httptest.NewRecorder()
	srv.handleMovementCSV(rec, httptest.NewRequest(http.MethodGet, "/points/movement.csv", nil))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("movement 501: status %d, want 422; body %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "Student ID") {
		t.Fatalf("movement overflow wrote CSV header before refusing: %s", rec.Body.String())
	}
	if over.got.Limit != 501 {
		t.Fatalf("movement fetch limit = %d, want 501 (ceiling+1 probe)", over.got.Limit)
	}

	rec = httptest.NewRecorder()
	srv.handleBalancesCSV(rec, httptest.NewRequest(http.MethodGet, "/points/balances.csv", nil))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("balances 501: status %d, want 422; body %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "Current Points") {
		t.Fatalf("balances overflow wrote CSV header before refusing: %s", rec.Body.String())
	}

	atCeiling := &filterPointsSvc{}
	atCeiling.movementRows = movementRows(500)
	atCeiling.balancesRows = balanceRows(500)
	srv2 := filterTestServer(t, atCeiling)

	rec = httptest.NewRecorder()
	srv2.handleMovementCSV(rec, httptest.NewRequest(http.MethodGet, "/points/movement.csv", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Student ID") {
		t.Fatalf("movement 500: status %d, want complete CSV", rec.Code)
	}
	rec = httptest.NewRecorder()
	srv2.handleBalancesCSV(rec, httptest.NewRequest(http.MethodGet, "/points/balances.csv", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Current Points") {
		t.Fatalf("balances 500: status %d, want complete CSV", rec.Code)
	}
}
