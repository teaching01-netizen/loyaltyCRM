package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/store"
)

// Capability owns the whole student Capability lifecycle: issuing scan and
// login capabilities, resolving them back to a Student, renewing a login on
// use, and revoking on sign-out. Before this module, resolution existed four
// times (Authenticate, Identify, Me, sessionForScan) and the renewal
// threshold was written in both Go and SQL.
//
// A scan capability is fixed: thirty minutes, never sliding, because it
// proves presence in one class. A login capability slides on use and dies at
// an absolute cap, because it proves a device, not a moment.
//
// The three windows and the refresh interval are passed in so the product
// decision is one line in cmd/api rather than constants buried here.
// Consumer interfaces for Capability: exactly the repository methods it
// calls, copied from the store repositories.
type capabilityStudents interface {
	ByWCode(ctx context.Context, wcode string) (domain.Student, error)
	IsEnrolled(ctx context.Context, courseID int64, studentID uuid.UUID) (bool, error)
}

type capabilitySessions interface {
	Create(ctx context.Context, s store.StudentSession) error
	Resolve(ctx context.Context, hash string, now time.Time) (domain.Student, store.StudentSession, error)
	Renew(ctx context.Context, hash string, now time.Time, idle, refreshAfter time.Duration) (time.Time, bool, error)
	Delete(ctx context.Context, hash string) error
	DeleteForStudent(ctx context.Context, studentID uuid.UUID, kind string) (int64, error)
}

type capabilityCourses interface {
	SessionByID(ctx context.Context, id int64) (domain.Session, error)
}

type Capability struct {
	students     capabilityStudents
	sessions     capabilitySessions
	courses      capabilityCourses
	qr           *qr.Generator
	rotations    RotationReader
	limiter      *loginLimiter
	now          func() time.Time
	scanTTL      time.Duration
	loginIdle    time.Duration
	loginMax     time.Duration
	refreshAfter time.Duration
}

// RotationReader is the seam Capability reads the current QR rotation
// through. Production reads qr_rotations via the attendance store; the room
// owns writing rotations.
type RotationReader interface {
	CurrentRotation(ctx context.Context, sessionID int64) (int16, error)
}

// Resolved is a proven Student behind a cookie credential: who they are,
// which kind of Capability proved it, and the new expiry when this use
// renewed a login (nil for scan capabilities and un-renewed logins). The
// caller re-issues the cookie only when RenewedExpiry is set.
type Resolved struct {
	Student       domain.Student
	Kind          string
	RenewedExpiry *time.Time
	// CSRFToken is the double-submit token for this session, derived
	// from the stored session hash (see StudentCSRFToken).
	CSRFToken string
}

// NewCapability wires the module. now may be nil, meaning the real clock;
// tests pass a fake so expiry promises are asserted against time itself.
func NewCapability(students capabilityStudents, sessions capabilitySessions, courses capabilityCourses, gen *qr.Generator, rotations RotationReader, scanTTL, loginIdle, loginMax, refreshAfter time.Duration, now func() time.Time) *Capability {
	if now == nil {
		now = time.Now
	}
	return &Capability{
		students:     students,
		sessions:     sessions,
		courses:      courses,
		qr:           gen,
		rotations:    rotations,
		limiter:      newLoginLimiter(now),
		now:          now,
		scanTTL:      scanTTL,
		loginIdle:    loginIdle,
		loginMax:     loginMax,
		refreshAfter: refreshAfter,
	}
}

// Identified is what a student gets after proving their number: the raw token
// for the cookie, never the hash that is stored.
type Identified struct {
	Token     string
	Kind      string
	Student   domain.Student
	ExpiresAt time.Time
	// CSRFToken is the double-submit token for the issued session.
	CSRFToken string
}

// StudentCSRFToken derives a session's CSRF token from its stored hash.
// The hash is itself the SHA-256 of an unguessable token, so a further
// hash of it under a fixed label is an unguessable, per-session value --
// no extra storage, and a token issued before CSRF checks existed starts
// working as soon as the client echoes the refreshed cookie.
func StudentCSRFToken(sessionHash string) string {
	sum := sha256.Sum256([]byte("student-csrf:" + sessionHash))
	return hex.EncodeToString(sum[:])
}

// AllowScanAttempt throttles the scan doors (identify and the no-login
// check-in), which until now were the only doors without a limiter: a
// photographed QR plus guessed W-codes enumerated student states at full
// speed. The QR token is the presence proof and is verified before this
// is consulted; the limiter then bounds guessing per IP and per W-code.
func (c *Capability) AllowScanAttempt(ip, wcode string) bool {
	return c.limiter.Allow("ip:"+ip, "wcode:"+domain.NormalizeWCode(wcode))
}

// IssueLogin signs a student in with a number and a phone, which is the
// identity the school already holds: no password to invent, reset or forget.
// It is the door a student keeps, so the session is remembered on the device
// rather than expiring with a class period: it slides on use until the
// student signs out or the five-year cap arrives.
//
// One message for every failure, because two would let a stranger learn which
// number exists by reading which answer came back.
func (c *Capability) IssueLogin(ctx context.Context, wcode, phone, ip, userAgent string) (Identified, error) {
	if !c.limiter.Allow("ip:"+ip, "wcode:"+domain.NormalizeWCode(wcode)) {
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

	student, err := c.students.ByWCode(ctx, wcode)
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
	if err := c.checkAllowed(student); err != nil {
		return Identified{}, err
	}

	identified, err := c.newSession(ctx, store.SessionLogin, student.ID, ip, userAgent)
	if err != nil {
		return Identified{}, err
	}

	// A login is a new device credential. Retire the scan capability this
	// browser was holding rather than leaving a second live row beside it.
	// Best effort: a stale scan row dies in half an hour anyway, and refusing
	// the login over its cleanup would be the worse failure.
	_, derr := c.sessions.DeleteForStudent(ctx, student.ID, store.SessionScan)
	logContinue("capability: delete scan sessions on login", derr)

	identified.Student = student
	return identified, nil
}

// IssueScan verifies a W-code against the session the QR token points at,
// then issues a scan capability. It refuses a terminated student, an expired
// account and a student who is not on that course.
//
// reuseToken is the cookie this browser already holds. When it belongs to the
// same student, the existing session is returned instead of minting a second
// row: a scan must never shorten a login, and it must not leave an orphan
// capability behind either. The reuse check is a pure read (lookup): issuing
// a scan never renews the login it reuses.
func (c *Capability) IssueScan(ctx context.Context, token, wcode, ip, userAgent, reuseToken string) (Identified, error) {
	tok, err := c.qr.Verify(token, c.now())
	if err != nil {
		return Identified{}, err
	}

	session, err := c.courses.SessionByID(ctx, tok.SessionID)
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
	if !c.AllowScanAttempt(ip, wcode) {
		return Identified{}, errs.RateLimited()
	}

	student, err := c.students.ByWCode(ctx, wcode)
	if err != nil {
		if store.IsNotFound(err) {
			return Identified{}, errs.NotEnrolled()
		}
		return Identified{}, errs.Internal(err)
	}
	// Uniform refusal: on this door the W-code is an identifier, not a
	// credential, so "no such student", "terminated", "account expired"
	// and "not on this course" must be indistinguishable -- otherwise the
	// door enumerates account states for anyone holding a photo of the QR.
	// (The login door keeps its distinct sentences: there the phone has
	// already been proven.)
	if err := c.checkAllowed(student); err != nil {
		return Identified{}, errs.NotEnrolled()
	}

	enrolled, err := c.students.IsEnrolled(ctx, session.CourseID, student.ID)
	if err != nil {
		return Identified{}, errs.Internal(err)
	}
	if !enrolled {
		return Identified{}, errs.NotEnrolled()
	}

	if reuseToken != "" {
		if current, sess, rerr := c.lookup(ctx, reuseToken); rerr == nil && current.ID == student.ID {
			return Identified{
				Token: reuseToken, Kind: sess.Kind, Student: student, ExpiresAt: sess.ExpiresAt,
				CSRFToken: StudentCSRFToken(sess.Hash),
			}, nil
		}
	}

	identified, err := c.newSession(ctx, store.SessionScan, student.ID, ip, userAgent)
	if err != nil {
		return Identified{}, err
	}
	identified.Student = student
	return identified, nil
}

// Resolve proves a cookie credential (either kind) and returns the Student
// behind it. A login slides here when due: renewal is decided inside the
// module, so callers never re-check the kind or the threshold.
func (c *Capability) Resolve(ctx context.Context, token string) (Resolved, error) {
	student, sess, err := c.lookup(ctx, token)
	if err != nil {
		return Resolved{}, err
	}
	res := Resolved{Student: student, Kind: sess.Kind, CSRFToken: StudentCSRFToken(sess.Hash)}
	if expiry, renewed := c.renewIfDue(ctx, sess); renewed {
		res.RenewedExpiry = &expiry
	}
	return res, nil
}

// ResolveScan proves a QR credential: signature and TTL, the Session it
// points at open, and the token still at the current rotation (or the one
// before it). This is the one QR judgement every scan door shares.
func (c *Capability) ResolveScan(ctx context.Context, token string) (qr.Token, *domain.Session, error) {
	tok, err := c.qr.Verify(token, c.now())
	if err != nil {
		return qr.Token{}, nil, err
	}

	session, err := c.courses.SessionByID(ctx, tok.SessionID)
	if err != nil {
		if store.IsNotFound(err) {
			return qr.Token{}, nil, errs.InvalidToken()
		}
		return qr.Token{}, nil, errs.Internal(err)
	}
	if !session.IsOpen() {
		return qr.Token{}, nil, errs.SessionClosed()
	}

	current, err := c.rotations.CurrentRotation(ctx, tok.SessionID)
	if err != nil {
		return qr.Token{}, nil, errs.Internal(err)
	}
	if err := qr.CheckRotation(tok, current); err != nil {
		return qr.Token{}, nil, err
	}

	return tok, &session, nil
}

// ScanSession is the display-only counterpart of ResolveScan: it verifies the
// token signature and loads the Session, and judges neither openness nor
// rotation. A reload after the class closed still restores the student's
// arrival state; a token past its TTL leaves nothing rather than something
// wrong. Nil on any failure.
func (c *Capability) ScanSession(ctx context.Context, token string) *domain.Session {
	tok, err := c.qr.Verify(token, c.now())
	if err != nil {
		return nil
	}
	session, err := c.courses.SessionByID(ctx, tok.SessionID)
	if err != nil {
		return nil
	}
	return &session
}

// SignOut ends a student session.
func (c *Capability) SignOut(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return c.sessions.Delete(ctx, store.HashToken(token))
}

// lookup resolves a cookie token to its Student and session row. It writes
// nothing: renewal is Resolve's separate, explicit step, so a read stays a
// read.
func (c *Capability) lookup(ctx context.Context, token string) (domain.Student, store.StudentSession, error) {
	if token == "" {
		return domain.Student{}, store.StudentSession{}, errs.Unauthenticated()
	}

	student, sess, err := c.sessions.Resolve(ctx, store.HashToken(token), c.now())
	if err != nil {
		if store.IsNotFound(err) {
			return domain.Student{}, store.StudentSession{}, errs.Unauthenticated()
		}
		return domain.Student{}, store.StudentSession{}, errs.Internal(err)
	}
	if err := c.checkAllowed(student); err != nil {
		return domain.Student{}, store.StudentSession{}, err
	}

	return student, sess, nil
}

// renewIfDue slides a login's window, at most once per refreshAfter. The gate
// is evaluated in memory first, so the common case costs no database
// round-trip; the store re-checks the same threshold under its guards, which
// stay authoritative. The threshold is defined once here
// (now + loginIdle - refreshAfter) and passed into the store call, whose SQL
// recomputes it from the same two durations. A scan is never renewed: its
// thirty minutes are the promise.
//
// A renewal failure does not fail the request: the session is still live
// until its current expiry, and the next use retries. This preserves the
// middleware behaviour from before the module existed.
func (c *Capability) renewIfDue(ctx context.Context, sess store.StudentSession) (time.Time, bool) {
	if sess.Kind != store.SessionLogin {
		return time.Time{}, false
	}
	if !sess.ExpiresAt.Before(c.now().Add(c.loginIdle - c.refreshAfter)) {
		return time.Time{}, false
	}
	expiry, renewed, err := c.sessions.Renew(ctx, sess.Hash, c.now(), c.loginIdle, c.refreshAfter)
	if err != nil {
		return time.Time{}, false
	}
	return expiry, renewed
}

// checkAllowed is the one allowed-in gate: a terminated student and an
// account whose own term ended are refused identically on every door.
func (c *Capability) checkAllowed(student domain.Student) error {
	if !student.IsActive {
		return errs.Terminated()
	}
	if c.accountExpired(student) {
		return errs.AccountExpired()
	}
	return nil
}

// accountExpired reports a student record whose own term has ended. It is not
// the same as terminated: the account still exists, the school has simply
// closed this year's access.
func (c *Capability) accountExpired(student domain.Student) bool {
	return student.ExpiresAt != nil && !student.ExpiresAt.After(c.now())
}

// newSession mints a token, stores only its hash, and returns the raw token for
// the cookie. Scan and login differ in their windows, never in their storage.
func (c *Capability) newSession(ctx context.Context, kind string, studentID uuid.UUID, ip, userAgent string) (Identified, error) {
	token, err := randomToken(32)
	if err != nil {
		return Identified{}, errs.Internal(err)
	}

	now := c.now()
	expires := now.Add(c.scanTTL)
	absolute := expires
	if kind == store.SessionLogin {
		expires = now.Add(c.loginIdle)
		absolute = now.Add(c.loginMax)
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
	if err := c.sessions.Create(ctx, sess); err != nil {
		return Identified{}, errs.Internal(err)
	}

	return Identified{Token: token, Kind: kind, ExpiresAt: expires, CSRFToken: StudentCSRFToken(sess.Hash)}, nil
}
