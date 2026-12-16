package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/warwick/checkin/internal/service"
)

// The temp-password generator is the only entropy source between a migrated
// staff account and whoever holds the lake. It is the shared
// service.GenerateTempPassword (SEC-011): 24 chars from a 64-symbol alphabet
// drawn unbiased (& 63) = 144 bits, above the 128-bit floor. This test pins
// its contract: fixed length, alphabet-only, and never repeating in practice.

func TestTempPasswordShape(t *testing.T) {
	for i := 0; i < 50; i++ {
		pw, err := service.GenerateTempPassword()
		if err != nil {
			t.Fatal(err)
		}
		if len(pw) != 24 {
			t.Fatalf("length = %d, want 24 (144 bits): %q", len(pw), pw)
		}
		for _, r := range pw {
			ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
				(r >= '0' && r <= '9') || r == '!' || r == '#'
			if !ok {
				t.Fatalf("password %q contains %q outside the alphabet", pw, r)
			}
		}
	}
}

func TestTempPasswordDoesNotRepeat(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		pw, err := service.GenerateTempPassword()
		if err != nil {
			t.Fatal(err)
		}
		if seen[pw] {
			t.Fatalf("duplicate password generated: %q", pw)
		}
		seen[pw] = true
	}
}

func TestReadCSVSkipsHeader(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.csv")
	if err := os.WriteFile(path, []byte("a,b,c\n1,2,3\n4,5,6\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rows, err := readCSV(path)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		vals, err := rows.Values()
		if err != nil {
			t.Fatal(err)
		}
		parts := make([]string, len(vals))
		for i, v := range vals {
			parts[i] = v.(string)
		}
		got = append(got, strings.Join(parts, ","))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"1,2,3", "4,5,6"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("rows = %v, want %v", got, want)
	}
}

func TestReadCSVHeaderOnly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.csv")
	if err := os.WriteFile(path, []byte("a,b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rows, err := readCSV(path)
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("header-only CSV produced a row")
	}
}
