package service_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/legacy"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// Full-scale bundle transfer (doc 09 FR-2/FR-3 acceptance): export every
// row from a populated source DB and apply the bundle into a fresh DB.
// Guarded by MIG09_SRC_URL (source) + TEST_DATABASE_URL (fresh target) so
// the normal suite never touches two databases. Manual run:
//
//	MIG09_SRC_URL=postgres://.../src TEST_DATABASE_URL=postgres://.../fresh \
//	  go test ./internal/service -run TestMigrationBundleFullTransfer -v -timeout 10m

func migActor(t *testing.T, pool *pgxpool.Pool, email string) domain.User {
	t.Helper()
	var id uuid.UUID
	var roleID int64
	var perms []string
	err := pool.QueryRow(context.Background(), `
		select u.id, r.id, r.permissions from users u join roles r on r.id = u.role_id
		where u.email = $1`, email).Scan(&id, &roleID, &perms)
	if err == nil {
		return domain.User{ID: id, Email: email, IsActive: true, Role: domain.Role{ID: roleID, Permissions: toPerms(perms)}}
	}
	if err := pool.QueryRow(context.Background(), `
		insert into users (email, full_name, password_hash, role_id)
		select $1, 'Mig E2E', 'x', r.id from roles r where r.name = 'Administrator' returning id, role_id`,
		email).Scan(&id, &roleID); err != nil {
		t.Fatalf("actor: %v", err)
	}
	return domain.User{ID: id, Email: email, IsActive: true, Role: domain.Role{ID: roleID, Permissions: domain.AllPermissions}}
}

func toPerms(in []string) []domain.Permission {
	out := make([]domain.Permission, len(in))
	for i, p := range in {
		out[i] = domain.Permission(p)
	}
	return out
}

func TestMigrationBundleFullTransfer(t *testing.T) {
	srcDSN := os.Getenv("MIG09_SRC_URL")
	dstDSN := os.Getenv("TEST_DATABASE_URL")
	if srcDSN == "" || dstDSN == "" {
		t.Skip("MIG09_SRC_URL and TEST_DATABASE_URL must both be set")
	}
	ctx := context.Background()
	srcPool, err := pgxpool.New(ctx, srcDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer srcPool.Close()
	dstPool := testdb.Open(t) // TEST_DATABASE_URL presence already checked above (with MIG09_SRC_URL)

	srcDB := store.New(srcPool)
	dstDB := store.New(dstPool)
	loc, _ := time.LoadLocation("Asia/Bangkok")
	srcSvc := legacy.New(srcDB, service.MigrationConfig{Bangkok: loc}, nil, service.TestPhoneCrypto())
	dstSvc := legacy.New(dstDB, service.MigrationConfig{Bangkok: loc}, nil, service.TestPhoneCrypto())
	srcActor := migActor(t, srcPool, "mig-e2e-src@test.local")
	dstActor := migActor(t, dstPool, "mig-e2e-dst@test.local")

	from := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	zipBytes, _, err := srcSvc.ExportBundle(ctx, from, to, "2000-01-01", "2099-12-31", srcActor)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	t.Logf("bundle bytes: %d", len(zipBytes))

	report, err := dstSvc.StageBundle(ctx, zipBytes, dstActor)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	for _, e := range report.Entities {
		t.Logf("diff %-18s total=%d new=%d changed=%d conflict=%d quar=%d", e.Entity, e.Total, e.New, e.Changed, e.Conflict, e.Quarantined)
	}
	uploadID, err := uuid.Parse(report.UploadID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := dstSvc.ApplyBundle(ctx, uploadID, dstActor)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	for _, e := range res.Entities {
		t.Logf("apply %-18s applied=%d failed=%v", e.Entity, e.Applied, e.Failed)
	}
	if len(res.Failures) > 0 {
		t.Fatalf("apply failures: %v", res.Failures)
	}

	tables := []string{"roles", "users", "campaigns", "students", "courses", "course_campaigns", "enrollments", "rewards", "redemptions", "attendance_sessions", "checkins", "points_ledger"}
	for _, tbl := range tables {
		var a, b int
		if err := srcPool.QueryRow(ctx, "select count(*) from "+tbl).Scan(&a); err != nil {
			t.Fatal(err)
		}
		if err := dstPool.QueryRow(ctx, "select count(*) from "+tbl).Scan(&b); err != nil {
			t.Fatal(err)
		}
		if tbl == "users" {
			// The target's own actor account is not in the bundle.
			if b != a+1 {
				t.Errorf("users: src=%d dst=%d, want dst=src+1 (target-local actor)", a, b)
			}
			continue
		}
		if a != b {
			t.Errorf("table %s: src=%d dst=%d", tbl, a, b)
		}
	}
	var srcSum, dstSum int64
	if err := srcPool.QueryRow(ctx, `select coalesce(sum(points),0) from points_ledger`).Scan(&srcSum); err != nil {
		t.Fatal(err)
	}
	if err := dstPool.QueryRow(ctx, `select coalesce(sum(points),0) from points_ledger`).Scan(&dstSum); err != nil {
		t.Fatal(err)
	}
	if srcSum != dstSum {
		t.Errorf("ledger sums: src=%d dst=%d", srcSum, dstSum)
	}
	var srcBal, dstBal int64
	if err := srcPool.QueryRow(ctx, `select coalesce(sum(balance),0) from point_balances`).Scan(&srcBal); err != nil {
		t.Fatal(err)
	}
	if err := dstPool.QueryRow(ctx, `select coalesce(sum(balance),0) from point_balances`).Scan(&dstBal); err != nil {
		t.Fatal(err)
	}
	if srcBal != dstBal {
		t.Errorf("balance sums: src=%d dst=%d", srcBal, dstBal)
	}
}
