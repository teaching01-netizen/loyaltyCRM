package main

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pageBody is a wire contract: the old ASP.NET DataTables binder 500s on a
// body without an exact columns[] model, and sorts by order[0]. These tests
// pin the encoding so a refactor cannot silently break the harvest.

func TestPageBodyEncoding(t *testing.T) {
	ep := endpoint{
		name:        "students",
		path:        "/admin/api/UserGroupSearch",
		columns:     []string{"StudentID", "FullName", ""},
		extra:       map[string]string{"keyword": "abc", "IsActive": ""},
		orderColumn: 1,
	}
	body := pageBody(ep, map[string]string{"keyword": "abc", "IsActive": ""}, 3, 250, 100)
	v, err := url.ParseQuery(body)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"draw":                      "3",
		"start":                     "250",
		"length":                    "100",
		"order[0][column]":          "1",
		"order[0][dir]":             "asc",
		"search[value]":             "",
		"search[regex]":             "false",
		"columns[0][data]":          "StudentID",
		"columns[0][name]":          "StudentID",
		"columns[0][searchable]":    "true",
		"columns[0][orderable]":     "true",
		"columns[0][search][value]": "",
		"columns[0][search][regex]": "false",
		"columns[1][data]":          "FullName",
		"columns[2][data]":          "",
		"keyword":                   "abc",
		"IsActive":                  "",
	}
	for k, w := range want {
		if got := v.Get(k); got != w {
			t.Errorf("%s = %q, want %q (body: %s)", k, got, w, body)
		}
	}
}

func TestLooksLikeLoginOrError(t *testing.T) {
	if !looksLikeLoginOrError(500, []byte("{}")) {
		t.Error("500 must be treated as failure")
	}
	if !looksLikeLoginOrError(200, []byte("<title>Runtime Error</title>")) {
		t.Error("ASP.NET runtime error page must be treated as failure")
	}
	if !looksLikeLoginOrError(200, []byte(`<input name="password">`)) {
		t.Error("login form must be treated as failure")
	}
	if looksLikeLoginOrError(200, []byte(`{"data":[]}`)) {
		t.Error("normal JSON must not be treated as failure")
	}
}

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	content := "# comment\nKEY_A=one\n\nKEY_B=two words\nMALFORMEDLINE\nKEY_A=override-must-not-win\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KEY_A", "from-real-env")
	loadDotEnv(path)
	if got := os.Getenv("KEY_A"); got != "from-real-env" {
		t.Errorf("real env must win over .env: got %q", got)
	}
	if got := os.Getenv("KEY_B"); got != "two words" {
		t.Errorf("KEY_B = %q, want %q", got, "two words")
	}
	if !strings.Contains(content, "KEY_A") {
		t.Fatal("fixture sanity")
	}
}
