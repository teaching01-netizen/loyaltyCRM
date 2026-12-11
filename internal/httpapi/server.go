package httpapi

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/realtime"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/webui"
)

const (
	sessionCookie = "sid"
	csrfCookie    = "csrf"
	// studentCSRFCookie MUST stay distinct from csrfCookie: the two doors
	// share a browser, and a shared name let student flows overwrite the
	// staff double-submit token (every staff mutation then 403'd until a
	// staff reload healed it via requireSession's refresh).
	studentCSRFCookie = "student_csrf"
)

// dbPinger is the one store capability the HTTP layer needs directly
// (the health check). Depending on this interface instead of the concrete
// store keeps the HTTP layer off the persistence types: main wires the
// store, handlers only ever ping.
type dbPinger interface {
	Ping(ctx context.Context) error
}

// AdminService is the admin write surface the handlers call, defined
// here (the consumer) rather than taken as the concrete service type:
// the facade in service satisfies it, and the handlers below read only
// these methods.
type AdminService interface {
	CreateCourse(ctx context.Context, d service.CourseDraft, actor domain.User) (int64, error)
	UpdateCourse(ctx context.Context, id int64, d service.CourseDraft, actor domain.User) error
	SetCourseActive(ctx context.Context, id int64, active bool, actor domain.User) error
	Enroll(ctx context.Context, courseID int64, studentIDs []uuid.UUID, actor domain.User) (service.EnrollResult, error)
	Unenroll(ctx context.Context, courseID int64, studentID uuid.UUID, actor domain.User) error
	EnrolledStudents(ctx context.Context, courseID int64) ([]domain.Student, error)
	CreateCampaign(ctx context.Context, d service.CampaignDraft, actor domain.User) (int64, error)
	UpdateCampaign(ctx context.Context, id int64, d service.CampaignDraft, actor domain.User) error
	Campaigns(ctx context.Context, kind string) ([]domain.Campaign, error)
	Teachers(ctx context.Context) ([]service.TeacherOption, error)
	CourseCampaigns(ctx context.Context, courseID int64) (service.CourseCampaignLinks, error)
	CreateStudent(ctx context.Context, d service.StudentDraft, actor domain.User) (uuid.UUID, error)
	UpdateStudent(ctx context.Context, id uuid.UUID, d service.StudentDraft, actor domain.User) error
	Terminate(ctx context.Context, id uuid.UUID, actor domain.User) error
	Reactivate(ctx context.Context, id uuid.UUID, actor domain.User) error
	CreateReward(ctx context.Context, d service.RewardDraft, actor domain.User) (int64, error)
	UpdateReward(ctx context.Context, id int64, d service.RewardDraft, actor domain.User) error
	Staff(ctx context.Context) ([]service.StaffView, error)
	Roles(ctx context.Context) ([]domain.Role, error)
	CreateStaff(ctx context.Context, email, fullName, password string, roleID int64, actor domain.User) (uuid.UUID, error)
	SetStaffActive(ctx context.Context, id uuid.UUID, active bool, actor domain.User) error
	SetStaffRole(ctx context.Context, id uuid.UUID, roleID int64, actor domain.User) error
	SetRolePermissions(ctx context.Context, id int64, permissions []domain.Permission, actor domain.User) (domain.Role, error)
	CreateRole(ctx context.Context, name string, permissions []domain.Permission, actor domain.User) (domain.Role, error)
	DeleteRole(ctx context.Context, id int64, actor domain.User) error
	ResetStaffPassword(ctx context.Context, id uuid.UUID, password string, actor domain.User) error
	MySessions(ctx context.Context, userID uuid.UUID) ([]service.SessionView, error)
	RevokeSession(ctx context.Context, userID uuid.UUID, sessionID string) (bool, error)
}

// MigrationService is the migration surface the handlers call, defined
// here (the consumer) and satisfied directly by internal/legacy's Legacy
// (wired in the composition root). SyncConfigured is deliberately not
// part of it: its datum rides in Jobs' bool result.
type MigrationService interface {
	ExportBundle(ctx context.Context, from, to time.Time, fromLabel, toLabel string, actor domain.User) ([]byte, service.BundleManifest, error)
	StageBundle(ctx context.Context, data []byte, actor domain.User) (service.UploadReportView, error)
	ApplyBundle(ctx context.Context, uploadID uuid.UUID, actor domain.User) (service.ApplyResultView, error)
	StartSync(ctx context.Context, actorID uuid.UUID) (int64, error)
	StartFullSync(ctx context.Context, actorID uuid.UUID) (int64, error)
	GetSyncJob(ctx context.Context, id int64) (service.SyncJobView, error)
	ApplySync(ctx context.Context, jobID int64, actorID uuid.UUID) (service.ApplyResultView, error)
	Jobs(ctx context.Context, limit int) ([]service.JobHistoryView, bool, error)
	FullSyncConfigured() bool
}

// Consumer interfaces: exactly the service methods handlers call, per area,
// defined here (the consumer) in service DTO terms. Compile-time proofs
// below pin each satisfied by its service type.
type authSvc interface {
	SignIn(ctx context.Context, email, password, ip, userAgent string) (service.Session, error)
	SignOut(ctx context.Context, sessionID string) error
	Authenticate(ctx context.Context, sessionID string) (domain.User, string, string, error)
}

type roomSvc interface {
	State(ctx context.Context, sessionID int64) (service.RoomView, error)
	Open(ctx context.Context, sessionID int64, actor domain.User) (service.RoomView, error)
	Close(ctx context.Context, sessionID int64, actor domain.User) error
	Rotate(ctx context.Context, sessionID int64, actor domain.User) (service.QRPayload, error)
	Restart(ctx context.Context, sessionID int64, actor domain.User) (service.QRPayload, error)
}

type checkInSvc interface {
	Manual(ctx context.Context, sessionID int64, studentID uuid.UUID, noteText string, actor domain.User) error
	Undo(ctx context.Context, sessionID int64, studentID uuid.UUID, actor domain.User) error
	Info(ctx context.Context, token string) (service.CheckInInfo, error)
	ByToken(ctx context.Context, token string, wcode string, ip string) (service.CheckInOutcome, error)
	ForStudent(ctx context.Context, token string, student domain.Student) (service.CheckInOutcome, error)
}

type absencesSvc interface {
	Report(ctx context.Context, sessionID int64) (service.AbsenceReport, error)
	Note(ctx context.Context, sessionID int64, studentID uuid.UUID, note string, actor domain.User) error
}

type pointsSvc interface {
	Movement(ctx context.Context, f service.MovementFilter) ([]service.MovementView, error)
	Balances(ctx context.Context, query string, limit int) ([]domain.Student, error)
	Presets(ctx context.Context) ([]service.PresetView, error)
	CreatePreset(ctx context.Context, reason string, points int32, actor domain.User) (service.PresetView, error)
	DeletePreset(ctx context.Context, id int64, actor domain.User) error
	AdjustByPreset(ctx context.Context, studentID uuid.UUID, presetID int64, actor domain.User) (int32, error)
	StudentLedger(ctx context.Context, studentID uuid.UUID, month string) (service.LedgerView, error)
}

type rewardsSvc interface {
	List(ctx context.Context, query string, limit int) ([]service.RewardView, error)
	Queue(ctx context.Context, f service.QueueFilter) ([]service.QueueRow, error)
	ExportQueue(ctx context.Context, f service.QueueFilter) ([]service.QueueRow, error)
	Deliver(ctx context.Context, ids []int64, actor domain.User) (service.BulkResult, error)
	Reject(ctx context.Context, id int64, reason string, actor domain.User) error
}

type catalogSvc interface {
	Courses(ctx context.Context, query string, limit int, includeArchived ...bool) (service.CourseList, error)
	CourseByID(ctx context.Context, id int64) (service.Course, error)
	Students(ctx context.Context, query string, limit int) ([]domain.Student, error)
}

type studentPocketSvc interface {
	Home(ctx context.Context, student domain.Student) (service.Home, error)
	CourseDetail(ctx context.Context, student domain.Student, courseID int64) (service.CourseDetail, error)
	Rewards(ctx context.Context, student domain.Student, sessionID int64) (service.Catalogue, error)
	Cancel(ctx context.Context, student domain.Student, redemptionID int64) (int32, error)
	Me(ctx context.Context, student domain.Student, month string, session *domain.Session) (service.Profile, error)
}

type capabilitySvc interface {
	IssueLogin(ctx context.Context, wcode, phone, ip, userAgent string) (service.Identified, error)
	IssueScan(ctx context.Context, token, wcode, ip, userAgent, reuseToken string) (service.Identified, error)
	Resolve(ctx context.Context, token string) (service.Resolved, error)
	ScanSession(ctx context.Context, token string) *domain.Session
	SignOut(ctx context.Context, token string) error
}

type ledgerWriter interface {
	AwardClass(ctx context.Context, sessionID int64, studentID uuid.UUID, pts int32, actor domain.User) (service.Result, error)
	AwardCampaign(ctx context.Context, campaignID int64, studentID uuid.UUID, actor domain.User) (service.Result, error)
	Correct(ctx context.Context, entryID int64, reason string, actor domain.User) (service.Result, error)
	Adjust(ctx context.Context, studentID uuid.UUID, pts int32, reason string, actor domain.User) (service.Result, error)
	Redeem(ctx context.Context, studentID uuid.UUID, rewardID int64) (service.Redeemed, error)
}

type adminCoursesSvc interface {
	CreateCourse(ctx context.Context, d service.CourseDraft, actor domain.User) (int64, error)
	UpdateCourse(ctx context.Context, id int64, d service.CourseDraft, actor domain.User) error
	SetCourseActive(ctx context.Context, id int64, active bool, actor domain.User) error
	Enroll(ctx context.Context, courseID int64, studentIDs []uuid.UUID, actor domain.User) (service.EnrollResult, error)
	Unenroll(ctx context.Context, courseID int64, studentID uuid.UUID, actor domain.User) error
	EnrolledStudents(ctx context.Context, courseID int64) ([]domain.Student, error)
	CreateCampaign(ctx context.Context, d service.CampaignDraft, actor domain.User) (int64, error)
	UpdateCampaign(ctx context.Context, id int64, d service.CampaignDraft, actor domain.User) error
	Campaigns(ctx context.Context, kind string) ([]domain.Campaign, error)
	Teachers(ctx context.Context) ([]service.TeacherOption, error)
	CourseCampaigns(ctx context.Context, courseID int64) (service.CourseCampaignLinks, error)
}

type adminStudentsSvc interface {
	CreateStudent(ctx context.Context, d service.StudentDraft, actor domain.User) (uuid.UUID, error)
	UpdateStudent(ctx context.Context, id uuid.UUID, d service.StudentDraft, actor domain.User) error
	Terminate(ctx context.Context, id uuid.UUID, actor domain.User) error
	Reactivate(ctx context.Context, id uuid.UUID, actor domain.User) error
}

type adminRewardsSvc interface {
	CreateReward(ctx context.Context, d service.RewardDraft, actor domain.User) (int64, error)
	UpdateReward(ctx context.Context, id int64, d service.RewardDraft, actor domain.User) error
}

type adminStaffSvc interface {
	Staff(ctx context.Context) ([]service.StaffView, error)
	Roles(ctx context.Context) ([]domain.Role, error)
	CreateStaff(ctx context.Context, email, fullName, password string, roleID int64, actor domain.User) (uuid.UUID, error)
	SetStaffActive(ctx context.Context, id uuid.UUID, active bool, actor domain.User) error
	SetStaffRole(ctx context.Context, id uuid.UUID, roleID int64, actor domain.User) error
	SetRolePermissions(ctx context.Context, id int64, permissions []domain.Permission, actor domain.User) (domain.Role, error)
	CreateRole(ctx context.Context, name string, permissions []domain.Permission, actor domain.User) (domain.Role, error)
	DeleteRole(ctx context.Context, id int64, actor domain.User) error
	ResetStaffPassword(ctx context.Context, id uuid.UUID, password string, actor domain.User) error
	MySessions(ctx context.Context, userID uuid.UUID) ([]service.SessionView, error)
	RevokeSession(ctx context.Context, userID uuid.UUID, sessionID string) (bool, error)
}

type auditSvc interface {
	List(ctx context.Context, f service.ListFilter) ([]service.AuditEntryView, error)
	Actions(ctx context.Context) ([]string, error)
}

type mediaSvc interface {
	Upload(ctx context.Context, data []byte, filename string, actor domain.User) (service.MediaView, error)
	Get(ctx context.Context, id uuid.UUID) (service.MediaView, error)
}

type importerSvc interface {
	ImportStudents(ctx context.Context, data []byte, filename string, actor domain.User) (service.ImportResult, error)
	ImportCampaigns(ctx context.Context, data []byte, filename string, actor domain.User) (service.ImportResult, error)
	ImportCourses(ctx context.Context, data []byte, filename string, actor domain.User) (service.ImportResult, error)
	ImportEnrollments(ctx context.Context, courseID int64, data []byte, filename string, actor domain.User) (service.ImportResult, error)
	ImportCampaignAwards(ctx context.Context, campaignID int64, data []byte, filename string, actor domain.User) (service.ImportResult, error)
}

type hubSvc interface {
	Subscribe(sessionID int64, lastID int64) (<-chan realtime.Event, func())
}

var (
	_ authSvc          = (*service.Auth)(nil)
	_ roomSvc          = (*service.Room)(nil)
	_ checkInSvc       = (*service.CheckIn)(nil)
	_ absencesSvc      = (*service.Absences)(nil)
	_ pointsSvc        = (*service.Points)(nil)
	_ rewardsSvc       = (*service.Rewards)(nil)
	_ catalogSvc       = (*service.Catalog)(nil)
	_ studentPocketSvc = (*service.Student)(nil)
	_ capabilitySvc    = (*service.Capability)(nil)
	_ ledgerWriter     = (*service.Ledger)(nil)
	_ adminCoursesSvc  = (*service.AdminCourses)(nil)
	_ adminStudentsSvc = (*service.AdminStudents)(nil)
	_ adminRewardsSvc  = (*service.AdminRewards)(nil)
	_ adminStaffSvc    = (*service.AdminStaff)(nil)
	_ auditSvc         = (*service.Audit)(nil)
	_ mediaSvc         = (*service.MediaService)(nil)
	_ importerSvc      = (*service.Importer)(nil)
	_ hubSvc           = (*realtime.Hub)(nil)
)

// Server holds every dependency the handlers need.
type Server struct {
	Config        *config.Config
	Log           *slog.Logger
	DB            dbPinger
	Started       time.Time
	Auth          authSvc
	Room          roomSvc
	CheckIn       checkInSvc
	Absences      absencesSvc
	Points        pointsSvc
	Rewards       rewardsSvc
	Catalog       catalogSvc
	AdminCourses  adminCoursesSvc
	AdminStudents adminStudentsSvc
	AdminRewards  adminRewardsSvc
	AdminStaff    adminStaffSvc
	Students      studentPocketSvc
	Capability    capabilitySvc
	Ledger        ledgerWriter
	Audit         auditSvc
	Media         mediaSvc
	Importer      importerSvc
	Migration     MigrationService
	Hub           hubSvc
}

// Deps is what main assembles.
type Deps struct {
	Config     *config.Config
	Log        *slog.Logger
	DB         dbPinger
	Auth       *service.Auth
	Attend     *service.Attendance
	Points     *service.Points
	Rewards    *service.Rewards
	Catalog    *service.Catalog
	Admin      AdminService
	Hub        *realtime.Hub
	QR         *qr.Generator
	Students   *service.Student
	Capability *service.Capability
	Ledger     *service.Ledger
	Audit      *service.Audit
	Media      *service.MediaService
	Importer   *service.Importer
	Migration  MigrationService
	Started    time.Time
}

// New builds the server.
func New(d Deps) *Server {
	return &Server{
		Config:        d.Config,
		Log:           d.Log,
		DB:            d.DB,
		Started:       d.Started,
		Auth:          d.Auth,
		Room:          d.Attend.Room,
		CheckIn:       d.Attend.CheckIn,
		Absences:      d.Attend.Absences,
		Points:        d.Points,
		Rewards:       d.Rewards,
		Catalog:       d.Catalog,
		AdminCourses:  d.Admin,
		AdminStudents: d.Admin,
		AdminRewards:  d.Admin,
		AdminStaff:    d.Admin,
		Students:      d.Students,
		Capability:    d.Capability,
		Ledger:        d.Ledger,
		Audit:         d.Audit,
		Media:         d.Media,
		Importer:      d.Importer,
		Migration:     d.Migration,
		Hub:           d.Hub,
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
	if s.Config.TrustProxy {
		r.Use(chimw.RealIP)
	}
	r.Use(requestID)
	r.Use(chimw.Recoverer)
	r.Use(requestLogger(s.Log))
	r.Use(requestDeadline)
	r.Use(chimw.Compress(5))

	// Health, unauthenticated and outside the timeout.
	mount(r, s.healthRoutes())

	// Uploaded images, public by design (see mediaRoutes). Mounted at the
	// root, not under /api/v1: stored image_url values are /media/<uuid>.
	mount(r, s.mediaRoutes())

	r.Route("/api/v1", func(r chi.Router) {
		// The staff door. Login is throttled inside the service.
		mount(r, s.authRoutes())
		// Same public images under the API prefix: MediaURL issues
		// /api/v1/media/<uuid> for uploads, while legacy-synced rows carry
		// /media/<uuid> (mounted at the root above). Both forms are stored.
		mount(r, s.mediaRoutes())
		r.Group(func(r chi.Router) {
			r.Use(s.requireSession)
			// Logout is a mutation: it takes the CSRF token like every
			// other staff mutation (the web client's sign-out goes through
			// the same api() helper). /auth/me is a GET and passes through.
			r.Use(requireCSRF)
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

	r.MethodNotAllowed(func(w http.ResponseWriter, req *http.Request) {
		if allow := allowHeader(r, req); allow != "" {
			w.Header().Set("Allow", allow)
		}
		writeProblem(w, req, errs.MethodNotAllowed("That method is not allowed here."))
	})

	// Mounted last, so its catch-all is the one that survives: a client route
	// must never answer with the API's 404 body.
	s.mountStatic(r)

	return r
}

// allowHeader enumerates, from the route table, the methods the request
// path accepts: chi reports that a path exists but not for this method and
// sets no Allow header of its own, so the 405 handler derives it by walking
// every registered pattern and matching the path against those for its own
// path. A 405 is a rare, client-error response, so the walk per request is
// fine and keeps the allowance from drifting from the tables.
func allowHeader(routes chi.Routes, req *http.Request) string {
	present := make(map[string]struct{})
	_ = chi.Walk(routes, func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if matchPattern(pattern, req.URL.Path) {
			present[method] = struct{}{}
		}
		return nil
	})
	order := []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions}
	var methods []string
	for _, m := range order {
		if _, ok := present[m]; ok {
			methods = append(methods, m)
			delete(present, m)
		}
	}
	for m := range present {
		methods = append(methods, m)
	}
	return strings.Join(methods, ", ")
}

// matchPattern reports whether a chi route pattern matches a request path:
// equal segment counts, static segments equal, and a {param} segment (or a
// catch-all) matching any single segment.
func matchPattern(pattern, path string) bool {
	psegs := strings.Split(pattern, "/")
	asegs := strings.Split(path, "/")
	for i, p := range psegs {
		if p == "*" {
			return true
		}
		if i >= len(asegs) {
			return false
		}
		switch {
		case p == asegs[i]:
		case strings.Contains(p, "{"):
			if asegs[i] == "" {
				return false
			}
		default:
			return false
		}
	}
	return len(psegs) == len(asegs)
}

// permission is a small helper so route registration reads clearly.
func permission(p domain.Permission) func(http.Handler) http.Handler {
	return requirePermission(p)
}

// mountStatic serves the built single-page app. In development it reads a folder
// from disk so a Vite build is picked up without rebuilding the Go binary; in a
// release build it reads the copy embedded in the binary and the two are one file.
func (s *Server) mountStatic(r chi.Router) {
	if s.Config.StaticDir == "" {
		files, err := webui.Files()
		if err != nil {
			s.Log.Warn("embedded app missing", "err", err)
			return
		}
		s.serveApp(r, files)
		return
	}
	s.serveApp(r, os.DirFS(s.Config.StaticDir))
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
