package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
)

// Users is the staff account repository.
type Users struct{ db Querier }

func NewUsers(db Querier) *Users { return &Users{db: db} }

const userColumns = `
	u.id, u.email, u.full_name, u.password_hash, u.is_active,
	r.id, r.name, r.permissions`

func scanUser(row interface {
	Scan(dest ...any) error
}) (domain.User, error) {
	var u domain.User
	var roleID int64
	var roleName string
	var perms []string

	err := row.Scan(&u.ID, &u.Email, &u.FullName, &u.PasswordHash, &u.IsActive,
		&roleID, &roleName, &perms)
	if err != nil {
		return domain.User{}, err
	}

	u.Role = domain.Role{ID: roleID, Name: roleName, Permissions: make([]domain.Permission, len(perms))}
	for i, p := range perms {
		u.Role.Permissions[i] = domain.Permission(p)
	}
	return u, nil
}

// ByEmail looks a user up for sign-in. It returns the row even when inactive,
// so the caller can give one message for both cases.
func (r *Users) ByEmail(ctx context.Context, email string) (domain.User, error) {
	row := r.db.QueryRow(ctx, `
		select `+userColumns+`
		from users u
		join roles r on r.id = u.role_id
		where u.email = $1`, email)
	return scanUser(row)
}

// ByID loads a user for the session middleware.
func (r *Users) ByID(ctx context.Context, id uuid.UUID) (domain.User, error) {
	row := r.db.QueryRow(ctx, `
		select `+userColumns+`
		from users u
		join roles r on r.id = u.role_id
		where u.id = $1`, id)
	return scanUser(row)
}

// Create inserts a staff account.
func (r *Users) Create(ctx context.Context, email, fullName, passwordHash string, roleID int64, createdBy *uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	err := r.db.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id, created_by)
		values ($1, $2, $3, $4, $5)
		returning id`, email, fullName, passwordHash, roleID, createdBy).Scan(&id)
	return id, err
}

// TouchSession updates the last-seen timestamp, which drives the idle timeout.
func (r *Users) TouchSession(ctx context.Context, sessionID string) error {
	_, err := r.db.Exec(ctx, `update auth_sessions set last_seen_at = now() where id = $1`, sessionID)
	return err
}

// Session is a stored staff session.
type Session struct {
	ID        string
	UserID    uuid.UUID
	CSRFToken string
	ExpiresAt time.Time
	IP        string
	UserAgent string
}

// CreateSession stores a new session. The caller has already generated the id
// and the CSRF token with crypto/rand.
func (r *Users) CreateSession(ctx context.Context, s Session) error {
	_, err := r.db.Exec(ctx, `
		insert into auth_sessions (id, user_id, csrf_token, expires_at, ip, user_agent)
		values ($1, $2, $3, $4, nullif($5, '')::inet, $6)`,
		s.ID, s.UserID, s.CSRFToken, s.ExpiresAt, s.IP, s.UserAgent)
	return err
}

// SessionByID loads a session and its user in one query.
func (r *Users) SessionByID(ctx context.Context, sessionID string) (Session, domain.User, error) {
	var s Session
	var u domain.User
	var roleID int64
	var roleName string
	var perms []string

	err := r.db.QueryRow(ctx, `
		select s.id, s.user_id, s.csrf_token, s.expires_at,
		       u.id, u.email, u.full_name, u.password_hash, u.is_active,
		       r.id, r.name, r.permissions
		from auth_sessions s
		join users u on u.id = s.user_id
		join roles r on r.id = u.role_id
		where s.id = $1 and s.expires_at > now()`, sessionID).
		Scan(&s.ID, &s.UserID, &s.CSRFToken, &s.ExpiresAt,
			&u.ID, &u.Email, &u.FullName, &u.PasswordHash, &u.IsActive,
			&roleID, &roleName, &perms)
	if err != nil {
		return Session{}, domain.User{}, err
	}

	u.Role = domain.Role{ID: roleID, Name: roleName, Permissions: make([]domain.Permission, len(perms))}
	for i, p := range perms {
		u.Role.Permissions[i] = domain.Permission(p)
	}
	return s, u, nil
}

// DeleteSession signs a session out.
func (r *Users) DeleteSession(ctx context.Context, sessionID string) error {
	_, err := r.db.Exec(ctx, `delete from auth_sessions where id = $1`, sessionID)
	return err
}

// DeleteUserSessions signs every session of one user out.
func (r *Users) DeleteUserSessions(ctx context.Context, userID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `delete from auth_sessions where user_id = $1`, userID)
	return err
}

// PurgeExpiredSessions is called on a ticker.
func (r *Users) PurgeExpiredSessions(ctx context.Context) (int64, error) {
	tag, err := r.db.Exec(ctx, `delete from auth_sessions where expires_at < now()`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// RecordLoginAttempt writes an audit row for the throttle and for review.
func (r *Users) RecordLoginAttempt(ctx context.Context, email, ip string, succeeded bool) error {
	_, err := r.db.Exec(ctx, `
		insert into login_attempts (email, ip, succeeded)
		values (nullif($1, ''), coalesce(nullif($2, '')::inet, '0.0.0.0'::inet), $3)`,
		email, ip, succeeded)
	return err
}

// RecentFailures counts failed attempts from an IP in a window, for the
// throttle. The in-memory limiter is the fast path; this survives a restart.
func (r *Users) RecentFailures(ctx context.Context, ip string, window time.Duration) (int, error) {
	var n int
	err := r.db.QueryRow(ctx, `
		select count(*) from login_attempts
		where ip = coalesce(nullif($1, '')::inet, '0.0.0.0'::inet)
		  and succeeded = false
		  and at > now() - $2::interval`, ip, window.String()).Scan(&n)
	return n, err
}

// IsNotFound is a small helper so callers do not import pgx.
func IsNotFound(err error) bool { return errors.Is(err, ErrNoRows) }
