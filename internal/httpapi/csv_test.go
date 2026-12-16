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

// SEC-007: formula-trigger cells are escaped at the single writer;
// legitimate numbers (including negative points) pass through.
func TestNeutralizeCell(t *testing.T) {
	cases := []struct{ in, want string }{
		{"=2+2", "'=2+2"},
		{"+2+2", "'+2+2"},
		{"-2+2", "'-2+2"},
		{"@SUM(A1)", "'@SUM(A1)"},
		{"|cmd", "'|cmd"},
		{"%cmd", "'%cmd"},
		{" =2+2", "' =2+2"},
		{"\t=2+2", "'\t=2+2"},
		{"\r@x", "'\r@x"},
		{"\t -evil", "'\t -evil"},
		// Legitimate values untouched.
		{"-10", "-10"},
		{"+25", "+25"},
		{"-3.5", "-3.5"},
		{"0810000567", "0810000567"},
		{"Payton Rodboon", "Payton Rodboon"},
		{"", ""},
		{" ", " "},
		{"a=b", "a=b"},
		{"-abc", "'-abc"},
		{"-", "'-"},
	}
	for _, tc := range cases {
		if got := neutralizeCell(tc.in); got != tc.want {
			t.Errorf("neutralizeCell(%q): got %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestWriteCSVNeutralizesFormulasAndSetsNoStore(t *testing.T) {
	rec := httptest.NewRecorder()
	writeCSV(rec, "x.csv", []string{"name", "delta"}, [][]string{{"=cmd", "-5"}, {"ok", "@x"}})
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("cache-control: got %q, want no-store", got)
	}
	got, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"name", "delta"}, {"'=cmd", "-5"}, {"ok", "'@x"}}
	if !slices.EqualFunc(got, want, slices.Equal[[]string]) {
		t.Fatalf("neutralized round trip\n got: %q\nwant: %q", got, want)
	}
}
