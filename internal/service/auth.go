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
	"golang.org/x/time/rate"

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

// Auth handles sign-in, sessions and the throttle.
type Auth struct {
	users    *store.Users
	sessions *store.Users
	idleTTL  time.Duration
	maxTTL   time.Duration
	limiter  *rate.Limiter
	now      func() time.Time
}

// NewAuth wires the service.
func NewAuth(users *store.Users, idleTTL, maxTTL time.Duration) *Auth {
	return &Auth{
		users:    users,
		sessions: users,
		idleTTL:  idleTTL,
		maxTTL:   maxTTL,
		// 10 attempts burst, then one every 6 seconds. Enough for a person who
		// mistyped, hostile to a script.
		limiter: rate.NewLimiter(rate.Every(6*time.Second), 10),
		now:     time.Now,
	}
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
	if !s.limiter.Allow() {
		return Session{}, errs.RateLimited()
	}

	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return Session{}, errs.BadCredentials()
	}

	user, err := s.users.ByEmail(ctx, email)
	if err != nil {
		if store.IsNotFound(err) {
			// Burn the same time as a real verification so the response time
			// does not reveal whether the account exists.
			_, _ = verifyPassword(password, dummyHash)
			_ = s.users.RecordLoginAttempt(ctx, email, ip, false)
			return Session{}, errs.BadCredentials()
		}
		return Session{}, errs.Internal(err)
	}

	ok, err := verifyPassword(password, user.PasswordHash)
	if err != nil {
		return Session{}, errs.Internal(err)
	}
	if !ok || !user.IsActive {
		_ = s.users.RecordLoginAttempt(ctx, email, ip, false)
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

	_ = s.users.RecordLoginAttempt(ctx, email, ip, true)

	return Session{ID: sessionID, CSRFToken: csrf, User: user, ExpiresAt: expires}, nil
}

// Authenticate resolves a session cookie to a user, refreshing the idle timer.
func (s *Auth) Authenticate(ctx context.Context, sessionID string) (domain.User, string, error) {
	if sessionID == "" {
		return domain.User{}, "", errs.Unauthenticated()
	}

	sess, user, err := s.users.SessionByID(ctx, sessionID)
	if err != nil {
		if store.IsNotFound(err) {
			return domain.User{}, "", errs.Unauthenticated()
		}
		return domain.User{}, "", errs.Internal(err)
	}
	if !user.IsActive {
		return domain.User{}, "", errs.Unauthenticated()
	}

	// Idle timeout, then the absolute cap.
	now := s.now()
	if now.Sub(sess.ExpiresAt.Add(-s.idleTTL)) > s.maxTTL {
		_ = s.users.DeleteSession(ctx, sessionID)
		return domain.User{}, "", errs.Unauthenticated()
	}
	_ = s.users.TouchSession(ctx, sessionID)

	return user, sess.CSRFToken, nil
}

// SignOut deletes the session row.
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

// dummyHash is a real PHC string used to burn time when the account is missing.
const dummyHash = "$argon2id$v=19$m=65536,t=3,p=4$c29tZXNhbHR2YWx1ZQ$" +
	"1m4oQ0kZ0Yw7Yw7Yw7Yw7Yw7Yw7Yw7Yw7Yw7Yw7Yw"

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
