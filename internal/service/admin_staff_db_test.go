package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// S14: a role write holds its audited transaction's sole pool connection;
// the before-image read must ride that transaction, never a second pool
// acquisition. With MaxConns=1 the old code waited on itself forever.
func TestStaffProbeRoleWritesPoolOne(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 1)
	db := store.New(pool)
	ctx := context.Background()

	tag := strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	var roleID int64
	if err := pool.QueryRow(ctx, `insert into roles (name, permissions) values ($1, ARRAY['home']::text[]) returning id`, "S14 role "+tag).Scan(&roleID); err != nil {
		t.Fatalf("seed role: %v", err)
	}
	var actorID uuid.UUID
	if err := pool.QueryRow(ctx, `insert into users (email, full_name, password_hash, role_id) values ($1, 'S14 Actor', 'x', $2) returning id`, "s14-"+tag+"@test.local", roleID).Scan(&actorID); err != nil {
		t.Fatalf("seed actor: %v", err)
	}
	actor := domain.User{ID: actorID}
	staff := service.NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), nil).AdminStaff

	wctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	role, err := staff.SetRolePermissions(wctx, roleID, []domain.Permission{domain.PermHome, domain.PermPoint}, actor)
	if err != nil {
		t.Fatalf("SetRolePermissions with one connection: %v", err)
	}
	if len(role.Permissions) != 2 {
		t.Fatalf("permissions not updated: %v", role.Permissions)
	}
	var audits int
	if err := pool.QueryRow(ctx, `select count(*) from audit_log where action = 'role.update' and entity_id = $1`, fmt.Sprint(roleID)).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("role.update audits = %d err=%v, want 1", audits, err)
	}

	var delID int64
	if err := pool.QueryRow(ctx, `insert into roles (name, permissions) values ($1, ARRAY['home']::text[]) returning id`, "S14 del "+tag).Scan(&delID); err != nil {
		t.Fatalf("seed delete role: %v", err)
	}
	wctx2, cancel2 := context.WithTimeout(ctx, 15*time.Second)
	defer cancel2()
	if err := staff.DeleteRole(wctx2, delID, actor); err != nil {
		t.Fatalf("DeleteRole with one connection: %v", err)
	}
	if _, err := db.Admin().RoleByID(ctx, delID); !store.IsNotFound(err) {
		t.Fatalf("deleted role still readable: %v", err)
	}
}

// S19: a live lease is never stolen at boot, an expired one is fenced, and
// a takeover makes the old owner's writes fail while the new owner proceeds.
func TestStaffProbeSyncLeaseFencing(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 2)
	db := store.New(pool)
	ctx := context.Background()

	jobID, owner, err := db.CreateSyncJobOwned(ctx, "sync", nil, "/tmp/staff-lease-test")
	if err != nil {
		t.Fatalf("create owned job: %v", err)
	}
	if n, err := db.FailStaleRunningSyncJobs(ctx); err != nil || n != 0 {
		t.Fatalf("boot reconcile stole a live lease: n=%d err=%v", n, err)
	}
	if ok, err := db.RenewSyncJobLease(ctx, jobID, owner); err != nil || !ok {
		t.Fatalf("renew own lease: ok=%v err=%v", ok, err)
	}
	if _, err := pool.Exec(ctx, `update sync_jobs set lease_expires_at = now() - interval '1 second' where id = $1`, jobID); err != nil {
		t.Fatal(err)
	}
	nextID, nextOwner, err := db.CreateSyncJobOwned(ctx, "sync", nil, "/tmp/staff-lease-test-2")
	if err != nil {
		t.Fatalf("takeover after expiry: %v", err)
	}
	if nextID == jobID {
		t.Fatalf("takeover reused job %d", jobID)
	}
	if err := db.UpdateSyncJobOwned(ctx, jobID, owner, "completed", "completed", nil, "", true); err == nil {
		t.Fatal("old owner published after takeover; want fencing error")
	}
	if err := db.UpdateSyncJobOwned(ctx, nextID, nextOwner, "completed", "completed", nil, "", true); err != nil {
		t.Fatalf("new owner completion: %v", err)
	}
}
