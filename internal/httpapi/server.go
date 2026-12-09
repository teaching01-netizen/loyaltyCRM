package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/realtime"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/webui"
)

const (
	sessionCookie = "sid"
	csrfCookie    = "csrf"
)

// Server holds every dependency the handlers need.
type Server struct {
	cfg      *config.Config
	log      *slog.Logger
	db       *store.Store
	auth     *service.Auth
	attend   *service.Attendance
	points   *service.Points
	rewards  *service.Rewards
	catalog  *service.Catalog
	admin    *service.Admin
	hub      *realtime.Hub
	qrGen    *qr.Generator
	students *service.Student
	audit    *service.Audit
	started  time.Time
}

// Deps is what main assembles.
type Deps struct {
	Config   *config.Config
	Log      *slog.Logger
	DB       *store.Store
	Auth     *service.Auth
	Attend   *service.Attendance
	Points   *service.Points
	Rewards  *service.Rewards
	Catalog  *service.Catalog
	Admin    *service.Admin
	Hub      *realtime.Hub
	QR       *qr.Generator
	Students *service.Student
	Audit    *service.Audit
	Started  time.Time
}

// New builds the server.
func New(d Deps) *Server {
	return &Server{
		cfg:      d.Config,
		log:      d.Log,
		db:       d.DB,
		auth:     d.Auth,
		attend:   d.Attend,
		points:   d.Points,
		rewards:  d.Rewards,
		catalog:  d.Catalog,
		admin:    d.Admin,
		hub:      d.Hub,
		qrGen:    d.QR,
		students: d.Students,
		audit:    d.Audit,
		started:  d.Started,
	}
}

// Router assembles the middleware chain and mounts the route tables.
//
// Order is deliberate: request id first so every log line has one, recoverer
// before the logger so a panic is still logged with its request, and the
// logger before the handlers so every response is recorded. The middleware a
// group needs is the group's; the permission a route needs is the route's.
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()

	r.Use(chimw.RequestID)
	if s.cfg.TrustProxy {
		r.Use(chimw.RealIP)
	}
	r.Use(requestID)
	r.Use(chimw.Recoverer)
	r.Use(requestLogger(s.log))
	r.Use(chimw.Compress(5))

	// Health, unauthenticated and outside the timeout.
	mount(r, s.healthRoutes())

	r.Route("/api/v1", func(r chi.Router) {
		// The staff door. Login is throttled inside the service.
		mount(r, s.authRoutes())
		r.Group(func(r chi.Router) {
			r.Use(s.requireSession)
			mount(r, s.authSessionRoutes())
		})

		// A signed-in student's own home, with their classes and their credit.
		r.Route("/student", func(r chi.Router) {
			mount(r, s.studentLoginRoutes())
			r.Group(func(r chi.Router) {
				r.Use(s.requireStudent)
				mount(r, s.studentRoutes())
			})
		})

		// The student surface is public: the QR token is the capability.
		r.Route("/checkin/{token}", func(r chi.Router) {
			mount(r, s.checkInPublicRoutes())
			r.Group(func(r chi.Router) {
				r.Use(s.requireStudent)
				mount(r, s.checkInStudentRoutes())
			})
		})

		// Everything below needs a staff session and its CSRF token.
		r.Group(func(r chi.Router) {
			r.Use(s.requireSession)
			r.Use(requireCSRF)
			mount(r, s.staffRoutes())
		})
	})

	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, r, errs.Validation("That method is not allowed here."))
	})

	// Mounted last, so its catch-all is the one that survives: a client route
	// must never answer with the API's 404 body.
	s.mountStatic(r)

	return r
}

// permission is a small helper so route registration reads clearly.
func permission(p domain.Permission) func(http.Handler) http.Handler {
	return requirePermission(p)
}

// mountStatic serves the built single-page app. In development it reads a folder
// from disk so a Vite build is picked up without rebuilding the Go binary; in a
// release build it reads the copy embedded in the binary and the two are one file.
func (s *Server) mountStatic(r chi.Router) {
	if s.cfg.StaticDir == "" {
		files, err := webui.Files()
		if err != nil {
			s.log.Warn("embedded app missing", "err", err)
			return
		}
		s.serveApp(r, files)
		return
	}
	s.serveApp(r, os.DirFS(s.cfg.StaticDir))
}

func (s *Server) serveApp(r chi.Router, files fs.FS) {
	server := http.FileServer(http.FS(files))

	r.NotFound(func(w http.ResponseWriter, req *http.Request) {
		// An unknown API path keeps a problem body: a client parsing JSON must
		// not receive index.html.
		if strings.HasPrefix(req.URL.Path, "/api/") {
			writeProblem(w, req, errs.NotFound("address"))
			return
		}
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			writeProblem(w, req, errs.NotFound("address"))
			return
		}

		// A real file (a bundle, a stylesheet) is served as itself. Anything
		// else is a client route, and the router owns that path, so it gets the
		// app's index and React Router resolves it.
		_, statErr := fs.Stat(files, strings.TrimPrefix(req.URL.Path, "/"))
		switch {
		case statErr != nil && strings.HasPrefix(req.URL.Path, "/assets/"):
			// A missing build asset is a stale tab asking for a chunk a
			// newer deploy replaced. Answer 404 -- not the SPA index: the
			// client's chunk loader reads a 404 as "reload for the new
			// bundle", while HTML served as JavaScript is an opaque
			// parse failure.
			w.WriteHeader(http.StatusNotFound)
			return
		case statErr != nil:
			req.URL.Path = "/"
		}
		// Hashed build assets are immutable by name: a repeat visit (the same
		// student, the same phone) should never re-download or revalidate
		// them. The index is the opposite: it is how a new bundle is found,
		// so it must never be cached.
		if strings.HasPrefix(req.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else if req.URL.Path == "/" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		server.ServeHTTP(w, req)
	})
}
