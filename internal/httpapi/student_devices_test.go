package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// SEC-002 device management: full-login sessions list and revoke their own
// login devices; scan capabilities are refused by the group gate; the
// current session cannot be revoked through the device surface.
func TestStudentDevices(t *testing.T) {
	student := domain.Student{ID: uuid.MustParse("12121212-1212-1212-1212-121212121212"), WCode: "W240567", FullName: "Kid Device", IsActive: true}
	currentHash := store.HashToken("login-token")
	otherHash := store.HashToken("other-token")
	mk := func(kind string) (*fakeCapability, http.Handler) {
		fc := &fakeCapability{kind: kind, student: student, loginSessions: []store.LoginSessionRow{
			{Hash: currentHash, UserAgent: "this-browser", IP: "203.0.113.1", LastSeenAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)},
			{Hash: otherHash, UserAgent: "old-phone", IP: "203.0.113.2", LastSeenAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)},
		}, revokeLoginOK: true}
		srv := &Server{Config: &config.Config{Env: "dev"}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Capability: fc, Started: time.Now()}
		return fc, srv.Router()
	}

	// Full login: list shows both devices, current flagged.
	fc, router := mk(store.SessionLogin)
	rec := studentRequest(t, router, http.MethodGet, "/api/v1/student/devices")
	if rec.Code != http.StatusOK {
		t.Fatalf("list devices: %d (%s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, currentHash) || !strings.Contains(body, otherHash) || !strings.Contains(body, `"this_session":true`) {
		t.Fatalf("device list shape: %s", body)
	}
	// Revoke the other device.
	rec = studentRequest(t, router, http.MethodDelete, "/api/v1/student/devices/"+otherHash)
	if rec.Code != http.StatusNoContent || fc.revokedLogin != otherHash {
		t.Fatalf("revoke other: %d revoked=%q", rec.Code, fc.revokedLogin)
	}
	// The current session refuses self-revoke here (sign out instead).
	rec = studentRequest(t, router, http.MethodDelete, "/api/v1/student/devices/"+currentHash)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("revoke current: %d (%s), want 422", rec.Code, rec.Body.String())
	}
	// Scan capability: the group gate refuses device management outright.
	_, scanRouter := mk(store.SessionScan)
	rec = studentRequest(t, scanRouter, http.MethodGet, "/api/v1/student/devices")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("scan devices list: %d (%s), want 401", rec.Code, rec.Body.String())
	}
}

func studentRequest(t *testing.T, router http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.AddCookie(&http.Cookie{Name: studentCookie, Value: "login-token"})
	req.Header.Set("X-CSRF-Token", service.StudentCSRFToken(store.HashToken("login-token")))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}
