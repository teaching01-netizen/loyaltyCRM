package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/warwick/checkin/db"
)

// RunMigrationsUp applies every embedded migration to the database at dsn
// (doc 10 appendix R1: extracted from cmd/migrate so the full-sync worker
// can migrate its fresh target; cmd/migrate keeps its own CLI behaviour).
// One connection: golang-migrate holds the advisory lock on it.
func RunMigrationsUp(ctx context.Context, dsn string) error {
	source, err := iofs.New(db.Migrations, "migrations")
	if err != nil {
		return fmt.Errorf("embedded migrations: %w", err)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("database url: %w", err)
	}
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer pool.Close()
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migration connection: %w", err)
	}
	defer conn.Close()
	driver, err := postgres.WithConnection(ctx, conn, &postgres.Config{})
	if err != nil {
		return fmt.Errorf("migration driver: %w", err)
	}
	m, err := migrate.NewWithInstance("iofs", source, "postgres", driver)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer m.Close()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		v, dirty, _ := m.Version()
		return fmt.Errorf("migrations failed at version %d (dirty %v): %w", v, dirty, err)
	}
	return nil
}

// CurrentDatabaseName returns this pool's database name (the full-sync
// same-database guard compares names without ever handling a DSN string).
func (s *Store) CurrentDatabaseName(ctx context.Context) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, "select current_database()").Scan(&name)
	return name, err
}

// CheckFreshTarget enforces the loader precondition (doc 10 R1, shared with
// cmd/load): every domain table empty except the seeded roles (<=3).
func CheckFreshTarget(ctx context.Context, q Querier) error {
	emptyChecks := []string{"campaigns", "courses", "course_campaigns", "enrollments", "rewards", "redemptions", "attendance_sessions", "checkins", "points_ledger", "students", "users"}
	for _, t := range emptyChecks {
		var n int
		if err := q.QueryRow(ctx, "SELECT count(*) FROM "+t).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("target table %s not empty (%d rows); load requires a fresh database", t, n)
		}
	}
	var roleN int
	if err := q.QueryRow(ctx, "SELECT count(*) FROM roles").Scan(&roleN); err != nil {
		return err
	}
	if roleN > 3 {
		return fmt.Errorf("roles has %d rows, expected seed only (<=3)", roleN)
	}
	return nil
}

// FullSyncGates are the post-load checks of a fresh rebuild (doc 10 A.3):
// negative balances and a ledger/balance sum mismatch are hard failures;
// variance against the legacy site's own CurrentPoint is informational.
type FullSyncGates struct {
	NegativeBalances     int
	LedgerBalanceMatch   bool
	BalanceVarianceVsOld int
}

// CheckFullSyncGates runs the gates; hardFail reports whether a hard gate
// failed (negative balances, or ledger sum != balance sum).
func CheckFullSyncGates(ctx context.Context, q Querier) (FullSyncGates, bool, error) {
	var g FullSyncGates
	if err := q.QueryRow(ctx, "SELECT count(*) FROM point_balances WHERE balance < 0").Scan(&g.NegativeBalances); err != nil {
		return g, false, err
	}
	var ledgerSum, balanceSum int64
	if err := q.QueryRow(ctx, "SELECT (SELECT coalesce(sum(points),0) FROM points_ledger), (SELECT coalesce(sum(balance),0) FROM point_balances)").Scan(&ledgerSum, &balanceSum); err != nil {
		return g, false, err
	}
	g.LedgerBalanceMatch = ledgerSum == balanceSum
	if err := q.QueryRow(ctx, `SELECT count(*) FROM mig.stg_expected_balances e
		JOIN point_balances b ON b.student_id = e.student_id::uuid
		WHERE b.balance <> e.old_current_point::integer`).Scan(&g.BalanceVarianceVsOld); err != nil {
		return g, false, err
	}
	hard := g.NegativeBalances > 0 || !g.LedgerBalanceMatch
	return g, hard, nil
}
