// Package service: the student surface.
//
// A student is not a staff member with fewer permissions. They prove a W-code
// once, get a capability, and then browse, spend and cancel. A scan lasts one
// class; a login is remembered on the device. Nothing here can read a roster,
// award points or reach a staff route.
package service

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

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
func NewStudent(db *store.Store, gen *qr.Generator, attendance *Attendance, scanTTL, loginIdle, loginMax time.Duration) *Student {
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
	CanCheckIn   bool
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

	balance, err := s.points.Balance(ctx, student.ID)
	if err != nil && !store.IsNotFound(err) {
		return Home{}, errs.Internal(err)
	}
	student.Balance = balance

	classes := make([]Class, 0, len(rows))
	for _, row := range rows {
		canAward := row.LimitPoints == nil || row.Awards < *row.LimitPoints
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
			CanCheckIn:   row.Status == domain.StatusLive && !row.CheckedIn && canAward,
		})
	}

	return Home{Student: student, Classes: classes}, nil
}

// CheckInClass records a signed-in student's check-in without a token, because
// the session is the capability now. It is the same path as a scan, so the two
// cannot grant different things.
func (s *Student) CheckInClass(ctx context.Context, student domain.Student, sessionID int64) (CheckInOutcome, error) {
	return s.attendance.CheckIn.Class(ctx, sessionID, student)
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

// SignOut ends a student session.
func (s *Student) SignOut(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.sessions.Delete(ctx, store.HashToken(token))
}

// Catalogue is the student's rewards view: what they can afford, what they have
// already taken, and their balance.
//
// PerClassPoints is what one class in this course pays. The screen turns it into
// "two more classes", which the prototype showed is a plan a student can act on,
// where "30 more points" is only a fact.
type Catalogue struct {
	Balance        int32
	PerClassPoints int32
	Rewards        []store.StudentReward
}

// Rewards returns the live catalogue as one student sees it.
func (s *Student) Rewards(ctx context.Context, token string, student domain.Student) (Catalogue, error) {
	rows, err := s.rewards.RewardsForStudent(ctx, student.ID, s.now())
	if err != nil {
		return Catalogue{}, errs.Internal(err)
	}

	balance, err := s.points.Balance(ctx, student.ID)
	if err != nil {
		if !store.IsNotFound(err) {
			return Catalogue{}, errs.Internal(err)
		}
		balance = 0
	}

	// What one class in this course pays, from the campaign the token points at.
	// A token past its TTL leaves this at zero, and the screen then says points
	// rather than inventing a class value.
	perClass := int32(0)
	if tok, verr := s.qr.Verify(token, s.now()); verr == nil {
		if session, serr := s.courses.SessionByID(ctx, tok.SessionID); serr == nil {
			perClass = session.Campaign.Points
		}
	}

	// A signed-in student reaches rewards from their home, with no class token.
	// The value of a class still exists on the courses they attend, so take it
	// from there rather than dropping the distance back to a wall of points.
	if perClass == 0 {
		if classes, cerr := s.attend.MyClasses(ctx, student.ID); cerr == nil {
			for _, row := range classes {
				if row.Points > 0 {
					perClass = row.Points
					break
				}
			}
		}
	}

	for i := range rows {
		rows[i].ClassesAway = classesAway(rows[i].Points-balance, perClass)
	}

	return Catalogue{Balance: balance, PerClassPoints: perClass, Rewards: rows}, nil
}

// classesAway is how many classes a reward is away, or zero when the answer
// would not help: an affordable reward, no class value, or a wall of classes.
func classesAway(missing, perClass int32) int32 {
	if missing <= 0 || perClass <= 0 {
		return 0
	}
	classes := (missing + perClass - 1) / perClass
	if classes > 5 {
		return 0
	}
	return classes
}

// Redeem spends a student's points. The bot cannot do this: the student can,
// because the points are theirs and the reward has a cost.
func (s *Student) Redeem(ctx context.Context, student domain.Student, rewardID int64) (Redeemed, error) {
	out, err := redeemFor(ctx, redeemDeps{
		db: s.db, rewards: s.rewards, points: s.points, attend: s.attend, now: s.now,
	}, student.ID, rewardID)
	if err != nil {
		return Redeemed{}, err
	}

	// A student is the actor, and the row says so by leaving the staff actor
	// null rather than by naming the student as a member of staff.
	//
	// The ledger is authoritative and the spend is already committed. A failed
	// audit write must not be reported as a failed redemption: the student would
	// retry and spend twice. Log it and let the committed answer stand.
	if err := s.audit.Record(ctx, domain.User{ID: uuid.Nil}, ActRedeem, "student",
		student.ID.String(), nil, map[string]any{
			"reward_id": rewardID, "points": out.Points, "redemption_id": out.RedemptionID,
		}); err != nil {
		slog.Warn("audit write failed after a committed redemption",
			"err", err, "student", student.ID, "redemption", out.RedemptionID)
	}
	return out, nil
}

// Cancel reverses a redemption that has not been delivered, and refunds the
// points by correcting the spend row rather than deleting it.
func (s *Student) Cancel(ctx context.Context, student domain.Student, redemptionID int64) (int32, error) {
	var balance, spend int32

	err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		row, err := s.rewards.RedemptionForStudent(ctx, tx, redemptionID, student.ID)
		if err != nil {
			switch {
			case err == store.ErrNotYours:
				// One message for "not yours" and "does not exist", so a student
				// cannot enumerate other students' redemptions.
				return errs.NotFound("redemption")
			case store.IsNotFound(err):
				return errs.NotFound("redemption")
			default:
				return err
			}
		}

		if row.Status != domain.RedemptionAwaiting {
			return errs.Conflict("This reward was already handled. Ask the office.")
		}

		// Lock the balance so a cancellation cannot race a spend.
		if _, err := s.attend.LockBalance(ctx, tx, student.ID); err != nil {
			return err
		}

		spendID, err := s.rewards.SpendEntryID(ctx, tx, redemptionID)
		if err != nil {
			return err
		}
		spend = row.Points

		if err := s.rewards.SetRedemptionStatus(ctx, tx, redemptionID,
			domain.RedemptionCancelled, "Cancelled by the student", nil); err != nil {
			return err
		}

		// The refund is a new signed row pointing at the spend it reverses. The
		// ledger stays append-only, so the history still shows what happened.
		rewardID := row.RewardID
		if _, err := s.points.AppendEntry(ctx, tx, domain.LedgerEntry{
			StudentID:       student.ID,
			Points:          row.Points,
			Origin:          domain.OriginRedemption,
			RewardID:        &rewardID,
			RedemptionID:    &redemptionID,
			Description:     "Cancelled: " + row.RewardName,
			CorrectsEntryID: &spendID,
		}); err != nil {
			return err
		}

		newBalance, err := s.points.AddToBalance(ctx, tx, student.ID, row.Points)
		if err != nil {
			return err
		}
		balance = newBalance
		return nil
	})

	if err != nil {
		return 0, errs.As(err)
	}

	// Same rule as a redemption: the refund is committed, so a failed audit
	// write is logged rather than turned into a failure the student would retry.
	if err := s.audit.Record(ctx, domain.User{}, ActCancel, "redemption",
		strconv.FormatInt(redemptionID, 10),
		map[string]any{"status": "awaiting", "points": spend},
		map[string]any{"status": "cancelled", "refunded": spend, "balance": balance}); err != nil {
		slog.Warn("audit write failed after a committed cancellation",
			"err", err, "redemption", redemptionID, "student", student.ID)
	}
	return balance, nil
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
	CanCheckIn   bool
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
	entries, err := s.points.LedgerMonth(ctx, student.ID, from, to)
	if err != nil {
		return Profile{}, errs.Internal(err)
	}

	bag, err := s.rewards.MyBag(ctx, student.ID)
	if err != nil {
		return Profile{}, errs.Internal(err)
	}

	balance, err := s.points.Balance(ctx, student.ID)
	if err != nil && !store.IsNotFound(err) {
		return Profile{}, errs.Internal(err)
	}

	student.Balance = balance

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
					CanCheckIn:   session.IsOpen() && !checkedIn,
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
