package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeStrictRejectsTrailingJSONValue(t *testing.T) {
	var dst struct {
		V string `json:"v"`
	}
	req := httptest.NewRequest("POST", "/x", strings.NewReader(`{"v":"a"} {"v":"b"}`))
	if err := decodeStrict(req, &dst); err == nil {
		t.Fatal("body with a second JSON value decoded without error")
	}
	req = httptest.NewRequest("POST", "/x", strings.NewReader(`{"v":"a"} garbage`))
	if err := decodeStrict(req, &dst); err == nil {
		t.Fatal("body with trailing garbage decoded without error")
	}
	req = httptest.NewRequest("POST", "/x", strings.NewReader(`{"v":"a"}`))
	if err := decodeStrict(req, &dst); err != nil {
		t.Fatalf("single JSON value refused: %v", err)
	}
	if dst.V != "a" {
		t.Fatalf("decoded value: got %q, want a", dst.V)
	}
}

func TestDecodeStrictRejectsOversizedBody(t *testing.T) {
	var dst struct {
		V string `json:"v"`
	}
	body := `{"v":"` + strings.Repeat("x", (1<<20)+1) + `"}`
	req := httptest.NewRequest("POST", "/x", strings.NewReader(body))
	if err := decodeStrict(req, &dst); err == nil {
		t.Fatal("over-limit body decoded without error")
	}
}
