package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"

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
		       s.id, s.wcode, s.first_name_en, s.last_name_en,
		       coalesce(s.nickname, ''), s.full_name, coalesce(s.school, ''),
		       coalesce(s.phone, ''), coalesce(s.parent_phone, ''),
		       coalesce(s.avatar_url, ''), s.is_active, s.expires_at,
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
		&st.Nickname, &st.FullName, &st.School, &st.Phone, &st.ParentPhone,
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
func (r *StudentSessions) DeleteAllForStudent(ctx context.Context, studentID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `delete from student_sessions where student_id = $1`, studentID)
	return err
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
