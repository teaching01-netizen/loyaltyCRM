package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// SEC-011 DB proof: the fresh-load path (AssignTempPasswords +
// InsertFreshStaged) creates accounts that must change their temporary
// password at first sign-in, with 144-bit generated passwords.
func TestFreshLoadTempPasswordsMustChange(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	tag := strings.ReplaceAll(uuid.NewString()[:8], "-", "")

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	// Staging schema (idempotent guard: only exec DDL when absent).
	var migExists bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from pg_namespace where nspname = 'mig')`).Scan(&migExists); err != nil {
		t.Fatal(err)
	}
	if !migExists {
		if _, err := tx.Exec(ctx, store.StagingDDL); err != nil {
			t.Fatalf("staging DDL: %v", err)
		}
	}
	if _, err := tx.Exec(ctx, `delete from mig.stg_users`); err != nil {
		t.Fatal(err)
	}
	var roleID int64
	if err := tx.QueryRow(ctx, `select id from roles where name = 'Administrator'`).Scan(&roleID); err != nil {
		t.Fatalf("admin role: %v", err)
	}
	userID := uuid.New()
	email := "load-temp-" + tag + "@test.local"
	if _, err := tx.Exec(ctx, `insert into mig.stg_users (id, email, full_name, password_hash, role_id, is_active)
		values ($1, $2, 'Load Temp', '', $3, 'true')`, userID.String(), email, fmtInt(roleID)); err != nil {
		t.Fatalf("stage user: %v", err)
	}
	creds, err := store.AssignTempPasswords(ctx, tx, service.GenerateTempPassword, service.HashPassword)
	if err != nil {
		t.Fatalf("assign temp passwords: %v", err)
	}
	if len(creds) != 1 {
		t.Fatalf("creds: got %d, want 1", len(creds))
	}
	if len(creds[0].Password) != 24 {
		t.Fatalf("temp password length: got %d, want 24 (144 bits)", len(creds[0].Password))
	}
	if _, err := store.InsertFreshStaged(ctx, tx, service.TestPhoneCrypto(), service.SanitizeRichText); err != nil {
		t.Fatalf("insert fresh staged: %v", err)
	}
	var mustChange bool
	var pwHash string
	if err := tx.QueryRow(ctx, `select must_change_password, password_hash from users where id = $1`, userID).Scan(&mustChange, &pwHash); err != nil {
		t.Fatalf("load live user: %v", err)
	}
	if !mustChange {
		t.Fatal("load-path account does not carry must_change_password")
	}
	if pwHash == "" || strings.Contains(pwHash, creds[0].Password) {
		t.Fatal("password hash missing or contains plaintext")
	}
}

func fmtInt(v int64) string {
	return fmt.Sprint(v)
}
