package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

// ---------------------------------------------------------------------------
// Health
// ---------------------------------------------------------------------------

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{
		Status:  "ok",
		Version: s.cfg.Env,
		UptimeS: int64(time.Since(s.started).Seconds()),
	})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Ping(r.Context()); err != nil {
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

	session, err := s.auth.SignIn(r.Context(), in.Email, in.Password,
		clientIP(r, s.cfg.TrustProxy), r.UserAgent())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	secure := s.cfg.Env != "dev"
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
	if err := s.auth.SignOut(r.Context(), SessionIDFrom(r.Context())); err != nil {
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

	courses, err := s.catalog.Courses(r.Context(), r.URL.Query().Get("q"), limit, queryBool(r, "include_archived"))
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

	course, err := s.catalog.CourseByID(r.Context(), id)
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

	students, err := s.catalog.Students(r.Context(), r.URL.Query().Get("q"), limit)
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

// ---------------------------------------------------------------------------
// Room
// ---------------------------------------------------------------------------

func (s *Server) handleRoom(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	room, err := s.attend.Room.State(r.Context(), id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toRoom(room))
}

func (s *Server) handleOpenRoom(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())

	room, err := s.attend.Room.Open(r.Context(), id, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toRoom(room))
}

func (s *Server) handleCloseRoom(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())

	if err := s.attend.Room.Close(r.Context(), id, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRotateQR(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())

	payload, err := s.attend.Room.Rotate(r.Context(), id, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toQR(payload))
}

func (s *Server) handleRestartQR(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	user, _ := UserFrom(r.Context())

	payload, err := s.attend.Room.Restart(r.Context(), id, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toQR(payload))
}

// handleStream is the SSE endpoint. It never returns a problem body: once the
// headers are written the only way to report a failure is to close the stream and
// let EventSource reconnect.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeProblem(w, r, errs.Internal(fmt.Errorf("streaming unsupported")))
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	var lastID int64
	if raw := r.Header.Get("Last-Event-ID"); raw != "" {
		lastID, _ = strconv.ParseInt(raw, 10, 64)
	}

	events, cancel := s.hub.Subscribe(id, lastID)
	defer cancel()

	fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return

		case ev, ok := <-events:
			if !ok {
				return
			}
			if _, err := fmt.Fprint(w, formatEvent(ev.Type, ev.ID, ev.Data)); err != nil {
				return
			}
			flusher.Flush()

		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// ---------------------------------------------------------------------------
// Points and awards
// ---------------------------------------------------------------------------

type awardRequest struct {
	StudentID uuid.UUID `json:"student_id"`
	Points    int32     `json:"points"`
}

func (s *Server) handleAward(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in awardRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	balance, err := s.attend.Award.Class(r.Context(), sessionID, in.StudentID, in.Points, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, awardResponse{
		StudentID: in.StudentID,
		Points:    in.Points,
		Balance:   balance,
	})
}

type correctRequest struct {
	Points int32  `json:"points"`
	Reason string `json:"reason"`
}

func (s *Server) handleCorrect(w http.ResponseWriter, r *http.Request) {
	entryID, err := pathInt(r, "entryID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in correctRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	if in.Reason == "" {
		in.Reason = "staff correction"
	}

	balance, err := s.attend.Award.Correct(r.Context(), entryID, in.Reason, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, balanceResponse{Balance: balance})
}

func (s *Server) handleLedger(w http.ResponseWriter, r *http.Request) {
	studentID, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	ledger, err := s.points.StudentLedger(r.Context(), studentID, r.URL.Query().Get("month"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toLedger(ledger))
}

type adjustRequest struct {
	Points int32  `json:"points"`
	Reason string `json:"reason"`
}

func (s *Server) handleAdjustment(w http.ResponseWriter, r *http.Request) {
	studentID, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	var in adjustRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	balance, err := s.points.Adjust(r.Context(), studentID, in.Points, in.Reason, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, balanceResponse{Balance: balance})
}

// ---------------------------------------------------------------------------
// Absences
// ---------------------------------------------------------------------------

func (s *Server) handleAbsences(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	report, err := s.attend.Absences.Report(r.Context(), sessionID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toAbsences(report))
}

func (s *Server) handleAbsencesCSV(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	report, err := s.attend.Absences.Report(r.Context(), sessionID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	rows := make([][]string, 0, len(report.Absent))
	for _, a := range report.Absent {
		rows = append(rows, []string{
			a.Student.WCode, a.Student.DisplayName(), a.Student.School, a.Note, a.NoteBy,
		})
	}
	writeCSV(w, "absences.csv",
		[]string{"wcode", "full_name", "school", "note", "note_by"}, rows)
}

type manualCheckInRequest struct {
	StudentID uuid.UUID `json:"student_id"`
	Note      string    `json:"note"`
}

func (s *Server) handleManualCheckIn(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in manualCheckInRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.attend.CheckIn.Manual(r.Context(), sessionID, in.StudentID, in.Note, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) handleUndoManualCheckIn(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	studentID, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.attend.CheckIn.Undo(r.Context(), sessionID, studentID, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type noteAbsenceRequest struct {
	Note string `json:"note"`
}

func (s *Server) handleNoteAbsence(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	studentID, err := uuid.Parse(paramOrNotFound(r, "studentID"))
	if err != nil {
		writeProblem(w, r, errs.FieldValidation("studentID", "That student id is not valid."))
		return
	}

	var in noteAbsenceRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.attend.Absences.Note(r.Context(), sessionID, studentID, in.Note, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// ---------------------------------------------------------------------------
// Student surface
// ---------------------------------------------------------------------------

func (s *Server) handleCheckInInfo(w http.ResponseWriter, r *http.Request) {
	token := paramOrNotFound(r, "token")

	info, err := s.attend.CheckIn.Info(r.Context(), token)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, checkInInfoResponse{
		Valid:       true,
		CourseName:  info.CourseName,
		SessionName: info.SessionName,
		ExpiresAt:   info.ExpiresAt,
	})
}

type publicCheckInRequest struct {
	WCode string `json:"wcode"`
}

func (s *Server) handleCheckIn(w http.ResponseWriter, r *http.Request) {
	token := paramOrNotFound(r, "token")

	var in publicCheckInRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	outcome, err := s.attend.CheckIn.ByToken(r.Context(), token, in.WCode)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	status := http.StatusCreated
	if outcome.Already {
		status = http.StatusOK
	}
	writeJSON(w, status, toPublicCheckIn(outcome))
}

// ---------------------------------------------------------------------------
// Rewards
// ---------------------------------------------------------------------------

func (s *Server) handleRewards(w http.ResponseWriter, r *http.Request) {
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = parsed
	}

	rewards, err := s.rewards.List(r.Context(), r.URL.Query().Get("q"), limit)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toRewards(rewards))
}

func (s *Server) handleRedemptions(w http.ResponseWriter, r *http.Request) {
	rewardID, err := queryInt(r, "reward_id")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	afterID, err := queryInt(r, "after")
	if err != nil {
		writeProblem(w, r, err)
		return
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, convErr := strconv.Atoi(raw)
		if convErr != nil {
			writeProblem(w, r, errs.FieldValidation("limit", "That limit is not a number."))
			return
		}
		limit = parsed
	}

	rows, err := s.rewards.Queue(r.Context(), service.QueueFilter{
		Status:   r.URL.Query().Get("status"),
		RewardID: rewardID,
		Query:    r.URL.Query().Get("q"),
		AfterID:  afterID,
		Limit:    limit,
	})
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toRedemptions(rows))
}

type deliverRequest struct {
	RedemptionIDs []int64 `json:"redemption_ids"`
}

func (s *Server) handleDeliver(w http.ResponseWriter, r *http.Request) {
	var in deliverRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	outcome, err := s.rewards.Deliver(r.Context(), in.RedemptionIDs, user)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, deliverResponse{Delivered: outcome.Done, Failed: toBulkFailures(outcome.Failed)})
}

type rejectRequest struct {
	Reason string `json:"reason"`
}

func (s *Server) handleReject(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "redemptionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	var in rejectRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	user, _ := UserFrom(r.Context())
	if err := s.rewards.Reject(r.Context(), id, in.Reason, user); err != nil {
		writeProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
