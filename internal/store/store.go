// Package store holds the SQL and the pgx plumbing. Every query is written
// out rather than generated, because the roster and the ledger are the product
// and should read as SQL a person can EXPLAIN. A repository never knows what a
// request is: it takes a context, a tx or a pool, and domain values.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store is the entry point. It owns the pool and offers a transaction helper.
// Sub-repositories are constructed once here and handed out through the
// accessors below, so the composition root wires each service with the same
// repository instances and nobody reaches for the pool directly.
type Store struct {
	pool *pgxpool.Pool

	users           *Users
	students        *Students
	points          *Points
	presets         *Presets
	attendance      *Attendance
	courses         *Courses
	rewards         *Rewards
	admin           *Admin
	studentSessions *StudentSessions
	audit           *Audit
	imports         *Imports
	media           *MediaStore
}

// New wraps a pool, constructing every sub-repository once over it.
func New(pool *pgxpool.Pool) *Store {
	s := &Store{pool: pool}
	s.users = NewUsers(pool)
	s.students = NewStudents(pool)
	s.points = NewPoints(pool)
	s.presets = NewPresets(pool)
	s.attendance = NewAttendance(pool)
	s.courses = NewCourses(pool)
	s.rewards = NewRewards(pool)
	s.admin = NewAdmin(pool)
	s.studentSessions = NewStudentSessions(pool)
	s.audit = NewAudit(pool)
	s.imports = NewImports(pool)
	s.media = NewMediaStore(pool)
	return s
}

// Users returns the user repository.
func (s *Store) Users() *Users { return s.users }

// Students returns the student repository.
func (s *Store) Students() *Students { return s.students }

// Points returns the points ledger repository.
func (s *Store) Points() *Points { return s.points }

// Presets returns the adjustment preset repository.
func (s *Store) Presets() *Presets { return s.presets }

// Attendance returns the attendance repository.
func (s *Store) Attendance() *Attendance { return s.attendance }

// Courses returns the course repository.
func (s *Store) Courses() *Courses { return s.courses }

// Rewards returns the reward repository.
func (s *Store) Rewards() *Rewards { return s.rewards }

// Admin returns the admin repository.
func (s *Store) Admin() *Admin { return s.admin }

// StudentSessions returns the student session repository.
func (s *Store) StudentSessions() *StudentSessions { return s.studentSessions }

// Audit returns the audit repository.
func (s *Store) Audit() *Audit { return s.audit }

// Imports returns the import batch repository.
func (s *Store) Imports() *Imports { return s.imports }

// MediaStore returns the media repository.
func (s *Store) MediaStore() *MediaStore { return s.media }

// Exec runs a statement on the pool. It makes *Store a Querier, so callers
// that need a pool-backed Querier (outside any transaction) can pass the
// Store itself instead of reaching for the pool.
func (s *Store) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return s.pool.Exec(ctx, sql, args...)
}

// Query runs a query on the pool. See Exec.
func (s *Store) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return s.pool.Query(ctx, sql, args...)
}

// QueryRow runs a single-row query on the pool. See Exec.
func (s *Store) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return s.pool.QueryRow(ctx, sql, args...)
}

// Querier is satisfied by both the pool and a transaction, so every repository
// method works inside or outside one.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// InTx runs fn in a transaction, rolling back on error or panic.
func (s *Store) InTx(ctx context.Context, fn func(tx Querier) error) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			logContinue("store: rollback", tx.Rollback(ctx))
			panic(p)
		}
	}()

	if err := fn(tx); err != nil {
		logContinue("store: rollback", tx.Rollback(ctx))
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// InTxValue is InTx for a function that produces a value.
func InTxValue[T any](ctx context.Context, s *Store, fn func(tx Querier) (T, error)) (T, error) {
	var out T
	err := s.InTx(ctx, func(tx Querier) error {
		v, err := fn(tx)
		if err != nil {
			return err
		}
		out = v
		return nil
	})
	return out, err
}

// Ping checks the database is reachable, used by /readyz.
func (s *Store) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.pool.Ping(ctx)
}

// ErrNoRows is re-exported so callers do not import pgx for one sentinel.
var ErrNoRows = pgx.ErrNoRows

// IsUniqueViolation reports whether an error is a unique constraint breach on a
// named constraint or index.
func IsUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	if pgErr.Code != "23505" {
		return false
	}
	if constraint == "" {
		return true
	}
	return pgErr.ConstraintName == constraint
}

// IsCheckViolation reports whether an error is a check constraint breach.
func IsCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == "23514"
}

// IsRestrictViolation reports the append-only trigger refusing a mutation.
func IsRestrictViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == "23001"
}

// IsForeignKeyViolation reports a reference to a row that does not exist. It is
// a validation failure wearing a database error, and the service turns it into
// a sentence about the field the caller got wrong.
func IsForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	return pgErr.Code == "23503"
}
