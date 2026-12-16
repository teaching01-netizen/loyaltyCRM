package httpapi

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

type ctxKey string

const (
	ctxKeyRequestID   ctxKey = "request_id"
	ctxKeyUser        ctxKey = "user"
	ctxKeyCSRF        ctxKey = "csrf"
	ctxKeySessionID   ctxKey = "session_id"
	ctxKeyCause       ctxKey = "cause"
)

// causeBox carries the error behind a response to the request logger. Without it
// a 500 logs only "status=500" and the cause is lost.
type causeBox struct{ err error }

func recordCause(ctx context.Context, err error) {
	if box, ok := ctx.Value(ctxKeyCause).(*causeBox); ok && box.err == nil {
		box.err = err
	}
}

// RequestIDFrom returns the request id for a response body.
func RequestIDFrom(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyRequestID).(string); ok {
		return v
	}
	return ""
}

// UserFrom returns the authenticated user.
func UserFrom(ctx context.Context) (domain.User, bool) {
	u, ok := ctx.Value(ctxKeyUser).(domain.User)
	return u, ok
}

// SessionIDFrom returns the STORED session id (the token's hash) behind
// the cookie: the form session management (list/revoke/logout) compares
// against auth_sessions.id. The raw cookie value never travels further
// than Authenticate.
func SessionIDFrom(ctx context.Context) string {
	v, _ := ctx.Value(ctxKeySessionID).(string)
	return v
}

// requestID stamps every request and response.
func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			id = middleware.GetReqID(r.Context())
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKeyRequestID, id)))
	})
}

// requestLogger writes one structured line per request. It logs the route
// pattern, not the raw path, so a thousand ids do not become a thousand keys.
func requestLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			box := &causeBox{}
			r = r.WithContext(context.WithValue(r.Context(), ctxKeyCause, box))

			defer func() {
				if p := recover(); p != nil {
					// Log the route pattern, never the raw path: paths here
					// can carry capability tokens (/checkin/{token}/...),
					// and a panic line must not become a token leak.
					pattern := "unmatched"
					if rc := chi.RouteContext(r.Context()); rc != nil && rc.RoutePattern() != "" {
						pattern = rc.RoutePattern()
					}
					log.Error("panic", "panic", p, "route", pattern,
						"request_id", RequestIDFrom(r.Context()))
					writeProblem(ww, r, errs.Internal(nil))
					return
				}

				route := chi.RouteContext(r.Context())
				pattern := "unmatched"
				if route != nil && route.RoutePattern() != "" {
					pattern = route.RoutePattern()
				}

				attrs := []any{
					"method", r.Method,
					"route", pattern,
					"status", ww.Status(),
					"bytes", ww.BytesWritten(),
					"ms", time.Since(start).Milliseconds(),
					"request_id", RequestIDFrom(r.Context()),
				}
				if u, ok := UserFrom(r.Context()); ok {
					attrs = append(attrs, "actor", u.ID)
				}
				if box.err != nil {
					attrs = append(attrs, "cause", box.err.Error())
				}

				switch {
				case ww.Status() >= 500:
					log.Error("request", attrs...)
				case ww.Status() >= 400:
					log.Warn("request", attrs...)
				default:
					log.Info("request", attrs...)
				}
			}()

			next.ServeHTTP(ww, r)
		})
	}
}

// requireSession resolves the cookie and refuses anything without one.
func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(cookieName(sessionCookie, s.Config.Env != "dev"))
		if err != nil || cookie.Value == "" {
			writeProblem(w, r, errs.Unauthenticated())
			return
		}

		// Group middleware runs before the handler deadline, including for SSE.
		authCtx, cancel := context.WithTimeout(r.Context(), requestTimeout)
		user, csrf, storedID, err := s.Auth.Authenticate(authCtx, cookie.Value)
		cancel()
		if err != nil {
			writeProblem(w, r, err)
			return
		}

		// SEC-004: an initial credential grants only the password change
		// (plus reading who is signed in and signing out). Everything else
		// waits until the password is replaced, so an initial password can
		// never operate the system indefinitely.
		if user.MustChangePassword && !mustChangeAllowedPath(r.URL.Path) {
			writeProblem(w, r, errs.PasswordChangeRequired())
			return
		}

		// Refresh the double-submit cookie from the session token on every
		// authenticated request, mirroring the student door. The student
		// door shares this cookie name, so a browser that used it carries a
		// student token here and every staff mutation 403s until the staff
		// cookie is rewritten — this response rewrites it, so the next
		// request (including after a plain page reload) sends the right one.
		http.SetCookie(w, &http.Cookie{
			Name:     cookieName(csrfCookie, s.Config.Env != "dev"),
			Value:    csrf,
			Path:     "/",
			Secure:   s.Config.Env != "dev",
			SameSite: http.SameSiteLaxMode,
		})

		ctx := context.WithValue(r.Context(), ctxKeyUser, user)
		ctx = context.WithValue(ctx, ctxKeyCSRF, csrf)
		ctx = context.WithValue(ctx, ctxKeySessionID, storedID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// mustChangeAllowedPath reports whether a must-change session may reach
// this path: changing the password, confirming the session, or ending it.
func mustChangeAllowedPath(path string) bool {
	for _, suffix := range []string{"/auth/me", "/auth/logout", "/auth/password/change"} {
		if strings.HasSuffix(path, suffix) {
			return true
		}
	}
	return false
}

// requirePermission gates a route on one of the fixed permission flags.
func requirePermission(p domain.Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, ok := UserFrom(r.Context())
			if !ok {
				writeProblem(w, r, errs.Unauthenticated())
				return
			}
			if !user.Can(p) {
				writeProblem(w, r, errs.Forbidden("You do not have access to this part of the system."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// requireCSRF checks the double-submit token on every mutation. SameSite=Lax
// already blocks most of this; the token closes the rest for ten lines.
func requireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}

		expected, _ := r.Context().Value(ctxKeyCSRF).(string)

		// The header is required. Falling back to the cookie would make the
		// check a comparison of the cookie to itself, which a cross-site
		// request that carries the cookie would pass.
		given := r.Header.Get("X-CSRF-Token")
		if !service.CheckCSRF(expected, given) {
			writeProblem(w, r, errs.Forbidden("That request was missing its security token. Reload the page and try again."))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP prefers the forwarded header only when the proxy is trusted.
func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if v := r.Header.Get("X-Forwarded-For"); v != "" {
			if i := strings.IndexByte(v, ','); i > 0 {
				v = v[:i]
			}
			return strings.TrimSpace(v)
		}
		if v := r.Header.Get("X-Real-Ip"); v != "" {
			return strings.TrimSpace(v)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// requestTimeout bounds ordinary API handlers. Without a
// per-request deadline a stalled query holds its goroutine and pool
// connection indefinitely -- at classroom scale that is an outage that
// looks like slowness. The stream route is exempt (it ends on client
// disconnect), imports get longer (5,000 synchronous row transactions;
// their batch records now survive interruption regardless), and health
// keeps its own tighter DB ping inside the store.
//
// Deadlines are attached per route at registration (mount, routes.go):
// a global middleware runs before routing, when the route pattern the
// old policy switched on is still empty, so every handler silently
// inherited the ordinary 30s — streams died at 30s and imports timed
// out mid-batch (S07).
const (
	requestTimeout = 30 * time.Second
	importTimeout  = 2 * time.Minute
)

// deadlineForPattern is the timeout policy for one registered route
// pattern. ok=false means no request deadline (health, room streams).
func deadlineForPattern(pattern string) (time.Duration, bool) {
	switch {
	case pattern == "/healthz" || pattern == "/readyz" || strings.HasSuffix(pattern, "/stream"):
		return 0, false
	case strings.Contains(pattern, "/imports/") || strings.HasSuffix(pattern, "/adjustments/import"):
		return importTimeout, true
	default:
		return requestTimeout, true
	}
}

func withDeadline(d time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), d)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// securityHeaders is the SEC-003 header set, applied to every response class
// (API JSON, problems, CSV/XLSX downloads, media, SPA, SSE) by the router
// chain. Per-class cache policy stays where it is owned: writeJSON/writeCSV
// set no-store, hashed assets and public media keep immutable caching, the
// SPA index keeps no-cache, and this middleware never touches Cache-Control.
//
// CSP rationale, per directive (sources discovered from the built app, not
// guessed): script/style/connect/worker/manifest are same-origin (the binary
// serves the built SPA and the API on one origin; SSE is same-origin
// EventSource). img-src adds data: (inline favicon), blob: (upload previews
// via createObjectURL), and the legacy media host (config MediaBaseURL:
// synced course/reward images still referenced by URL). frame-src is exactly
// the two sanctioned embed hosts the rich-text sanitizer emits
// (sanitize.ts: youtube-nocookie, player.vimeo). media-src blob:/data: covers
// file previews; the QR scanner's camera stream is a MediaStream, not a
// media-element fetch, and is governed by Permissions-Policy camera=(self)
// below. object-src 'none' kills plugin content; base-uri/form-action 'self'
// pin the remaining navigation sinks; frame-ancestors 'none' denies
// clickjacking embedding outright. upgrade-insecure-requests is deliberately
// absent: in dev the app is served over plain HTTP and the directive would
// rewrite same-origin requests the dev server cannot satisfy; HSTS (non-dev
// only) carries the transport upgrade in deployment instead.
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self'; " +
	"img-src 'self' data: blob: https://warwick-content.humantix.cloud; " +
	"font-src 'self'; " +
	"connect-src 'self'; " +
	"frame-src https://www.youtube-nocookie.com https://player.vimeo.com; " +
	"media-src 'self' blob: data:; " +
	"worker-src 'self'; " +
	"manifest-src 'self'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// permissionsPolicy is minimal: the camera is the one capability the product
// uses (QR scanning, same-origin only); everything else listed is denied.
const permissionsPolicy = "camera=(self), microphone=(), geolocation=(), payment=()"

func securityHeaders(cfg *config.Config) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", contentSecurityPolicy)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Permissions-Policy", permissionsPolicy)
			h.Set("X-Frame-Options", "DENY")
			// HSTS only outside dev: it is meaningless (and harmful) on the
			// plain-HTTP dev server. Deployment requires a TLS-terminating
			// edge in front of the binary (see README); browsers honour this
			// header only over HTTPS, so a misdeployment that skips TLS gets
			// no protection from it.
			if cfg == nil || cfg.Env != "dev" {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}
