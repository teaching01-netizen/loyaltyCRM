package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/warwick/checkin/internal/errs"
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

func TestProblemServiceUnavailableHasOwnCode(t *testing.T) {
	e := errs.ServiceUnavailable("Legacy sync is not configured.")
	if e.Code != errs.CodeUnavailable || e.Code == errs.CodeInternal {
		t.Fatalf("ServiceUnavailable code: got %q, want %q (not INTERNAL)", e.Code, errs.CodeUnavailable)
	}
	if e.Status != http.StatusServiceUnavailable {
		t.Fatalf("ServiceUnavailable status: got %d, want %d", e.Status, http.StatusServiceUnavailable)
	}

	req := httptest.NewRequest("GET", "/x", nil)
	rec := httptest.NewRecorder()
	writeProblem(rec, req, e)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status: got %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	var p problem
	if err := json.NewDecoder(rec.Body).Decode(&p); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	if p.Code != string(errs.CodeUnavailable) {
		t.Fatalf("problem code: got %q, want %q", p.Code, errs.CodeUnavailable)
	}
	if !strings.Contains(p.Type, "service-unavailable") {
		t.Fatalf("problem type: got %q, want it to mention service-unavailable", p.Type)
	}
}

func TestProblemMethodNotAllowedCode(t *testing.T) {
	e := errs.MethodNotAllowed("")
	if e.Code != errs.CodeMethodNotAllowed {
		t.Fatalf("MethodNotAllowed code: got %q, want %q", e.Code, errs.CodeMethodNotAllowed)
	}
	if e.Status != http.StatusMethodNotAllowed {
		t.Fatalf("MethodNotAllowed status: got %d, want %d", e.Status, http.StatusMethodNotAllowed)
	}
	if e.Detail == "" {
		t.Fatal("MethodNotAllowed with empty detail must fall back to a default sentence")
	}

	req := httptest.NewRequest("DELETE", "/x", nil)
	rec := httptest.NewRecorder()
	writeProblem(rec, req, e)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status: got %d, want %d", rec.Code, http.StatusMethodNotAllowed)
	}
	var p problem
	if err := json.NewDecoder(rec.Body).Decode(&p); err != nil {
		t.Fatalf("decode problem: %v", err)
	}
	if p.Code != string(errs.CodeMethodNotAllowed) {
		t.Fatalf("problem code: got %q, want %q", p.Code, errs.CodeMethodNotAllowed)
	}
}

func TestErrsInternalCodeUnchanged(t *testing.T) {
	if e := errs.Internal(nil); e.Code != errs.CodeInternal || string(e.Code) != "INTERNAL" {
		t.Fatalf("Internal code changed: got %q, want INTERNAL", e.Code)
	}
}
