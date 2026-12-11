package legacy

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

func tinyBundleFiles() map[string][][]string {
	return map[string][][]string{
		"students.csv": {{"11111111-1111-1111-1111-111111111111", "W240001", "Araya", "Example", "", "", "0812345678", "", "", "true", "", "", "2026-01-01T00:00:00.000000Z", "2026-01-01T00:00:00.000000Z"}},
		"points_ledger.csv": {
			{"101", "11111111-1111-1111-1111-111111111111", "50", "campaign", "5", "", "", "", "", "welcome", "", "", "", "2026-01-05T02:00:00.000000Z"},
			{"102", "11111111-1111-1111-1111-111111111111", "0", "campaign", "5", "", "", "", "", "zero row", "", "", "", "2026-01-05T02:00:00.000000Z"},
		},
	}
}

func TestBundleRoundTripAndDeterminism(t *testing.T) {
	gen := time.Date(2026, 1, 5, 2, 0, 0, 0, time.UTC)
	rng := service.BundleRange{From: "2026-01-05", To: "2026-01-05", TZ: "Asia/Bangkok"}
	a, manA, err := BuildBundleZip(tinyBundleFiles(), gen, rng)
	if err != nil {
		t.Fatal(err)
	}
	b, manB, err := BuildBundleZip(tinyBundleFiles(), gen, rng)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("same inputs must rebuild byte-identical bundles")
	}
	if manA.SchemaVersion != service.BundleSchemaVersion || manB.GeneratedAt != manA.GeneratedAt {
		t.Fatalf("manifest mismatch: %+v vs %+v", manA, manB)
	}
	files, _, notes, err := ParseBundleZip(a)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(files["students.csv"]); got != 1 {
		t.Fatalf("students rows = %d, want 1", got)
	}
	// The zero-points ledger row is quarantined at parse, never staged.
	if got := len(files["points_ledger.csv"]); got != 1 {
		t.Fatalf("ledger valid rows = %d, want 1 (zero row quarantined)", got)
	}
	foundZero := false
	for _, n := range notes {
		if n.Entity == "ledger" && strings.Contains(n.Reason, "zero") {
			foundZero = true
		}
	}
	if !foundZero {
		t.Fatalf("expected zero-points quarantine note, got %v", notes)
	}
	// Every spec file is present in the manifest.
	for _, sp := range store.BundleSpecs {
		ok := false
		for _, fr := range manA.Files {
			if fr.Name == sp.File {
				ok = true
			}
		}
		if !ok {
			t.Fatalf("manifest missing %s", sp.File)
		}
	}
}

func rezip(t *testing.T, entries map[string][]byte, order []string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range order {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(entries[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func unzipEntries(t *testing.T, data []byte) (map[string][]byte, []string) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string][]byte{}
	var order []string
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(rc); err != nil {
			t.Fatal(err)
		}
		rc.Close()
		entries[f.Name] = buf.Bytes()
		order = append(order, f.Name)
	}
	return entries, order
}

func TestBundleTamperedFileRejected(t *testing.T) {
	gen := time.Date(2026, 1, 5, 2, 0, 0, 0, time.UTC)
	data, _, err := BuildBundleZip(tinyBundleFiles(), gen, service.BundleRange{From: "2026-01-05", To: "2026-01-05", TZ: "Asia/Bangkok"})
	if err != nil {
		t.Fatal(err)
	}
	entries, order := unzipEntries(t, data)
	entries["students.csv"] = append(entries["students.csv"], 'X')
	if _, _, _, err := ParseBundleZip(rezip(t, entries, order)); err == nil {
		t.Fatal("tampered bundle must be rejected (INV-3)")
	}
}

func TestBundleTraversalAndVersionRejected(t *testing.T) {
	gen := time.Date(2026, 1, 5, 2, 0, 0, 0, time.UTC)
	data, _, err := BuildBundleZip(tinyBundleFiles(), gen, service.BundleRange{From: "2026-01-05", To: "2026-01-05", TZ: "Asia/Bangkok"})
	if err != nil {
		t.Fatal(err)
	}
	entries, order := unzipEntries(t, data)
	entries["../evil.csv"] = []byte("x")
	if _, _, _, err := ParseBundleZip(rezip(t, entries, append(order, "../evil.csv"))); err == nil {
		t.Fatal("traversal entry must be rejected")
	}
	entries2, order2 := unzipEntries(t, data)
	entries2["manifest.json"] = bytes.Replace(entries2["manifest.json"], []byte(`"schemaVersion": 1`), []byte(`"schemaVersion": 999`), 1)
	if _, _, _, err := ParseBundleZip(rezip(t, entries2, order2)); err == nil {
		t.Fatal("future schema version must be rejected")
	}
}

func TestValidateBundleRowsQuarantines(t *testing.T) {
	sp, _ := store.BundleFileSpec("students.csv")
	rows := [][]string{
		{"11111111-1111-1111-1111-111111111111", "W240001", "A", "B", "", "", "0812345678", "", "", "true", "", "", "", ""},
		{"22222222-2222-2222-2222-222222222222", "X123", "A", "B", "", "", "", "", "", "true", "", "", "", ""},
		{"33333333-3333-3333-3333-333333333333", "W240002", "A", "B", "", "", "123", "", "", "true", "", "", "", ""},
	}
	valid, notes := validateBundleRows(sp, rows)
	if len(valid) != 1 || len(notes) != 2 {
		t.Fatalf("valid=%d notes=%d, want 1/2 (%v)", len(valid), len(notes), notes)
	}
}
