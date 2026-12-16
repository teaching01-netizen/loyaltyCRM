package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
)

const (
	// SessionScan is a capability that lasts one class and never slides.
	SessionScan = "scan"
	// SessionLogin is a remembered device, renewed on use.
	SessionLogin = "login"
)

// HashToken is the at-rest form of a student token. The cookie carries 256
// random bits; the table carries their SHA-256, so a database dump is not a set
// of usable sessions. No salt or KDF: the input is unguessable by construction,
// and a per-row cost would buy nothing a password hash is for.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// StudentSessions stores the capabilities a student holds. It is not staff
// auth: a student token reaches no staff route.
type StudentSessions struct{ db Querier }

func NewStudentSessions(db Querier) *StudentSessions { return &StudentSessions{db: db} }

// StudentSession is one stored capability.
type StudentSession struct {
	Hash              string
	StudentID         uuid.UUID
	Kind              string
	ExpiresAt         time.Time
	AbsoluteExpiresAt time.Time
	IP                string
	UserAgent         string
}

// Create inserts a session.
func (r *StudentSessions) Create(ctx context.Context, s StudentSession) error {
	_, err := r.db.Exec(ctx, `
		insert into student_sessions
		       (token_hash, student_id, kind, expires_at, absolute_expires_at, ip, user_agent)
		values ($1, $2, $3, $4, $5, nullif($6, '')::inet, $7)`,
		s.Hash, s.StudentID, s.Kind, s.ExpiresAt, s.AbsoluteExpiresAt, s.IP, s.UserAgent)
	return err
}

// Resolve returns the student behind a live session. It is a pure read: renewal
// is a separate call, so a page load cannot silently write.
func (r *StudentSessions) Resolve(ctx context.Context, hash string, now time.Time) (domain.Student, StudentSession, error) {
	row := r.db.QueryRow(ctx, `
		select ss.token_hash, ss.kind, ss.expires_at, ss.absolute_expires_at,
		       `+studentColumns+`,
		       coalesce(b.balance, 0)
		from student_sessions ss
		join students s on s.id = ss.student_id
		left join point_balances b on b.student_id = s.id
		where ss.token_hash = $1
		  and ss.expires_at > $2
		  and ss.absolute_expires_at > $2`, hash, now)

	var (
		sess StudentSession
		st   domain.Student
	)
	if err := row.Scan(&sess.Hash, &sess.Kind, &sess.ExpiresAt, &sess.AbsoluteExpiresAt,
		&st.ID, &st.WCode, &st.FirstNameEN, &st.LastNameEN,
		&st.Nickname, &st.FullName, &st.School, &st.PhoneHash, &st.ParentPhoneHash, &st.PhoneEnc, &st.ParentPhoneEnc,
		&st.AvatarURL, &st.IsActive, &st.ExpiresAt, &st.Balance); err != nil {
		return domain.Student{}, StudentSession{}, err
	}
	sess.StudentID = st.ID
	return st, sess, nil
}

// Renew slides a login's expiry, at most once per refreshAfter. The guard is the
// data itself: a row is renewed only when less than refreshAfter of its window
// remains, so an active student costs one UPDATE an hour, not one per request.
// A scan is never renewed; its 30 minutes are fixed.
func (r *StudentSessions) Renew(ctx context.Context, hash string, now time.Time, idle, refreshAfter time.Duration) (time.Time, bool, error) {
	expiry := now.Add(idle)
	threshold := expiry.Add(-refreshAfter)

	var renewed time.Time
	err := r.db.QueryRow(ctx, `
		update student_sessions
		   set expires_at = least($2, absolute_expires_at),
		       last_seen_at = $3
		 where token_hash = $1
		   and kind = $4
		   and expires_at > $3
		   and absolute_expires_at > $3
		   and expires_at < absolute_expires_at
		   and expires_at < $5
		returning expires_at`,
		hash, expiry, now, SessionLogin, threshold).Scan(&renewed)
	if errors.Is(err, ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	return renewed, true, nil
}

// Delete ends one session, which is what signing out means.
func (r *StudentSessions) Delete(ctx context.Context, hash string) error {
	_, err := r.db.Exec(ctx, `delete from student_sessions where token_hash = $1`, hash)
	return err
}

// DeleteForStudent removes one kind of session for a student. A login uses it to
// retire the scan capability it supersedes.
func (r *StudentSessions) DeleteForStudent(ctx context.Context, studentID uuid.UUID, kind string) (int64, error) {
	tag, err := r.db.Exec(ctx,
		`delete from student_sessions where student_id = $1 and kind = $2`, studentID, kind)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// DeleteAllForStudent ends every session a student holds, on every device.
// It takes the caller's Querier so termination can include it in its
// transaction: a closed account keeps no live device, atomically.
func (r *StudentSessions) DeleteAllForStudent(ctx context.Context, q Querier, studentID uuid.UUID) error {
	_, err := q.Exec(ctx, `delete from student_sessions where student_id = $1`, studentID)
	return err
}

// CreateCappedLogin inserts a login session and evicts the oldest login
// sessions beyond cap (SEC-002: evict-oldest semantics — the newest sign-in
// always succeeds; a forgotten device falls off silently). The advisory
// lock serializes concurrent logins for the same student so the cap holds
// under races. Scan sessions are never counted or evicted here.
func (r *StudentSessions) CreateCappedLogin(ctx context.Context, s StudentSession, capN int) error {
	// The tx runner lives on Store; this repo wraps the pool, so open the
	// transaction through the pool-capable Querier when available.
	txRepo, ok := r.db.(interface {
		BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
	})
	if !ok {
		return r.Create(ctx, s)
	}
	tx, err := txRepo.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext($1))`, "student-login:"+s.StudentID.String()); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		insert into student_sessions
		       (token_hash, student_id, kind, expires_at, absolute_expires_at, ip, user_agent)
		values ($1, $2, $3, $4, $5, nullif($6, '')::inet, $7)`,
		s.Hash, s.StudentID, s.Kind, s.ExpiresAt, s.AbsoluteExpiresAt, s.IP, s.UserAgent); err != nil {
		return err
	}
	if capN > 0 {
		if _, err := tx.Exec(ctx, `
			delete from student_sessions
			 where token_hash in (
			   select token_hash from student_sessions
			    where student_id = $1 and kind = $2 and token_hash <> $3
			    order by last_seen_at desc, created_at desc
			    offset $4)`, s.StudentID, SessionLogin, s.Hash, capN-1); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// LoginSessionRow is one device row for the student's own list.
type LoginSessionRow struct {
	Hash       string
	IP         string
	UserAgent  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// ListLoginSessions returns the student's live login sessions, newest first.
func (r *StudentSessions) ListLoginSessions(ctx context.Context, studentID uuid.UUID) ([]LoginSessionRow, error) {
	rows, err := r.db.Query(ctx, `
		select token_hash, coalesce(ip::text,''), coalesce(user_agent,''), created_at, last_seen_at, expires_at
		from student_sessions
		where student_id = $1 and kind = $2 and expires_at > now() and absolute_expires_at > now()
		order by last_seen_at desc`, studentID, SessionLogin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LoginSessionRow{}
	for rows.Next() {
		var row LoginSessionRow
		if err := rows.Scan(&row.Hash, &row.IP, &row.UserAgent, &row.CreatedAt, &row.LastSeenAt, &row.ExpiresAt); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// DeleteLoginByHash ends one login session of this student (device revoke).
// Reports whether a row was deleted; another student's hash never matches.
func (r *StudentSessions) DeleteLoginByHash(ctx context.Context, hash string, studentID uuid.UUID) (bool, error) {
	tag, err := r.db.Exec(ctx, `
		delete from student_sessions where token_hash = $1 and student_id = $2 and kind = $3`,
		hash, studentID, SessionLogin)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// RecordStudentAttempt appends one student-door attempt (SEC-002): wcode,
// ip, door and outcome only — never a phone or any credential value.
func (r *StudentSessions) RecordStudentAttempt(ctx context.Context, wcode, ip, door string, succeeded bool) error {
	_, err := r.db.Exec(ctx, `
		insert into student_login_attempts (wcode, ip, door, succeeded)
		values ($1, nullif($2, '')::inet, $3, $4)`,
		truncateWCode(wcode), ip, door, succeeded)
	return err
}

func truncateWCode(wcode string) string {
	if len(wcode) > 32 {
		return wcode[:32]
	}
	return wcode
}

// Purge removes sessions past either window.
func (r *StudentSessions) Purge(ctx context.Context, now time.Time) (int64, error) {
	tag, err := r.db.Exec(ctx,
		`delete from student_sessions where expires_at <= $1 or absolute_expires_at <= $1`, now)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
