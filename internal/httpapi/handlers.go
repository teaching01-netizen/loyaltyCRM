package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

// ---------------------------------------------------------------------------
// Health
// ---------------------------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{
		Status:  "ok",
		UptimeS: int64(time.Since(s.Started).Seconds()),
	})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.Ping(r.Context()); err != nil {
		writeProblem(w, r, errs.Internal(err))
		return
	}
	writeJSON(w, http.StatusOK, readyResponse{Status: "ok", Database: "ok"})
}

// ---------------------------------------------------------------------------
// Auth
// ---------------------------------------------------------------------------

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in loginRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	session, err := s.Auth.SignIn(r.Context(), in.Email, in.Password,
		clientIP(r, s.Config.TrustProxy), r.UserAgent())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	secure := s.Config.Env != "dev"
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    session.ID,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  session.ExpiresAt,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookie,
		Value:    session.CSRFToken,
		Path:     "/",
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  session.ExpiresAt,
	})

	writeJSON(w, http.StatusOK, toMe(session.User, session.CSRFToken))
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.Auth.SignOut(r.Context(), SessionIDFrom(r.Context())); err != nil {
		writeProblem(w, r, err)
		return
	}
	for _, name := range []string{sessionCookie, csrfCookie} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1})
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}
	csrf, _ := r.Context().Value(ctxKeyCSRF).(string)

	writeJSON(w, http.StatusOK, toMe(user, csrf))
}

// ---------------------------------------------------------------------------
// Courses and students
// ---------------------------------------------------------------------------

func (s *Server) handleCourses(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = parsed
	}

	var status *bool
	switch r.URL.Query().Get("status") {
	case "":
	case "active":
		v := true
		status = &v
	case "inactive":
		v := false
		status = &v
	default:
		writeProblem(w, r, errs.FieldValidation("status", "Status must be active or inactive."))
		return
	}

	loc := time.UTC
	if s.Config != nil && s.Config.BangkokLocation != nil {
		loc = s.Config.BangkokLocation
	}
	var from, to *time.Time
	if raw := r.URL.Query().Get("from"); raw != "" {
		t, perr := time.ParseInLocation("2006-01-02", raw, loc)
		if perr != nil {
			writeProblem(w, r, errs.FieldValidation("from", "That date is not valid."))
			return
		}
		from = &t
	}
	if raw := r.URL.Query().Get("to"); raw != "" {
		t, perr := time.ParseInLocation("2006-01-02", raw, loc)
		if perr != nil {
			writeProblem(w, r, errs.FieldValidation("to", "That date is not valid."))
			return
		}
		to = &t
	}

	filter := service.CourseFilter{
		Query:           r.URL.Query().Get("q"),
		Limit:           limit,
		IncludeArchived: queryBool(r, "include_archived"),
		Status:          status,
		From:            from,
		To:              to,
	}
	// catalogSvc (server.go) is the pre-filter interface; the wired Catalog
	// offers the filtered read, and a Catalog without it must not silently
	// ignore a filter the coordinator asked for.
	var courses service.CourseList
	var err error
	if filtered, ok := s.Catalog.(interface {
		CoursesFiltered(ctx context.Context, f service.CourseFilter) (service.CourseList, error)
	}); ok {
		courses, err = filtered.CoursesFiltered(r.Context(), filter)
	} else if status != nil || from != nil || to != nil {
		err = errs.Internal(errors.New("catalog does not support course filters"))
	} else {
		courses, err = s.Catalog.Courses(r.Context(), filter.Query, limit, filter.IncludeArchived)
	}
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	out := make([]courseResponse, 0, len(courses.Courses))
	for _, c := range courses.Courses {
		out = append(out, toCourse(c))
	}
	writeJSON(w, http.StatusOK, courseListResponse{
		Courses:   out,
		Total:     courses.Total,
		Truncated: courses.Truncated,
	})
}

func (s *Server) handleCourse(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "courseID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	course, err := s.Catalog.CourseByID(r.Context(), id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toCourseDetail(course))
}

func (s *Server) handleStudents(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = parsed
	}

	students, err := s.Catalog.Students(r.Context(), r.URL.Query().Get("q"), limit)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	out := make([]studentResponse, 0, len(students))
	for _, st := range students {
		out = append(out, toStudent(st))
	}
	writeJSON(w, http.StatusOK, studentListResponse{Students: out})
}
