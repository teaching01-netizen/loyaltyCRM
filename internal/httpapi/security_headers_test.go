package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/service"
)

// SEC-003/SEC-015 transport tests: every response class carries the header
// set, HSTS only outside dev, authenticated JSON/CSV are no-store, public
// media and hashed assets keep immutable caching, and session cookies take
// the __Host- prefix exactly when Secure (non-dev).

type authzMedia struct{ mediaSvc }

func (authzMedia) Get(context.Context, uuid.UUID) (service.MediaView, error) {
	return service.MediaView{Data: []byte{0x89, 'P', 'N', 'G'}, ContentType: "image/png"}, nil
}

func assertSecurityHeaders(t *testing.T, rec *httptest.ResponseRecorder, wantHSTS bool) {
	t.Helper()
	h := rec.Header()
	if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff: got %q", got)
	}
	if got := h.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("referrer-policy: got %q", got)
	}
	if got := h.Get("Permissions-Policy"); !strings.Contains(got, "camera=(self)") || !strings.Contains(got, "microphone=()") {
		t.Errorf("permissions-policy: got %q", got)
	}
	if got := h.Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("x-frame-options: got %q", got)
	}
	csp := h.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'self'", "script-src 'self'", "frame-ancestors 'none'", "object-src 'none'", "https://www.youtube-nocookie.com", "https://player.vimeo.com"} {
		if !strings.Contains(csp, want) {
			t.Errorf("csp missing %q: %s", want, csp)
		}
	}
	hsts := h.Get("Strict-Transport-Security")
	if wantHSTS && !strings.Contains(hsts, "max-age=31536000") {
		t.Errorf("hsts: got %q, want present outside dev", hsts)
	}
	if !wantHSTS && hsts != "" {
		t.Errorf("hsts: got %q, want absent in dev", hsts)
	}
}

func TestSecurityHeadersPerResponseClass(t *testing.T) {
	dev := authzRouterEnv("dev")
	prod := authzRouterEnv("prod")

	// Health (public JSON) in dev: full set, no HSTS, no-store from writeJSON.
	rec := authzRequest(t, dev, "", http.MethodGet, "/healthz", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz: %d", rec.Code)
	}
	assertSecurityHeaders(t, rec, false)

	// Same route in prod carries HSTS.
	rec = authzRequest(t, prod, "", http.MethodGet, "/healthz", "", false)
	assertSecurityHeaders(t, rec, true)

	// Problem responses: headers plus the existing no-store.
	rec = authzRequest(t, dev, "", http.MethodGet, "/api/v1/auth/me", "", false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("me unauthenticated: %d", rec.Code)
	}
	assertSecurityHeaders(t, rec, false)
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("problem cache-control: got %q, want no-store", got)
	}

	// Authenticated JSON: no-store.
	rec = authzRequest(t, dev, "teacher-token", http.MethodGet, "/api/v1/sessions/1", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("room: %d (%s)", rec.Code, rec.Body.String())
	}
	assertSecurityHeaders(t, rec, false)
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("json cache-control: got %q, want no-store", got)
	}

	// CSV download: no-store.
	rec = authzRequest(t, dev, "teacher-token", http.MethodGet, "/api/v1/sessions/1/absences.csv", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("absences csv: %d", rec.Code)
	}
	assertSecurityHeaders(t, rec, false)
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("csv cache-control: got %q, want no-store", got)
	}

	// Public media keeps intentional immutable caching, with headers.
	rec = authzRequest(t, dev, "", http.MethodGet, "/media/33333333-3333-3333-3333-333333333333", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("media: %d (%s)", rec.Code, rec.Body.String())
	}
	assertSecurityHeaders(t, rec, false)
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Errorf("media cache-control: got %q, want immutable preserved", got)
	}

	// SPA index: no-cache (never no-store/immutable), with headers.
	rec = authzRequest(t, dev, "", http.MethodGet, "/", "", false)
	if rec.Code != http.StatusOK {
		t.Fatalf("spa index: %d", rec.Code)
	}
	assertSecurityHeaders(t, rec, false)
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("spa index cache-control: got %q, want no-cache", got)
	}

	// Missing hashed asset: 404 still carries the header set.
	rec = authzRequest(t, dev, "", http.MethodGet, "/assets/nope-missing.js", "", false)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing asset: %d", rec.Code)
	}
	assertSecurityHeaders(t, rec, false)

	// SSE stream: headers plus no-cache, stream still opens.
	rec = authzRequest(t, dev, "teacher-token", http.MethodGet, "/api/v1/sessions/1/stream", "", true)
	if rec.Code != http.StatusOK {
		t.Fatalf("stream: %d", rec.Code)
	}
	assertSecurityHeaders(t, rec, false)
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("stream cache-control: got %q, want no-cache", got)
	}
}

// findCookie returns the last cookie of this name: requireSession refreshes
// the CSRF cookie before a handler may clear it, and the browser keeps the
// last Set-Cookie wins.
func findCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	var found *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			found = c
		}
	}
	return found
}

func TestCookiePrefixesByEnvironment(t *testing.T) {
	login := func(router http.Handler) *httptest.ResponseRecorder {
		return authzRequest(t, router, "", http.MethodPost, "/api/v1/auth/login", `{"email":"a@b.co","password":"password-123"}`, false)
	}

	// Prod: __Host- prefixed, Secure, Path=/, no Domain.
	rec := login(authzRouterEnv("prod"))
	if rec.Code != http.StatusOK {
		t.Fatalf("prod login: %d (%s)", rec.Code, rec.Body.String())
	}
	for _, name := range []string{"__Host-sid", "__Host-csrf"} {
		c := findCookie(rec, name)
		if c == nil {
			t.Fatalf("prod login missing %s (cookies: %v)", name, rec.Result().Cookies())
		}
		if !c.Secure || c.Path != "/" || c.Domain != "" {
			t.Errorf("%s flags: Secure=%v Path=%q Domain=%q, want Secure Path=/ no Domain", name, c.Secure, c.Path, c.Domain)
		}
	}
	if c := findCookie(rec, "__Host-sid"); c == nil || !c.HttpOnly {
		t.Errorf("__Host-sid must stay HttpOnly: %+v", c)
	}

	// Dev: plain names, Secure off (plain HTTP still works).
	rec = login(authzRouterEnv("dev"))
	if rec.Code != http.StatusOK {
		t.Fatalf("dev login: %d (%s)", rec.Code, rec.Body.String())
	}
	for _, name := range []string{"sid", "csrf"} {
		c := findCookie(rec, name)
		if c == nil {
			t.Fatalf("dev login missing plain %s (cookies: %v)", name, rec.Result().Cookies())
		}
		if c.Secure {
			t.Errorf("dev %s must not be Secure", name)
		}
	}
}

func TestLogoutClearsCookiesAndSiteData(t *testing.T) {
	// Staff logout (dev names).
	rec := authzRequest(t, authzRouterEnv("dev"), "teacher-token", http.MethodPost, "/api/v1/auth/logout", "", false)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("staff logout: %d (%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Clear-Site-Data"); !strings.Contains(got, "cookies") || !strings.Contains(got, "storage") {
		t.Errorf("staff logout clear-site-data: got %q", got)
	}
	for _, name := range []string{"sid", "csrf"} {
		c := findCookie(rec, name)
		if c == nil || c.MaxAge != -1 {
			t.Errorf("staff logout clear %s: %+v, want MaxAge=-1", name, c)
		}
	}

	// Staff logout (prod names are the prefixed ones it set). The request
	// itself must carry the prefixed cookie, exactly as a browser would.
	prodReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	prodReq.AddCookie(&http.Cookie{Name: "__Host-sid", Value: "teacher-token"})
	prodReq.Header.Set("X-CSRF-Token", "csrf-token")
	prodRec := httptest.NewRecorder()
	authzRouterEnv("prod").ServeHTTP(prodRec, prodReq)
	rec = prodRec
	if len(rec.Result().Cookies()) != 2 {
		t.Fatal("logout must only expire the session and CSRF cookies")
	}
	if rec.Code != http.StatusNoContent {
		t.Fatalf("prod staff logout: %d (%s)", rec.Code, rec.Body.String())
	}
	for _, name := range []string{"__Host-sid", "__Host-csrf"} {
		if c := findCookie(rec, name); c == nil || c.MaxAge != -1 {
			t.Errorf("prod staff logout clear %s: %+v, want MaxAge=-1", name, c)
		}
	}

	// Student sign-out (no cookie held): clears and drops site data.
	rec = authzRequest(t, authzRouterEnv("dev"), "", http.MethodPost, "/api/v1/student/logout", "", false)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("student logout: %d (%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Clear-Site-Data"); !strings.Contains(got, "cookies") {
		t.Errorf("student logout clear-site-data: got %q", got)
	}
}

func TestClientIPUsesOnlyTrustedEdgeHeader(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "192.0.2.1:1234"
	r.Header.Set("X-Forwarded-For", "192.0.2.2")
	r.Header.Set("True-Client-IP", "192.0.2.3")
	for _, tc := range []struct {
		trust        bool
		header, want string
	}{
		{false, "192.0.2.4", "192.0.2.1"},
		{true, "", "192.0.2.1"},
		{true, "unknown", "192.0.2.1"},
		{true, "2001:db8::4", "2001:db8::4"},
	} {
		r.Header.Set("X-Real-IP", tc.header)
		if got := clientIP(r, tc.trust); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}
