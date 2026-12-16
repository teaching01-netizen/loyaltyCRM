// Package service holds the use cases. A service takes a context, a store and
// domain values, and returns domain values or a typed errs.Error. It never
// formats a response and never knows what a request is.
package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/argon2"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// argon2id parameters. 64 MiB, 3 passes, 4 lanes: the OWASP recommendation for
// an interactive login on server hardware.
const (
	argonTime    = 3
	argonMemory  = 64 * 1024
	argonThreads = 4
	argonKeyLen  = 32
	argonSaltLen = 16
)

// sessionTouchInterval bounds how often Authenticate slides the idle
// window: an active session costs one UPDATE per minute, not per request.
const sessionTouchInterval = time.Minute

// authUsers is the consumer interface for Auth: exactly the user/session
// repository methods it calls, copied from the store repository.
type authUsers interface {
	ByEmail(ctx context.Context, email string) (domain.User, error)
	TouchSession(ctx context.Context, sessionID string, now, expiresAt, refreshBefore time.Time) error
	CreateSession(ctx context.Context, s store.Session) error
	SessionByID(ctx context.Context, sessionID string) (store.Session, domain.User, error)
	DeleteSession(ctx context.Context, sessionID string) error
	RecordLoginAttempt(ctx context.Context, email, ip string, succeeded bool) error
	ByID(ctx context.Context, id uuid.UUID) (domain.User, error)
	UpdatePasswordQ(ctx context.Context, q store.Querier, id uuid.UUID, hash string) error
	DeleteUserSessionsExceptQ(ctx context.Context, q store.Querier, userID uuid.UUID, keepStoredID string) error
}

// authAuditor is the audited-transaction runner ChangePassword shares with
// the admin reset path, so a self-service change and its audit record
// commit together or not at all.
type authAuditor interface {
	Audited(ctx context.Context, fn func(q store.Querier) (*store.AuditSpec, error)) error
}

// Auth handles sign-in, sessions and the throttle.
type Auth struct {
	users    authUsers
	sessions authUsers
	tx       authAuditor
	idleTTL  time.Duration
	maxTTL   time.Duration
	limiter  *loginLimiter
	now      func() time.Time
}

// NewAuth wires the service. The throttle is dimensioned (per IP and per
// account, see loginLimiter): the old single global bucket let one script
// lock out every staff member at once.
func NewAuth(users authUsers, tx authAuditor, idleTTL, maxTTL time.Duration) *Auth {
	a := &Auth{
		users:    users,
		sessions: users,
		tx:       tx,
		idleTTL:  idleTTL,
		maxTTL:   maxTTL,
		now:      time.Now,
	}
	a.limiter = newLoginLimiter(func() time.Time { return a.now() })
	return a
}

// Session is what a successful sign-in returns. The handler turns it into
// cookies; the service does not touch HTTP.
type Session struct {
	ID        string
	CSRFToken string
	User      domain.User
	ExpiresAt time.Time
}

// SignIn verifies credentials and creates a session.
func (s *Auth) SignIn(ctx context.Context, email, password, ip, userAgent string) (Session, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	// Dimensioned throttle: this attempt spends from the caller's IP bucket
	// and the account's bucket. Exhausting either (a script guessing from
	// one address, or hammering one account) must not lock out unrelated
	// staff -- the previous single global bucket did exactly that.
	if !s.limiter.Allow("ip:"+ip, "acct:"+email) {
		return Session{}, errs.RateLimited()
	}

	if email == "" || password == "" {
		return Session{}, errs.BadCredentials()
	}

	user, err := s.users.ByEmail(ctx, email)
	if err != nil {
		if store.IsNotFound(err) {
			// Burn the same time as a real verification so the response time
			// does not reveal whether the account exists.
			_, dummyErr := verifyPassword(password, dummyHash)
			logContinue("auth: dummy password verify", dummyErr)
			logContinue("auth: record login attempt", s.users.RecordLoginAttempt(ctx, email, ip, false))
			return Session{}, errs.BadCredentials()
		}
		return Session{}, errs.Internal(err)
	}

	ok, err := verifyPassword(password, user.PasswordHash)
	if err != nil {
		return Session{}, errs.Internal(err)
	}
	if !ok || !user.IsActive {
		logContinue("auth: record login attempt", s.users.RecordLoginAttempt(ctx, email, ip, false))
		return Session{}, errs.BadCredentials()
	}

	sessionID, err := randomToken(32)
	if err != nil {
		return Session{}, errs.Internal(err)
	}
	csrf, err := randomToken(32)
	if err != nil {
		return Session{}, errs.Internal(err)
	}

	expires := s.now().Add(s.idleTTL)
	if err := s.users.CreateSession(ctx, store.Session{
		ID:        sessionID,
		UserID:    user.ID,
		CSRFToken: csrf,
		ExpiresAt: expires,
		IP:        ip,
		UserAgent: userAgent,
	}); err != nil {
		return Session{}, errs.Internal(err)
	}

	logContinue("auth: record login attempt", s.users.RecordLoginAttempt(ctx, email, ip, true))

	return Session{ID: sessionID, CSRFToken: csrf, User: user, ExpiresAt: expires}, nil
}

// Authenticate resolves a session cookie (the raw token) to a user. Expiry
// is judged here against the session's own timestamps: idle means
// last_seen_at + idleTTL, absolute means created_at + maxTTL, whichever
// comes first. Touching slides last_seen_at (throttled to once a minute)
// and maintains the expires_at cache column for listing/purging; the
// judgement above stays authoritative for rows written before sliding
// existed, whose expires_at was fixed at creation.
// Authenticate returns the user, the session's CSRF token and the STORED
// session id (the token hash as held in auth_sessions.id), so callers never
// need to hash a cookie value themselves.
func (s *Auth) Authenticate(ctx context.Context, sessionID string) (domain.User, string, string, error) {
	if sessionID == "" {
		return domain.User{}, "", "", errs.Unauthenticated()
	}

	sess, user, err := s.users.SessionByID(ctx, sessionID)
	if err != nil {
		if store.IsNotFound(err) {
			return domain.User{}, "", "", errs.Unauthenticated()
		}
		return domain.User{}, "", "", errs.Internal(err)
	}
	if !user.IsActive {
		return domain.User{}, "", "", errs.Unauthenticated()
	}

	now := s.now()
	absoluteDeadline := sess.CreatedAt.Add(s.maxTTL)
	if now.After(sess.LastSeenAt.Add(s.idleTTL)) || now.After(absoluteDeadline) {
		logContinue("auth: delete expired session", s.users.DeleteSession(ctx, sess.ID))
		return domain.User{}, "", "", errs.Unauthenticated()
	}

	expiresAt := now.Add(s.idleTTL)
	if absoluteDeadline.Before(expiresAt) {
		expiresAt = absoluteDeadline
	}
	logContinue("auth: touch session", s.users.TouchSession(ctx, sess.ID, now, expiresAt, now.Add(-sessionTouchInterval)))

	return user, sess.CSRFToken, sess.ID, nil
}

// ChangePassword replaces the caller's password after re-verifying the
// current one, and clears the must-change flag so the restricted session
// becomes a full one (SEC-004). Other sessions of the account are revoked:
// whoever held them did not prove knowledge of the current password.
// keepStoredID is the caller's own stored session id.
func (s *Auth) ChangePassword(ctx context.Context, userID uuid.UUID, keepStoredID, current, newPassword string) error {
	if newPassword == current {
		return errs.FieldValidation("new_password", "Choose a different password.")
	}
	user, err := s.users.ByID(ctx, userID)
	if err != nil {
		if store.IsNotFound(err) {
			return errs.Unauthenticated()
		}
		return errs.Internal(err)
	}
	ok, err := verifyPassword(current, user.PasswordHash)
	if err != nil {
		return errs.Internal(err)
	}
	if !ok {
		return errs.FieldValidation("current_password", "That current password is not right.")
	}
	// Same screened policy as admin create/reset (SEC-013), anchored on
	// this account.
	if err := validateNewPassword(newPassword, user.Email, user.FullName); err != nil {
		return errs.FieldValidation("new_password", passwordPolicyMessage(err))
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return errs.Internal(err)
	}
	// One audited transaction, matching the administrator reset: the new
	// hash, the other-session revoke and the audit row commit together.
	err = s.tx.Audited(ctx, func(q store.Querier) (*store.AuditSpec, error) {
		if err := s.users.UpdatePasswordQ(ctx, q, userID, hash); err != nil {
			return nil, err
		}
		if err := s.users.DeleteUserSessionsExceptQ(ctx, q, userID, keepStoredID); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &userID, Action: ActPasswordChange, Entity: "user", EntityID: userID.String(), After: map[string]any{"sessions_revoked": true}}, nil
	})
	if err != nil {
		return errs.As(err)
	}
	return nil
}

// SignOut deletes the session row. sessionID is the stored id (hash), as
// carried in the request context by the session middleware.
func (s *Auth) SignOut(ctx context.Context, sessionID string) error {
	return s.users.DeleteSession(ctx, sessionID)
}

// CheckCSRF compares the header token to the session token in constant time.
func CheckCSRF(expected, given string) bool {
	if expected == "" || given == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(given)) == 1
}

// HashPassword produces a PHC-format argon2id string.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return "$argon2id$v=19$m=65536,t=3,p=4$" +
		base64.RawStdEncoding.EncodeToString(salt) + "$" +
		base64.RawStdEncoding.EncodeToString(key), nil
}

// dummyHash is a real PHC string used to burn time when the account is
// missing: it must parse and run the full argon2id derivation (a malformed
// literal returns before the KDF and turns the unknown-account path into a
// timing oracle). The salt decodes to "somesaltvalue", the key to 32 zero
// bytes, so no password ever verifies against it. TestDummyHashVerifiesWithoutError
// pins both properties.
const dummyHash = "$argon2id$v=19$m=65536,t=3,p=4$c29tZXNhbHR2YWx1ZQ$" +
	"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func verifyPassword(password, phc string) (bool, error) {
	parts := strings.Split(phc, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("auth: unsupported password hash")
	}

	memory, iterations, threads, err := parseArgonParams(parts[3])
	if err != nil {
		return false, err
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, err
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, err
	}

	got := argon2.IDKey([]byte(password), salt, iterations, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// parseArgonParams reads the "m=65536,t=3,p=4" segment of a PHC string.
func parseArgonParams(s string) (memory, iterations uint32, threads uint8, err error) {
	for _, part := range strings.Split(s, ",") {
		key, value, found := strings.Cut(part, "=")
		if !found {
			return 0, 0, 0, fmt.Errorf("auth: malformed hash parameter %q", part)
		}
		n, convErr := strconv.ParseUint(value, 10, 32)
		if convErr != nil {
			return 0, 0, 0, fmt.Errorf("auth: malformed hash parameter %q: %w", part, convErr)
		}
		switch key {
		case "m":
			memory = uint32(n)
		case "t":
			iterations = uint32(n)
		case "p":
			if n > 255 {
				return 0, 0, 0, fmt.Errorf("auth: thread count %d out of range", n)
			}
			threads = uint8(n)
		}
	}
	if memory == 0 || iterations == 0 || threads == 0 {
		return 0, 0, 0, errors.New("auth: incomplete argon2 parameters")
	}
	return memory, iterations, threads, nil
}

// randomToken returns n random bytes, base64url without padding.
func randomToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// NewID is a random UUIDv4 for a record we generate client-side of the database.
func NewID() uuid.UUID { return uuid.New() }
