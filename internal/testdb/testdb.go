// Package testdb provides the shared database pool for tests that need a
// real Postgres database. It is the only reader of the test database URL
// env var for tests that adopt it.
package testdb

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Open returns a pool connected to the test database, registered with
// t.Cleanup. It skips the test when the test database URL is unset, so a
// developer without Postgres still gets a green suite.
func Open(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return open(t, false, 0)
}

// OpenWithMaxConns is Open with the pool capped at n connections. Race
// tests need it: with a small pool the racers queue behind each other and
// a race that never overlaps proves nothing. n <= 0 means the default.
func OpenWithMaxConns(t *testing.T, n int) *pgxpool.Pool {
	t.Helper()
	return open(t, false, n)
}

// Require is Open, but fails the test instead of skipping when the test
// database URL is unset (CI mode, where a skip would hide a missing DB).
func Require(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return open(t, true, 0)
}

func open(t *testing.T, required bool, maxConns int) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		if required {
			t.Fatalf("TEST_DATABASE_URL not set")
		}
		t.Skip("TEST_DATABASE_URL not set")
	}
	var pool *pgxpool.Pool
	var err error
	if maxConns > 0 {
		cfg, perr := pgxpool.ParseConfig(url)
		if perr != nil {
			t.Fatalf("testdb: parse config: %v", perr)
		}
		cfg.MaxConns = int32(maxConns)
		pool, err = pgxpool.NewWithConfig(context.Background(), cfg)
	} else {
		pool, err = pgxpool.New(context.Background(), url)
	}
	if err != nil {
		t.Fatalf("testdb: pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}
