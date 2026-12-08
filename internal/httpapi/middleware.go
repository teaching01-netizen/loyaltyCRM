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

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

type ctxKey string

const (
	ctxKeyRequestID ctxKey = "request_id"
	ctxKeyUser      ctxKey = "user"
	ctxKeyCSRF      ctxKey = "csrf"
	ctxKeySessionID ctxKey = "session_id"
	ctxKeyCause     ctxKey = "cause"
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

// SessionIDFrom returns the session id behind the cookie.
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
					log.Error("panic", "panic", p, "path", r.URL.Path,
						"request_id", RequestIDFrom(r.Context()))
					writeProblem(ww, r, errs.Internal(nil))
					return
				}

				route := chi.RouteContext(r.Context())
				pattern := r.URL.Path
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
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || cookie.Value == "" {
			writeProblem(w, r, errs.Unauthenticated())
			return
		}

		user, csrf, err := s.auth.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			writeProblem(w, r, err)
			return
		}

		ctx := context.WithValue(r.Context(), ctxKeyUser, user)
		ctx = context.WithValue(ctx, ctxKeyCSRF, csrf)
		ctx = context.WithValue(ctx, ctxKeySessionID, cookie.Value)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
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
