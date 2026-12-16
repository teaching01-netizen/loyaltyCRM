package service_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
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
	staff := service.NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), nil, service.TestPhoneCrypto()).AdminStaff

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
	live := func(id int64, o string) bool {
		ok, err := db.SyncJobLeaseLive(ctx, id, o)
		if err != nil {
			t.Fatalf("SyncJobLeaseLive(%d): %v", id, err)
		}
		return ok
	}
	if !live(jobID, owner) || live(jobID, "wrong-owner") {
		t.Fatal("SyncJobLeaseLive must be true only for the owner's live lease")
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
	if live(jobID, owner) {
		t.Fatal("taken-over job must not report a live lease")
	}
	if !live(nextID, nextOwner) {
		t.Fatal("new owner's lease must be live")
	}
	// A NULL lease counts live only for the matching owner, and renewal
	// works from NULL but never resurrects an expired lease (S19).
	if _, err := pool.Exec(ctx, `update sync_jobs set lease_expires_at = null where id = $1`, nextID); err != nil {
		t.Fatal(err)
	}
	if !live(nextID, nextOwner) || live(nextID, owner) {
		t.Fatal("NULL lease must count live only for its owner")
	}
	if ok, err := db.RenewSyncJobLease(ctx, nextID, nextOwner); err != nil || !ok {
		t.Fatalf("renew with NULL lease: ok=%v err=%v", ok, err)
	}
	if _, err := pool.Exec(ctx, `update sync_jobs set lease_expires_at = now() - interval '1 second' where id = $1`, nextID); err != nil {
		t.Fatal(err)
	}
	if live(nextID, nextOwner) {
		t.Fatal("expired lease must not be live")
	}
	if ok, err := db.RenewSyncJobLease(ctx, nextID, nextOwner); err != nil || ok {
		t.Fatalf("renewing an expired lease must fail: ok=%v err=%v", ok, err)
	}
	if _, err := pool.Exec(ctx, `update sync_jobs set lease_expires_at = null where id = $1`, nextID); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateSyncJobOwned(ctx, jobID, owner, "completed", "completed", nil, "", true); err == nil {
		t.Fatal("old owner published after takeover; want fencing error")
	}
	if err := db.UpdateSyncJobOwned(ctx, nextID, nextOwner, "completed", "completed", nil, "", true); err != nil {
		t.Fatalf("new owner completion: %v", err)
	}
}

// S14: two concurrent permission writes on a 2-connection pool both
// succeed (serialized by the advisory + row locks), each audits once,
// and the final set is exactly one writer's set -- never a mix. A bogus
// actor makes the audit insert fail its FK, rolling the write back.
func TestStaffProbeRoleWritesConcurrentAndForcedAuditFailure(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 2)
	db := store.New(pool)
	ctx := context.Background()
	tag := strings.ReplaceAll(uuid.NewString()[:8], "-", "")

	var raceRoleID int64
	if err := pool.QueryRow(ctx, `insert into roles (name, permissions) values ($1, ARRAY['home']::text[]) returning id`, "S14 race "+tag).Scan(&raceRoleID); err != nil {
		t.Fatalf("seed race role: %v", err)
	}
	var actorID uuid.UUID
	if err := pool.QueryRow(ctx, `insert into users (email, full_name, password_hash, role_id) values ($1, 'S14 Race Actor', 'x', $2) returning id`, "s14race-"+tag+"@test.local", raceRoleID).Scan(&actorID); err != nil {
		t.Fatalf("seed actor: %v", err)
	}
	actor := domain.User{ID: actorID}
	staff := service.NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), nil, service.TestPhoneCrypto()).AdminStaff

	sameSet := func(got, want []domain.Permission) bool {
		if len(got) != len(want) {
			return false
		}
		seen := make(map[domain.Permission]int, len(got))
		for _, p := range got {
			seen[p]++
		}
		for _, p := range want {
			seen[p]--
			if seen[p] < 0 {
				return false
			}
		}
		return true
	}
	auditCount := func() int {
		var n int
		if err := pool.QueryRow(ctx, `select count(*) from audit_log where action = 'role.update' and entity_id = $1`, fmt.Sprint(raceRoleID)).Scan(&n); err != nil {
			t.Fatalf("role.update audit count: %v", err)
		}
		return n
	}

	sets := [][]domain.Permission{
		{domain.PermHome, domain.PermPoint},
		{domain.PermHome, domain.PermCampaign},
	}
	start := make(chan struct{})
	errCh := make(chan error, len(sets))
	var wg sync.WaitGroup
	for _, set := range sets {
		wg.Add(1)
		go func(set []domain.Permission) {
			defer wg.Done()
			<-start
			cctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, err := staff.SetRolePermissions(cctx, raceRoleID, set, actor)
			errCh <- err
		}(set)
	}
	close(start)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent SetRolePermissions: %v", err)
		}
	}
	if n := auditCount(); n != 2 {
		t.Fatalf("role.update audits = %d, want 2", n)
	}
	finalRole, err := db.Admin().RoleByID(ctx, raceRoleID)
	if err != nil {
		t.Fatalf("read race role: %v", err)
	}
	if !sameSet(finalRole.Permissions, sets[0]) && !sameSet(finalRole.Permissions, sets[1]) {
		t.Fatalf("final permissions are a mix of both writes: %v", finalRole.Permissions)
	}

	bogus := domain.User{ID: uuid.New()}
	fctx, fcancel := context.WithTimeout(ctx, 15*time.Second)
	defer fcancel()
	if _, err := staff.SetRolePermissions(fctx, raceRoleID, []domain.Permission{domain.PermStudent}, bogus); err == nil {
		t.Fatal("bogus-actor SetRolePermissions must fail the audit FK")
	}
	afterRole, err := db.Admin().RoleByID(ctx, raceRoleID)
	if err != nil {
		t.Fatalf("re-read race role: %v", err)
	}
	if !sameSet(afterRole.Permissions, finalRole.Permissions) {
		t.Fatalf("forced audit failure changed the role: %v -> %v", finalRole.Permissions, afterRole.Permissions)
	}
	if n := auditCount(); n != 2 {
		t.Fatalf("forced audit failure wrote history: audits = %d, want 2", n)
	}

	// S14: two concurrent deletes of two admin roles -- exactly one wins.
	// Strip 'administrator' from every pre-existing role first (the seeded
	// Administrator would otherwise be a third admin and neither fresh
	// role would be last), restoring them on cleanup.
	type savedPerms struct {
		id    int64
		perms []string
	}
	var saved []savedPerms
	rows, err := pool.Query(ctx, `select id, permissions from roles where 'administrator' = any(permissions)`)
	if err != nil {
		t.Fatalf("list admin roles: %v", err)
	}
	for rows.Next() {
		var s savedPerms
		if err := rows.Scan(&s.id, &s.perms); err != nil {
			rows.Close()
			t.Fatalf("scan admin role: %v", err)
		}
		saved = append(saved, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("list admin roles: %v", err)
	}
	t.Cleanup(func() {
		for _, s := range saved {
			_, _ = pool.Exec(context.Background(), `update roles set permissions = $2 where id = $1`, s.id, s.perms)
		}
	})
	for _, s := range saved {
		if _, err := pool.Exec(ctx, `update roles set permissions = array_remove(permissions, 'administrator') where id = $1`, s.id); err != nil {
			t.Fatalf("strip administrator from role %d: %v", s.id, err)
		}
	}
	var adminIDs []int64
	for _, name := range []string{"S14 admin A " + tag, "S14 admin B " + tag} {
		var id int64
		if err := pool.QueryRow(ctx, `insert into roles (name, permissions) values ($1, ARRAY['administrator','home']::text[]) returning id`, name).Scan(&id); err != nil {
			t.Fatalf("seed admin role %s: %v", name, err)
		}
		adminIDs = append(adminIDs, id)
	}
	delStart := make(chan struct{})
	delCh := make(chan error, len(adminIDs))
	var dwg sync.WaitGroup
	for _, id := range adminIDs {
		dwg.Add(1)
		go func(id int64) {
			defer dwg.Done()
			<-delStart
			cctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			delCh <- staff.DeleteRole(cctx, id, actor)
		}(id)
	}
	close(delStart)
	dwg.Wait()
	close(delCh)
	successes, conflicts := 0, 0
	var delErrs []error
	for err := range delCh {
		delErrs = append(delErrs, err)
		if err == nil {
			successes++
		} else if errs.As(err).Code == errs.CodeConflict {
			conflicts++
		}
	}
	if successes != 1 || conflicts != 1 {
		t.Fatalf("concurrent admin deletes: successes=%d conflicts=%d errs=%v, want exactly one success and one Conflict", successes, conflicts, delErrs)
	}
	remains := 0
	for _, id := range adminIDs {
		if _, err := db.Admin().RoleByID(ctx, id); err == nil {
			remains++
		} else if !store.IsNotFound(err) {
			t.Fatalf("check deleted admin role %d: %v", id, err)
		}
	}
	if remains != 1 {
		t.Fatalf("admin roles remaining = %d, want exactly 1 (the winner's counterpart is the last admin)", remains)
	}
}
