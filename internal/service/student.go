// Package service: the student surface.
//
// A student is not a staff member with fewer permissions. They prove a W-code
// once, get a capability, and then browse, spend and cancel. A scan lasts one
// class; a login is remembered on the device. Nothing here can read a roster,
// award points or reach a staff route.
package service

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/store"
)

// Student is the student-side use cases.
type Student struct {
	students   *store.Students
	sessions   *store.StudentSessions
	rewards    *store.Rewards
	attend     *store.Attendance
	attendance *Attendance
	points     *store.Points
	courses    *store.Courses
	db         *store.Store
	qr         *qr.Generator
	audit      *Audit
	ledger     *Ledger
	now        func() time.Time
	scanTTL    time.Duration
	loginIdle  time.Duration
	loginMax   time.Duration
	limiter    *loginLimiter
}

// NewStudent wires the surface. A scan is a 30-minute capability and stays
// fixed; a login is remembered for loginIdle, refreshed on use, and can never
// outlive loginMax. The three numbers are passed in so the product decision is
// one line in cmd/api rather than a constant buried here.
func NewStudent(db *store.Store, gen *qr.Generator, attendance *Attendance, scanTTL, loginIdle, loginMax time.Duration, ledger *Ledger) *Student {
	return &Student{
		students:   store.NewStudents(db.Pool()),
		sessions:   store.NewStudentSessions(db.Pool()),
		rewards:    store.NewRewards(db.Pool()),
		attend:     store.NewAttendance(db.Pool()),
		attendance: attendance,
		points:     store.NewPoints(db.Pool()),
		courses:    store.NewCourses(db.Pool()),
		db:         db,
		qr:         gen,
		audit:      NewAudit(db),
		ledger:     ledger,
		now:        time.Now,
		scanTTL:    scanTTL,
		loginIdle:  loginIdle,
		loginMax:   loginMax,
		limiter:    newLoginLimiter(time.Now),
	}
}

// Login signs a student in with a number and a phone, which is the identity the
// school already holds: no password to invent, reset or forget. It is the door
// a student keeps, so the session is remembered on the device rather than
// expiring with a class period: it slides on use until the student signs out or
// the five-year cap arrives.
//
// One message for every failure, because two would let a stranger learn which
// number exists by reading which answer came back.
func (s *Student) Login(ctx context.Context, wcode, phone, ip, userAgent string) (Identified, error) {
	if !s.limiter.Allow(ip, domain.NormalizeWCode(wcode)) {
		return Identified{}, errs.RateLimited()
	}

	wcode = domain.NormalizeWCode(wcode)
	if !domain.ValidWCode(wcode) {
		return Identified{}, errs.FieldValidation("wcode", "เลขนักเรียนไม่ถูกต้อง")
	}

	digits := strings.NewReplacer("-", "", " ", "", "(", "", ")", "").Replace(phone)
	if len(digits) != 10 {
		return Identified{}, errs.FieldValidation("phone", "เบอร์มือถือต้องมี 10 หลัก")
	}

	student, err := s.students.ByWCode(ctx, wcode)
	if err != nil {
		if store.IsNotFound(err) {
			return Identified{}, errs.BadCredentials()
		}
		return Identified{}, errs.Internal(err)
	}
	// Either the student's own phone or a parent's, because the phone in a
	// student's hand is often the one the school holds for their parent.
	if student.Phone != digits && student.ParentPhone != digits {
		return Identified{}, errs.BadCredentials()
	}
	if !student.IsActive {
		return Identified{}, errs.Terminated()
	}
	if s.accountExpired(student) {
		return Identified{}, errs.AccountExpired()
	}

	identified, err := s.newSession(ctx, store.SessionLogin, student.ID, ip, userAgent)
	if err != nil {
		return Identified{}, err
	}

	// A login is a new device credential. Retire the scan capability this
	// browser was holding rather than leaving a second live row beside it.
	// Best effort: a stale scan row dies in half an hour anyway, and refusing
	// the login over its cleanup would be the worse failure.
	_, _ = s.sessions.DeleteForStudent(ctx, student.ID, store.SessionScan)

	identified.Student = student
	return identified, nil
}

// Class is one class as one student sees it.
type Class struct {
	SessionID    int64
	SessionName  string
	CourseID     int64
	CourseName   string
	Status       string
	StartsAt     *time.Time
	Points       int32
	CheckedIn    bool
	PointsEarned int32
}

// Home is the student's own page when they are signed in: who they are, their
// credit, and the classes they can walk into.
type Home struct {
	Student domain.Student
	Classes []Class
}

// Home returns the signed-in student's classes, live first.
func (s *Student) Home(ctx context.Context, student domain.Student) (Home, error) {
	rows, err := s.attend.MyClasses(ctx, student.ID)
	if err != nil {
		return Home{}, errs.Internal(err)
	}

	// Balance arrived on student: Authenticate's session resolve already
	// joined point_balances for this very request, so Home does not spend a
	// second query re-reading a number it was handed.

	classes := make([]Class, 0, len(rows))
	for _, row := range rows {
		classes = append(classes, Class{
			SessionID:    row.SessionID,
			SessionName:  row.SessionName,
			CourseID:     row.CourseID,
			CourseName:   row.CourseName,
			Status:       string(row.Status),
			StartsAt:     row.StartsAt,
			Points:       row.Points,
			CheckedIn:    row.CheckedIn,
			PointsEarned: row.PointsEarned,
		})
	}

	return Home{Student: student, Classes: classes}, nil
}

// CourseDetailSession is one session of one course as an enrolled student
// sees it on the course page: every status, past and future, because the
// page's job is the whole term, not only what can be checked into now.
type CourseDetailSession struct {
	SessionID    int64
	Seq          int16
	SessionName  string
	Status       string
	StartsAt     *time.Time
	EndsAt       *time.Time
	Points       int32
	CheckedIn    bool
	PointsEarned int32
}

// CourseProgress is the term so far, counted here once so every screen
// agrees. Held means started by now (live, closed, or a scheduled start
// that has passed) and not cancelled; upcoming is everything not held and
// not cancelled.
type CourseProgress struct {
	Attended     int32
	Held         int32
	PointsEarned int32
	Upcoming     int32
}

// CourseDetail is one enrolled course with its sessions and its progress.
type CourseDetail struct {
	Course   domain.Course
	Progress CourseProgress
	Sessions []CourseDetailSession
}

// CourseDetail returns one course for an enrolled student. A course the
// student is not enrolled in answers NotFound, the same as a course that
// does not exist: the page is theirs, and other courses are not enumerated.
func (s *Student) CourseDetail(ctx context.Context, student domain.Student, courseID int64) (CourseDetail, error) {
	enrolled, err := s.students.IsEnrolled(ctx, courseID, student.ID)
	if err != nil {
		return CourseDetail{}, errs.Internal(err)
	}
	if !enrolled {
		return CourseDetail{}, errs.NotFound("course")
	}

	course, err := s.courses.Course(ctx, courseID)
	if err != nil {
		if store.IsNotFound(err) {
			return CourseDetail{}, errs.NotFound("course")
		}
		return CourseDetail{}, errs.Internal(err)
	}

	rows, err := s.attend.CourseSessionsForStudent(ctx, courseID, student.ID)
	if err != nil {
		return CourseDetail{}, errs.Internal(err)
	}

	now := s.now()
	detail := CourseDetail{Course: course, Sessions: make([]CourseDetailSession, 0, len(rows))}
	for _, row := range rows {
		detail.Sessions = append(detail.Sessions, CourseDetailSession{
			SessionID:    row.SessionID,
			Seq:          row.Seq,
			SessionName:  row.SessionName,
			Status:       string(row.Status),
			StartsAt:     row.StartsAt,
			EndsAt:       row.EndsAt,
			Points:       row.Points,
			CheckedIn:    row.CheckedIn,
			PointsEarned: row.PointsEarned,
		})

		if row.CheckedIn {
			detail.Progress.Attended++
		}
		detail.Progress.PointsEarned += row.PointsEarned
		switch {
		case row.Status == domain.StatusCancelled:
			// Neither held nor upcoming: the meeting is not happening.
		case row.Status == domain.StatusLive || row.Status == domain.StatusClosed ||
			(row.StartsAt != nil && !row.StartsAt.After(now)):
			detail.Progress.Held++
		default:
			detail.Progress.Upcoming++
		}
	}
	return detail, nil
}

// Identified is what a student gets after proving their number: the raw token
// for the cookie, never the hash that is stored.
type Identified struct {
	Token     string
	Kind      string
	Student   domain.Student
	ExpiresAt time.Time
}

// Identify verifies a W-code against the session the token points at, then issues
// a student capability. It refuses a terminated student, an expired account and
// a student who is not on that course.
//
// reuseToken is the cookie this browser already holds. When it belongs to the
// same student, the existing session is returned instead of minting a second
// row: a scan must never shorten a login, and it must not leave an orphan
// capability behind either.
func (s *Student) Identify(ctx context.Context, token, wcode, ip, userAgent, reuseToken string) (Identified, error) {
	tok, err := s.qr.Verify(token, s.now())
	if err != nil {
		return Identified{}, err
	}

	session, err := s.courses.SessionByID(ctx, tok.SessionID)
	if err != nil {
		if store.IsNotFound(err) {
			return Identified{}, errs.InvalidToken()
		}
		return Identified{}, errs.Internal(err)
	}
	// A closed class accepts nothing, including an identification. The code may
	// still be inside its own TTL, so the class is what decides.
	if !session.IsOpen() {
		return Identified{}, errs.SessionClosed()
	}

	wcode = domain.NormalizeWCode(wcode)
	if !domain.ValidWCode(wcode) {
		return Identified{}, errs.FieldValidation("wcode", "That student number is not valid.")
	}

	student, err := s.students.ByWCode(ctx, wcode)
	if err != nil {
		if store.IsNotFound(err) {
			return Identified{}, errs.NotEnrolled()
		}
		return Identified{}, errs.Internal(err)
	}
	if !student.IsActive {
		return Identified{}, errs.Terminated()
	}
	if s.accountExpired(student) {
		return Identified{}, errs.AccountExpired()
	}

	enrolled, err := s.students.IsEnrolled(ctx, session.CourseID, student.ID)
	if err != nil {
		return Identified{}, errs.Internal(err)
	}
	if !enrolled {
		return Identified{}, errs.NotEnrolled()
	}

	if reuseToken != "" {
		if current, sess, rerr := s.Authenticate(ctx, reuseToken); rerr == nil && current.ID == student.ID {
			return Identified{
				Token: reuseToken, Kind: sess.Kind, Student: student, ExpiresAt: sess.ExpiresAt,
			}, nil
		}
	}

	identified, err := s.newSession(ctx, store.SessionScan, student.ID, ip, userAgent)
	if err != nil {
		return Identified{}, err
	}
	identified.Student = student
	return identified, nil
}

// accountExpired reports a student record whose own term has ended. It is not
// the same as terminated: the account still exists, the school has simply
// closed this year's access.
func (s *Student) accountExpired(student domain.Student) bool {
	return student.ExpiresAt != nil && !student.ExpiresAt.After(s.now())
}

// newSession mints a token, stores only its hash, and returns the raw token for
// the cookie. Scan and login differ in their windows, never in their storage.
func (s *Student) newSession(ctx context.Context, kind string, studentID uuid.UUID, ip, userAgent string) (Identified, error) {
	token, err := randomToken(32)
	if err != nil {
		return Identified{}, errs.Internal(err)
	}

	now := s.now()
	expires := now.Add(s.scanTTL)
	absolute := expires
	if kind == store.SessionLogin {
		expires = now.Add(s.loginIdle)
		absolute = now.Add(s.loginMax)
	}

	sess := store.StudentSession{
		Hash:              store.HashToken(token),
		StudentID:         studentID,
		Kind:              kind,
		ExpiresAt:         expires,
		AbsoluteExpiresAt: absolute,
		IP:                ip,
		UserAgent:         userAgent,
	}
	if err := s.sessions.Create(ctx, sess); err != nil {
		return Identified{}, errs.Internal(err)
	}

	return Identified{Token: token, Kind: kind, ExpiresAt: expires}, nil
}

// Authenticate resolves a student token to a student and their session. It
// writes nothing: renewal is a separate, explicit call, so a read stays a read.
func (s *Student) Authenticate(ctx context.Context, token string) (domain.Student, store.StudentSession, error) {
	if token == "" {
		return domain.Student{}, store.StudentSession{}, errs.Unauthenticated()
	}

	student, sess, err := s.sessions.Resolve(ctx, store.HashToken(token), s.now())
	if err != nil {
		if store.IsNotFound(err) {
			return domain.Student{}, store.StudentSession{}, errs.Unauthenticated()
		}
		return domain.Student{}, store.StudentSession{}, errs.Internal(err)
	}
	if !student.IsActive {
		return domain.Student{}, store.StudentSession{}, errs.Terminated()
	}
	if s.accountExpired(student) {
		return domain.Student{}, store.StudentSession{}, errs.AccountExpired()
	}

	return student, sess, nil
}

// Renew slides a login's window, at most once an hour, and returns the expiry a
// cookie should carry. A scan is never renewed: its 30 minutes are the promise.
func (s *Student) Renew(ctx context.Context, token string) (time.Time, bool, error) {
	if token == "" {
		return time.Time{}, false, nil
	}
	return s.sessions.Renew(ctx, store.HashToken(token), s.now(), s.loginIdle, time.Hour)
}

// RenewDue is Renew with its gate evaluated in memory. The middleware hands
// it the session Authenticate already resolved for this request, so the
// common case -- a login nowhere near its renewal threshold -- costs no
// database round-trip at all. The threshold is the same one store.Renew
// applies in SQL (expires_at < now+idle-1h); Renew stays as the fallback
// that re-checks under the row.
func (s *Student) RenewDue(ctx context.Context, sess store.StudentSession) (time.Time, bool, error) {
	if sess.Kind != store.SessionLogin {
		return time.Time{}, false, nil
	}
	if !sess.ExpiresAt.Before(s.now().Add(s.loginIdle - time.Hour)) {
		return time.Time{}, false, nil
	}
	return s.sessions.Renew(ctx, sess.Hash, s.now(), s.loginIdle, time.Hour)
}

// SignOut ends a student session.
func (s *Student) SignOut(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.sessions.Delete(ctx, store.HashToken(token))
}

// Catalogue is the student's rewards view: what they can afford, what they have
// already taken, and their balance. How far away a reward is, is points still
// needed; there is no per-class value, because a student in several courses
// has several, and one picked at random would lie.
type Catalogue struct {
	Balance int32
	Rewards []store.StudentReward
}

// Rewards returns the live catalogue as one student sees it.
func (s *Student) Rewards(ctx context.Context, _ string, student domain.Student) (Catalogue, error) {
	rows, err := s.rewards.RewardsForStudent(ctx, student.ID, s.now())
	if err != nil {
		return Catalogue{}, errs.Internal(err)
	}

	// Balance arrives on student from Authenticate's resolve (see Home);
	// RewardsForStudent reads the same row, so a second query would only
	// agree with the first.
	return Catalogue{Balance: student.Balance, Rewards: rows}, nil
}

// Redeem spends a student's points. The bot cannot do this: the student can,
// because the points are theirs and the reward has a cost. The spend, its
// redemption row and its audit commit together in the ledger module, so a
// failed audit rolls the spend back and a retry cannot spend twice.
func (s *Student) Redeem(ctx context.Context, student domain.Student, rewardID int64) (Redeemed, error) {
	res, err := s.ledger.Spend(ctx, student.ID, rewardID)
	if err != nil {
		return Redeemed{}, err
	}
	return Redeemed{RedemptionID: *res.RedemptionID, Points: -res.Points, Balance: res.Balance}, nil
}

// Cancel reverses a redemption that has not been delivered, and refunds the
// points by correcting the spend row rather than deleting it.
func (s *Student) Cancel(ctx context.Context, student domain.Student, redemptionID int64) (int32, error) {
	res, err := s.ledger.Refund(ctx, student.ID, redemptionID)
	if err != nil {
		return 0, err
	}
	return res.Balance, nil
}

// Profile is the student's own page: their identity, balance and what they have
// taken. The month control is the same six the staff ledger shows.
type Profile struct {
	Student domain.Student
	Months  []string
	Month   string
	Entries []domain.LedgerEntry
	Bag     []store.RedemptionRow

	// You is this student's own state for the class the token points at. It is
	// what a reload reads, and what a duplicate scan answers with, so the arrival
	// is restored rather than lost and a second scan is not a thinner screen.
	You *SessionState
}

// SessionState is this student in this class.
type SessionState struct {
	SessionID    int64
	SessionName  string
	CourseID     int64
	CourseName   string
	CheckedIn    bool
	CheckedInAt  *time.Time
	Source       string
	PointsEarned int32
}

// Me returns the student's own profile.
func (s *Student) Me(ctx context.Context, student domain.Student, token, month string) (Profile, error) {
	now := s.now()
	if month == "" {
		month = now.Format("2006-01")
	}
	parsed, ok := domain.ParseMonth(month)
	if !ok {
		return Profile{}, errs.FieldValidation("month", "That month is not valid.")
	}

	from, to := domain.MonthRange(parsed.Year(), parsed.Month(), now.Location())
	// The month's entries and the bag are independent reads; fetching them
	// concurrently halves this profile's serial latency when the database
	// is not next door. Each error var is written by one goroutine and read
	// after Wait, so no lock is needed.
	var entries []domain.LedgerEntry
	var bag []store.RedemptionRow
	var entriesErr, bagErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		entries, entriesErr = s.points.LedgerMonth(ctx, student.ID, from, to)
	}()
	go func() {
		defer wg.Done()
		bag, bagErr = s.rewards.MyBag(ctx, student.ID)
	}()
	wg.Wait()
	if entriesErr != nil {
		return Profile{}, errs.Internal(entriesErr)
	}
	if bagErr != nil {
		return Profile{}, errs.Internal(bagErr)
	}

	// Balance arrives on student from Authenticate's resolve (see Home).

	// The class the token points at, and this student's place in it. A token past
	// its TTL leaves this empty rather than wrong: the page then has no arrival to
	// restore and shows the check-in it still offers.
	var you *SessionState
	if token != "" {
		if tok, verr := s.qr.Verify(token, s.now()); verr == nil {
			if session, serr := s.courses.SessionByID(ctx, tok.SessionID); serr == nil {
				checkedIn, at, source, earned, serr := s.attend.SessionState(ctx, session.ID, student.ID)
				if serr != nil {
					return Profile{}, errs.Internal(serr)
				}
				you = &SessionState{
					SessionID:    session.ID,
					SessionName:  session.Name,
					CourseID:     session.CourseID,
					CourseName:   session.CourseName,
					CheckedIn:    checkedIn,
					CheckedInAt:  at,
					Source:       source,
					PointsEarned: earned,
				}
			}
		}
	}

	return Profile{
		Student: student,
		Months:  domain.RecentMonths(now, 6),
		Month:   month,
		Entries: entries,
		Bag:     bag,
		You:     you,
	}, nil
}
