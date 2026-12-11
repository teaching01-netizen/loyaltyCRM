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
	return open(t, false)
}

// Require is Open, but fails the test instead of skipping when the test
// database URL is unset (CI mode, where a skip would hide a missing DB).
func Require(t *testing.T) *pgxpool.Pool {
	t.Helper()
	return open(t, true)
}

func open(t *testing.T, required bool) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		if required {
			t.Fatalf("TEST_DATABASE_URL not set")
		}
		t.Skip("TEST_DATABASE_URL not set")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatalf("testdb: pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}
