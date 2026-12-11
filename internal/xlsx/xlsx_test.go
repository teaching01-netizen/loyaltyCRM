package xlsx

import (
	"reflect"
	"testing"
)

func TestWriteReadRoundTrip(t *testing.T) {
	rows := [][]string{
		{"wcode", "first_name", "note"},
		{"W240567", "Payton", "likes commas, and <tags> & \"quotes\""},
		{"W250001", "Araya", "081-234-5678"},
		{"", "", ""},
	}
	data, err := Write("Students", rows)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := Read(data)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	want := rows[:3]
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip mismatch:\n got %q\nwant %q", got, want)
	}
}

func TestReadRejectsNonWorkbook(t *testing.T) {
	if _, err := Read([]byte("not a zip at all")); err == nil {
		t.Fatal("expected error for non-xlsx bytes")
	}
	if _, err := Read([]byte("PK\x03\x04garbage")); err == nil {
		t.Fatal("expected error for corrupt zip")
	}
}

func TestParseDateCell(t *testing.T) {
	cases := []struct {
		in string
		ok bool
	}{
		{"2026-10-30", true},
		{"30/10/2026", true},
		{"2026-13-40", false},
		{"", false},
		{"hello", false},
		{"46000", true}, // Excel serial (year 2025)
	}
	for _, c := range cases {
		got, ok := ParseDateCell(c.in)
		if ok != c.ok {
			t.Errorf("ParseDateCell(%q) ok = %v, want %v (got %v)", c.in, ok, c.ok, got)
		}
		if c.ok && got.Year() < 2000 {
			t.Errorf("ParseDateCell(%q) = %v, implausible year", c.in, got)
		}
	}
}

func TestReadRejectsExcessColumns(t *testing.T) {
	// A row written out to column 200: the ref-named cell would force the
	// parser to expand a 200-wide row. School sheets have a few dozen
	// columns at most; over the ceiling is a read error, not an allocation.
	wide := make([]string, 200)
	wide[0] = "wcode"
	wide[199] = "too far"
	data, err := Write("Students", [][]string{wide})
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := Read(data); err == nil {
		t.Fatal("expected error for sheet beyond the column ceiling")
	}
}

func TestReadRejectsExcessRows(t *testing.T) {
	rows := make([][]string, 0, maxSheetRows+2)
	rows = append(rows, []string{"a"})
	for i := 0; i < maxSheetRows+1; i++ {
		rows = append(rows, []string{"x"})
	}
	data, err := Write("Big", rows)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := Read(data); err == nil {
		t.Fatal("expected error for sheet beyond the row ceiling")
	}
}
