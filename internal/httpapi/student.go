package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
)

const studentCookie = "student_sid"

type ctxKeyStudent ctxKey

// StudentFrom returns the identified student, if this request proved one.
func StudentFrom(ctx context.Context) (domain.Student, bool) {
	s, ok := ctx.Value(ctxKeyStudent("student")).(domain.Student)
	return s, ok
}

// setStudentCookie writes the one student cookie. MaxAge is explicit beside
// Expires because a browser may honour only one of them, and a remembered login
// must not quietly become a session cookie.
func setStudentCookie(w http.ResponseWriter, token string, expires time.Time, secure bool) {
	maxAge := int(time.Until(expires).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	http.SetCookie(w, &http.Cookie{
		Name:     studentCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
		MaxAge:   maxAge,
	})
}

// clearStudentCookie expires the cookie with the same attributes it was set
// with. A deletion that omits Secure or SameSite can leave the old cookie alive.
func clearStudentCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     studentCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// setStudentCSRFCookie writes the student session's double-submit CSRF
// cookie: readable by the web client (which echoes it in X-CSRF-Token on
// student unsafe methods), with the same attributes as the staff door's
// but a DISTINCT name (student_csrf) — sharing the staff door's "csrf"
// name let student flows clobber the staff token in the same browser.
// A zero expires leaves a session cookie; the middleware refreshes it on
// every authenticated student request.
func setStudentCSRFCookie(w http.ResponseWriter, token string, expires time.Time, secure bool) {
	c := &http.Cookie{
		Name:     studentCSRFCookie,
		Value:    token,
		Path:     "/",
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
	if !expires.IsZero() {
		c.Expires = expires
		c.MaxAge = int(time.Until(expires).Seconds())
		if c.MaxAge < 0 {
			c.MaxAge = 0
		}
	}
	http.SetCookie(w, c)
}

func clearStudentCSRFCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     studentCSRFCookie,
		Value:    "",
		Path:     "/",
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// requireStudent resolves the student cookie. It is separate from the staff
// session middleware on purpose: a student capability reaches no staff route, and
// a staff session reaches no student route.
func (s *Server) requireStudent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(studentCookie)
		if err != nil || cookie.Value == "" {
			writeProblem(w, r, errs.Unauthenticated())
			return
		}

		resolved, err := s.Capability.Resolve(r.Context(), cookie.Value)
		if err != nil {
			writeProblem(w, r, err)
			return
		}

		// Double-submit CSRF for student mutations, mirroring the staff
		// door. The cookie is refreshed before the check, so a browser that
		// lost it recovers on the next response -- including a 403 here.
		secure := s.Config.Env != "dev"
		var csrfExpiry time.Time
		if resolved.RenewedExpiry != nil {
			csrfExpiry = *resolved.RenewedExpiry
		}
		setStudentCSRFCookie(w, resolved.CSRFToken, csrfExpiry, secure)
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if !service.CheckCSRF(resolved.CSRFToken, r.Header.Get("X-CSRF-Token")) {
				writeProblem(w, r, errs.Forbidden("That request was missing its security token. Reload the page and try again."))
				return
			}
		}

		// A login is renewed on use, at most once an hour, decided inside
		// Resolve. Re-issuing the cookie with the new expiry is what carries
		// it past a browser's 400-day cap; a scan is never renewed, so its
		// thirty minutes stay fixed.
		if resolved.RenewedExpiry != nil {
			setStudentCookie(w, cookie.Value, *resolved.RenewedExpiry, s.Config.Env != "dev")
		}

		ctx := context.WithValue(r.Context(), ctxKeyStudent("student"), resolved.Student)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type identifyRequest struct {
	WCode string `json:"wcode"`
}

// handleIdentify proves a W-code once and returns a short capability, so the
// student does not retype their number on every screen.
func (s *Server) handleIdentify(w http.ResponseWriter, r *http.Request) {
	token := paramOrNotFound(r, "token")

	var in identifyRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	// The cookie this browser already holds, if any. The service reuses it when
	// it belongs to the same student, so a scan never shortens a login and never
	// leaves an orphan 30-minute row behind.
	reuse := ""
	if cookie, err := r.Cookie(studentCookie); err == nil {
		reuse = cookie.Value
	}

	identified, err := s.Capability.IssueScan(r.Context(), token, in.WCode,
		clientIP(r, s.Config.TrustProxy), r.UserAgent(), reuse)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	setStudentCookie(w, identified.Token, identified.ExpiresAt, s.Config.Env != "dev")
	setStudentCSRFCookie(w, identified.CSRFToken, identified.ExpiresAt, s.Config.Env != "dev")
	writeJSON(w, http.StatusOK, toStudentRow(identified.Student))
}

// handleStudentRewards is the catalogue as one student sees it.
func (s *Server) handleStudentRewards(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	session := s.Capability.ScanSession(r.Context(), paramOrNotFound(r, "token"))
	var sessionID int64
	if session != nil {
		sessionID = session.ID
	}
	catalogue, err := s.Students.Rewards(r.Context(), student, sessionID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toCatalogue(catalogue))
}

type studentRedeemRequest struct {
	RewardID int64 `json:"reward_id"`
}

func (s *Server) handleStudentRedeem(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	var in studentRedeemRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}
	if in.RewardID <= 0 {
		writeProblem(w, r, errs.FieldValidation("reward_id", "Pick a reward."))
		return
	}

	out, err := s.Ledger.Redeem(r.Context(), student.ID, in.RewardID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, redeemedResponse{
		RedemptionID: out.RedemptionID,
		Points:       out.Points,
		Balance:      out.Balance,
	})
}

func (s *Server) handleStudentCancel(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	id, err := pathInt(r, "redemptionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	balance, err := s.Students.Cancel(r.Context(), student, id)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, balanceResponse{Balance: balance})
}

func (s *Server) handleStudentMe(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	session := s.Capability.ScanSession(r.Context(), paramOrNotFound(r, "token"))
	profile, err := s.Students.Me(r.Context(), student, r.URL.Query().Get("month"), session)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toProfile(profile, s.Config.CollectionPlace, s.Config.CollectionHours))
}

// handleStudentBag is the same profile without a class token: the bag and the
// ledger belong to the student, not to a code a teacher happened to project.
func (s *Server) handleStudentBag(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	profile, err := s.Students.Me(r.Context(), student, r.URL.Query().Get("month"), nil)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toProfile(profile, s.Config.CollectionPlace, s.Config.CollectionHours))
}

// handleStudentCatalogue is the rewards list from the student's own home, where
// no class token exists. The service falls back to the class value of their
// enrolled courses, so the distance still reads in classes.
func (s *Server) handleStudentCatalogue(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	catalogue, err := s.Students.Rewards(r.Context(), student, 0)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toCatalogue(catalogue))
}

func (s *Server) handleStudentSignOut(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(studentCookie); err == nil {
		_ = s.Capability.SignOut(r.Context(), cookie.Value)
	}
	clearStudentCookie(w, s.Config.Env != "dev")
	clearStudentCSRFCookie(w, s.Config.Env != "dev")
	w.WriteHeader(http.StatusNoContent)
}

// handleStudentCheckIn is the scan once the student is identified: the W-code
// comes from the session, not from the body, so a scan belongs to the person
// holding the phone.
func (s *Server) handleStudentCheckIn(w http.ResponseWriter, r *http.Request) {
	token := paramOrNotFound(r, "token")

	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	outcome, err := s.CheckIn.ForStudent(r.Context(), token, student)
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
// Student sign-in, with a number and a phone
// ---------------------------------------------------------------------------

type studentLoginRequest struct {
	WCode string `json:"wcode"`
	Phone string `json:"phone"`
}

// handleStudentLogin signs a student in without a class token, so points and
// rewards are reachable at home rather than only in a corridor.
func (s *Server) handleStudentLogin(w http.ResponseWriter, r *http.Request) {
	var in studentLoginRequest
	if err := decodeStrict(r, &in); err != nil {
		writeProblem(w, r, err)
		return
	}

	identified, err := s.Capability.IssueLogin(r.Context(), in.WCode, in.Phone,
		clientIP(r, s.Config.TrustProxy), r.UserAgent())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	setStudentCookie(w, identified.Token, identified.ExpiresAt, s.Config.Env != "dev")
	setStudentCSRFCookie(w, identified.CSRFToken, identified.ExpiresAt, s.Config.Env != "dev")
	writeJSON(w, http.StatusOK, toStudentRow(identified.Student))
}

func (s *Server) handleStudentHome(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	home, err := s.Students.Home(r.Context(), student)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toHome(home))
}

// handleStudentCourseDetail is one enrolled course for the signed-in
// student: its meta, every session, and progress counted server-side.
func (s *Server) handleStudentCourseDetail(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	courseID, err := pathInt(r, "courseId")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	detail, err := s.Students.CourseDetail(r.Context(), student, courseID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toStudentCourseDetail(detail))
}
