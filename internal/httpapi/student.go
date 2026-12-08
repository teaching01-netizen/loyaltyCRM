package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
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

		student, session, err := s.students.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			writeProblem(w, r, err)
			return
		}

		// A login is renewed on use, at most once an hour. Re-issuing the cookie
		// with the new expiry is what carries it past a browser's 400-day cap;
		// a scan is never renewed, so its 30 minutes stay fixed.
		if session.Kind == store.SessionLogin {
			if expiry, renewed, rerr := s.students.Renew(r.Context(), cookie.Value); rerr == nil && renewed {
				setStudentCookie(w, cookie.Value, expiry, s.cfg.Env != "dev")
			}
		}

		ctx := context.WithValue(r.Context(), ctxKeyStudent("student"), student)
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

	identified, err := s.students.Identify(r.Context(), token, in.WCode,
		clientIP(r, s.cfg.TrustProxy), r.UserAgent(), reuse)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	setStudentCookie(w, identified.Token, identified.ExpiresAt, s.cfg.Env != "dev")
	writeJSON(w, http.StatusOK, toStudentRow(identified.Student))
}

// handleStudentRewards is the catalogue as one student sees it.
func (s *Server) handleStudentRewards(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	catalogue, err := s.students.Rewards(r.Context(), paramOrNotFound(r, "token"), student)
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

	out, err := s.students.Redeem(r.Context(), student, in.RewardID)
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

	balance, err := s.students.Cancel(r.Context(), student, id)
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

	profile, err := s.students.Me(r.Context(), student,
		paramOrNotFound(r, "token"), r.URL.Query().Get("month"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toProfile(profile))
}

// handleStudentBag is the same profile without a class token: the bag and the
// ledger belong to the student, not to a code a teacher happened to project.
func (s *Server) handleStudentBag(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	profile, err := s.students.Me(r.Context(), student, "", r.URL.Query().Get("month"))
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toProfile(profile))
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

	catalogue, err := s.students.Rewards(r.Context(), "", student)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toCatalogue(catalogue))
}

func (s *Server) handleStudentSignOut(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(studentCookie); err == nil {
		_ = s.students.SignOut(r.Context(), cookie.Value)
	}
	clearStudentCookie(w, s.cfg.Env != "dev")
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

	outcome, err := s.attend.CheckIn.ForStudent(r.Context(), token, student)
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

	identified, err := s.students.Login(r.Context(), in.WCode, in.Phone,
		clientIP(r, s.cfg.TrustProxy), r.UserAgent())
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	setStudentCookie(w, identified.Token, identified.ExpiresAt, s.cfg.Env != "dev")
	writeJSON(w, http.StatusOK, toStudentRow(identified.Student))
}

func (s *Server) handleStudentHome(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	home, err := s.students.Home(r.Context(), student)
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

	detail, err := s.students.CourseDetail(r.Context(), student, courseID)
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, toStudentCourseDetail(detail))
}

// handleStudentCheckInClass records the check-in of a signed-in student, on the
// class they picked, with no token involved.
func (s *Server) handleStudentCheckInClass(w http.ResponseWriter, r *http.Request) {
	student, ok := StudentFrom(r.Context())
	if !ok {
		writeProblem(w, r, errs.Unauthenticated())
		return
	}

	sessionID, err := pathInt(r, "sessionID")
	if err != nil {
		writeProblem(w, r, err)
		return
	}

	outcome, err := s.students.CheckInClass(r.Context(), student, sessionID)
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
