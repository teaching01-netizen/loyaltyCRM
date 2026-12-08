package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The cookie is the capability, so its flags are part of the security model,
// not decoration. This tests the boundary without a database or a router.
func TestStudentCookieAttributes(t *testing.T) {
	rec := httptest.NewRecorder()
	expiry := time.Now().Add(180 * 24 * time.Hour)
	setStudentCookie(rec, "token", expiry, true)

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies: got %d, want 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != studentCookie || c.Value != "token" || c.Path != "/" {
		t.Fatalf("cookie identity: %+v", c)
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie flags: HttpOnly=%v Secure=%v SameSite=%v", c.HttpOnly, c.Secure, c.SameSite)
	}
	if c.MaxAge <= 0 {
		t.Fatalf("MaxAge: got %d, want a persistent cookie", c.MaxAge)
	}
}

func TestClearStudentCookieMirrorsTheSetCookie(t *testing.T) {
	rec := httptest.NewRecorder()
	clearStudentCookie(rec, true)

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies: got %d, want 1", len(cookies))
	}
	c := cookies[0]
	if c.MaxAge != -1 {
		t.Fatalf("MaxAge: got %d, want -1", c.MaxAge)
	}
	if !c.HttpOnly || !c.Secure || c.Path != "/" || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cleared cookie does not mirror the set cookie: %+v", c)
	}
}
