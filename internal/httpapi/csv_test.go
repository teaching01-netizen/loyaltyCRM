package httpapi

import (
	"encoding/csv"
	"net/http/httptest"
	"slices"
	"testing"
)

// TestWriteCSVRoundTrips is the reason the two hand-rolled writers were
// replaced: a description with a comma split the row, a quote became a
// backslash and a newline became the two characters \n. A spreadsheet opens
// this and finds what the ledger says.
func TestWriteCSVRoundTrips(t *testing.T) {
	header := []string{"entry_id", "description"}
	rows := [][]string{
		{"1", "Bad behavior, reversed"},
		{"2", `He said "no"`},
		{"3", "line one\nline two"},
		{"4", ""},
	}

	rec := httptest.NewRecorder()
	writeCSV(rec, "ledger-W240567.csv", header, rows)

	if got := rec.Code; got != 200 {
		t.Fatalf("status: got %d, want 200", got)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("content type: got %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != "attachment; filename=ledger-W240567.csv" {
		t.Fatalf("disposition: got %q", got)
	}

	got, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	want := slices.Concat([][]string{header}, rows)
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("round trip\n got: %q\nwant: %q", got, want)
	}
}
