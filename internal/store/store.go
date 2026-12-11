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
type Store struct {
	pool *pgxpool.Pool
}

// New wraps a pool.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Pool exposes the pool for the readiness check.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Querier is satisfied by both the pool and a transaction, so every repository
// method works inside or outside one.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// InTx runs fn in a transaction, rolling back on error or panic.
func (s *Store) InTx(ctx context.Context, fn func(tx pgx.Tx) error) error {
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
func InTxValue[T any](ctx context.Context, s *Store, fn func(tx pgx.Tx) (T, error)) (T, error) {
	var out T
	err := s.InTx(ctx, func(tx pgx.Tx) error {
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
