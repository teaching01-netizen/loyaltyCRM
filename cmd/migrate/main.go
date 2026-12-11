// Command migrate applies the embedded migrations. It is run in the release step,
// never on boot: two replicas booting at once must not race a migration.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	_ "github.com/joho/godotenv/autoload"

	"github.com/warwick/checkin/db"
	"github.com/warwick/checkin/internal/cmdutil"
)

func main() {
	if err := run(); err != nil {
		slog.Error("migrate failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	command := "up"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	appCfg, err := cmdutil.LoadConfig()
	if err != nil {
		return err
	}
	dsn := appCfg.DatabaseURL

	source, err := iofs.New(db.Migrations, "migrations")
	if err != nil {
		return fmt.Errorf("embedded migrations: %w", err)
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("database url: %w", err)
	}
	// One connection: golang-migrate holds the advisory lock on it for the whole
	// run, and a pool would let another process slip between steps.
	cfg.MaxConns = 1

	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer pool.Close()

	// golang-migrate's postgres driver wants a database/sql connection, so the
	// pgx pool is opened through its stdlib adapter rather than twice.
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()

	conn, err := sqlDB.Conn(context.Background())
	if err != nil {
		return fmt.Errorf("migration connection: %w", err)
	}
	defer conn.Close()

	driver, err := postgres.WithConnection(context.Background(), conn, &postgres.Config{})
	if err != nil {
		return fmt.Errorf("migration driver: %w", err)
	}

	m, err := migrate.NewWithInstance("iofs", source, "postgres", driver)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer m.Close()

	switch command {
	case "force":
		// Recovery from a dirty version (e.g. a guarded down-migration
		// refused): set the version without running migrations.
		if len(os.Args) < 3 {
			return fmt.Errorf("force requires a version: migrate force <n>")
		}
		n, err := strconv.Atoi(os.Args[2])
		if err != nil {
			return fmt.Errorf("force version: %w", err)
		}
		if err := m.Force(n); err != nil {
			return fmt.Errorf("force: %w", err)
		}
		slog.Info("forced version", "version", n)
		return nil
	case "up":
		err = m.Up()
	case "down":
		err = m.Steps(-1)
	case "version":
		v, dirty, verr := m.Version()
		if verr != nil && !errors.Is(verr, migrate.ErrNilVersion) {
			return verr
		}
		slog.Info("version", "version", v, "dirty", dirty)
		return nil
	default:
		return fmt.Errorf("unknown command %q: up, down, force <n> or version", command)
	}

	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		v, dirty, _ := m.Version()
		return fmt.Errorf("%s failed at version %d (dirty %v): %w", command, v, dirty, err)
	}

	v, dirty, err := m.Version()
	if err != nil && !errors.Is(err, migrate.ErrNilVersion) {
		return err
	}
	slog.Info("migrated", "version", v, "dirty", dirty)
	return nil
}
