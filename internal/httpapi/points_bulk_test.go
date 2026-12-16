package httpapi

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/xlsx"
)

func TestHandleBalancesCSV(t *testing.T) {
	fake := &filterPointsSvc{balancesRows: []domain.Student{{
		WCode: "W000001", FullName: "Stu Dent", Nickname: "SD", Balance: 42,
	}}}
	srv := filterTestServer(t, fake)

	rec := httptest.NewRecorder()
	srv.handleBalancesCSV(rec, httptest.NewRequest(http.MethodGet, "/points/balances.csv?q=iat", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	// 501 = ceiling+1 overflow probe (S17); one row returns complete.
	if fake.balancesQuery != "iat" || fake.balancesLimit != 501 {
		t.Fatalf("Balances args = q %q limit %d, want iat/501", fake.balancesQuery, fake.balancesLimit)
	}
	body := rec.Body.String()
	for _, want := range []string{"W-code", "Full Name", "Nickname", "Current Points", "W000001", "Stu Dent", "SD", "42"} {
		if !strings.Contains(body, want) {
			t.Fatalf("csv missing %q: %s", want, body)
		}
	}
}

func bulkImportRequest(t *testing.T, rows [][]string) *http.Request {
	t.Helper()
	data, err := xlsx.Write("Import", rows)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", "codes.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/points/presets/7/adjustments/import?operation_id=11111111-1111-4111-8111-111111111111", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return withChiParam(req, "presetID", "7")
}

func TestHandleBulkAdjustImport(t *testing.T) {
	fake := &filterPointsSvc{bulkResult: service.BulkAdjustResult{
		Applied: 1,
		Skipped: []service.BulkAdjustSkip{{WCode: "W000002", Reason: "Unknown student code"}},
	}}
	srv := filterTestServer(t, fake)

	rec := httptest.NewRecorder()
	srv.handleBulkAdjustImport(rec, bulkImportRequest(t, [][]string{{"W-code"}, {"W000001"}, {" w000002 "}, {""}}))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	if fake.bulkPresetID != 7 {
		t.Fatalf("preset id = %d, want 7", fake.bulkPresetID)
	}
	if len(fake.bulkWcodes) != 2 || fake.bulkWcodes[0] != "W000001" || fake.bulkWcodes[1] != "w000002" {
		t.Fatalf("wcodes = %v, want [W000001 w000002] (header skipped, trimmed)", fake.bulkWcodes)
	}
	body := rec.Body.String()
	for _, want := range []string{`"applied":1`, `"wcode":"W000002"`, `"reason":"Unknown student code"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %s: %s", want, body)
		}
	}
}

func TestPreviewDoesNotAdjust(t *testing.T) {
	fake := &filterPointsSvc{}
	req := bulkImportRequest(t, [][]string{{"W-code"}, {"W000001"}})
	req.URL.RawQuery = "preview=1"
	rec := httptest.NewRecorder()
	filterTestServer(t, fake).handleBulkAdjustImport(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "W000001") || !strings.Contains(rec.Body.String(), `"digest"`) || fake.bulkPresetID != 0 {
		t.Fatal(rec.Body.String())
	}
}

func TestHandleBulkAdjustImportEmptyFile(t *testing.T) {
	srv := filterTestServer(t, &filterPointsSvc{})
	rec := httptest.NewRecorder()
	srv.handleBulkAdjustImport(rec, bulkImportRequest(t, [][]string{{"W-code"}}))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422; body %s", rec.Code, rec.Body.String())
	}
}

func TestHandleAdjustmentImportTemplate(t *testing.T) {
	srv := filterTestServer(t, &filterPointsSvc{})
	rec := httptest.NewRecorder()
	srv.handleAdjustmentImportTemplate(rec, httptest.NewRequest(http.MethodGet, "/points/presets/import-template", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", rec.Code, rec.Body.String())
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "adjustment-students.xlsx") {
		t.Fatalf("Content-Disposition = %q, want adjustment-students.xlsx attachment", cd)
	}
	rows, err := xlsx.Read(rec.Body.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(rows[0]) != 1 || rows[0][0] != "W-code" {
		t.Fatalf("template rows = %v, want [[W-code]]", rows)
	}
}

func TestPreviewRequiresTemplateBeforeWriting(t *testing.T) {
	for _, tc := range []struct {
		header []string
		status int
		text   string
	}{
		{[]string{"wcode"}, 422, "first_name, last_name"},
		{[]string{"WCode", "First name", "Last Name"}, 200, "W000001"},
	} {
		req := bulkImportRequest(t, [][]string{tc.header, {"W000001", "Ada", "Test"}})
		req.URL.RawQuery = "preview=1"
		rec := httptest.NewRecorder()
		(&Server{}).handleImportStudents(rec, req)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.text) {
			t.Fatal(rec.Code, rec.Body.String())
		}
	}
	req := bulkImportRequest(t, [][]string{{"W-code"}})
	req.URL.RawQuery = "preview=1"
	rec := httptest.NewRecorder()
	(&Server{}).handleBulkAdjustImport(rec, req)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), "No student codes") {
		t.Fatal(rec.Code, rec.Body.String())
	}
}
