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

func scanUser(row interface {
	Scan(dest ...any) error
}) (domain.User, error) {
	var u domain.User
	var roleID int64
	var roleName string
	var perms []string

	err := row.Scan(&u.ID, &u.Email, &u.FullName, &u.PasswordHash, &u.IsActive, &u.MustChangePassword,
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

// TouchSession slides a session's idle window, at most once per throttle
// interval: the row is rewritten only when last_seen_at is older than
// refreshBefore, so an active staff member costs one UPDATE a minute, not
// one per request. sessionID is the STORED id (the hash), as returned in
// Session.ID by SessionByID. expiresAt is the caller-computed sliding
// deadline (min(now+idle, created+max)), kept in the column for listing
// and purging; the authoritative idle/absolute judgement is Authenticate's.
func (r *Users) TouchSession(ctx context.Context, sessionID string, now, expiresAt, refreshBefore time.Time) error {
	_, err := r.db.Exec(ctx, `
		update auth_sessions
		set last_seen_at = $2, expires_at = $3
		where id = $1 and last_seen_at < $4`,
		sessionID, now, expiresAt, refreshBefore)
	return err
}

// Session is a stored staff session. ID is the stored form -- the SHA-256
// hash of the cookie token -- mirroring student sessions: a database dump
// must not be a set of live staff sessions.
type Session struct {
	ID         string
	UserID     uuid.UUID
	CSRFToken  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	IP         string
	UserAgent  string
}

// CreateSession stores a new session. The caller has already generated the
// raw token and the CSRF token with crypto/rand; only the token's hash is
// stored (in Session.ID), never the cookie value itself.
func (r *Users) CreateSession(ctx context.Context, s Session) error {
	_, err := r.db.Exec(ctx, `
		insert into auth_sessions (id, user_id, csrf_token, expires_at, ip, user_agent)
		values ($1, $2, $3, $4, nullif($5, '')::inet, $6)`,
		HashToken(s.ID), s.UserID, s.CSRFToken, s.ExpiresAt, s.IP, s.UserAgent)
	return err
}

// SessionByID loads a session and its user in one query. sessionID is the
// RAW cookie token; it is hashed here, the one place cookie values enter
// the store. There is deliberately no expires_at filter: idle and absolute
// expiry are judged by the caller against CreatedAt/LastSeenAt (the
// expires_at column is a maintained cache for listing/purging), which also
// keeps pre-fix rows -- whose expires_at was fixed at creation -- working.
func (r *Users) SessionByID(ctx context.Context, sessionID string) (Session, domain.User, error) {
	var s Session
	var u domain.User
	var roleID int64
	var roleName string
	var perms []string

	err := r.db.QueryRow(ctx, `
		select s.id, s.user_id, s.csrf_token, s.created_at, s.last_seen_at, s.expires_at,
		       u.id, u.email, u.full_name, u.password_hash, u.is_active, u.must_change_password,
		       r.id, r.name, r.permissions
		from auth_sessions s
		join users u on u.id = s.user_id
		join roles r on r.id = u.role_id
		where s.id = $1`, HashToken(sessionID)).
		Scan(&s.ID, &s.UserID, &s.CSRFToken, &s.CreatedAt, &s.LastSeenAt, &s.ExpiresAt,
			&u.ID, &u.Email, &u.FullName, &u.PasswordHash, &u.IsActive, &u.MustChangePassword,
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

// DeleteSession signs a session out. sessionID is the STORED id (hash),
// as returned in Session.ID -- management paths (logout, expiry, revoke)
// already hold the stored form; only SessionByID takes a raw cookie token.
func (r *Users) DeleteSession(ctx context.Context, sessionID string) error {
	_, err := r.db.Exec(ctx, `delete from auth_sessions where id = $1`, sessionID)
	return err
}

// UpdatePassword replaces a password hash and clears the must-change flag:
// the credential is now one the account holder chose (SEC-004).
func (r *Users) UpdatePasswordQ(ctx context.Context, q Querier, id uuid.UUID, hash string) error {
	_, err := q.Exec(ctx, `
		update users set password_hash = $2, must_change_password = false, updated_at = now()
		where id = $1`, id, hash)
	return err
}

// DeleteUserSessionsExcept signs every session of one user out except the
// stored session id kept (the session that just proved the current password).
func (r *Users) DeleteUserSessionsExceptQ(ctx context.Context, q Querier, userID uuid.UUID, keepStoredID string) error {
	_, err := q.Exec(ctx, `delete from auth_sessions where user_id = $1 and id <> $2`, userID, keepStoredID)
	return err
}

// DeleteUserSessions signs every session of one user out.
func (r *Users) DeleteUserSessions(ctx context.Context, userID uuid.UUID) error {
	return r.DeleteUserSessionsQ(ctx, r.db, userID)
}

// DeleteUserSessionsQ is DeleteUserSessions inside the caller's transaction,
// so a password reset and the session revoke commit together or not at all.
func (r *Users) DeleteUserSessionsQ(ctx context.Context, q Querier, userID uuid.UUID) error {
	_, err := q.Exec(ctx, `delete from auth_sessions where user_id = $1`, userID)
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

// IsNotFound is a small helper so callers do not import pgx.
func IsNotFound(err error) bool { return errors.Is(err, ErrNoRows) }
