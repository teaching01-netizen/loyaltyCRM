package service_test

import (
	"context"
	"fmt"
	"net/url"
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

// Migration bundle roundtrip against a real database (doc 09 test matrix):
// export today's rows -> stage -> diff -> apply is idempotent, and a row
// edited here after the watermark is a conflict Apply must not overwrite.
// Needs TEST_DATABASE_URL like the parity suite.

type migFixture struct {
	studentID  uuid.UUID
	campaignID int64
	actorID    uuid.UUID
}

func migSeed(t *testing.T, pool *pgxpool.Pool) migFixture {
	t.Helper()
	ctx := context.Background()
	tag := uuid.NewString()[:8]
	var studentID uuid.UUID
	for attempt := 0; attempt < 10; attempt++ {
		wcode := fmt.Sprintf("W%06d", uuid.New().ID()%1000000)
		ph0812 := service.TestPhoneCrypto().Hash("0812345678")
		pe0812, _ := service.TestPhoneCrypto().Encrypt("0812345678")
		err := pool.QueryRow(ctx, `
			insert into students (wcode, first_name_en, last_name_en, phone_hash, phone_enc)
			values ($1, 'Mig', 'Test', $2, $3) returning id`, wcode, ph0812, pe0812).Scan(&studentID)
		if err == nil {
			break
		}
		if attempt == 9 {
			t.Fatalf("student seed: %v", err)
		}
	}
	var campID int64
	if err := pool.QueryRow(ctx, `
		insert into campaigns (code, name, kind, points) values ($1, 'Mig bundle camp', 'normal', 25)
		returning id`, "MIG"+tag).Scan(&campID); err != nil {
		t.Fatalf("campaign seed: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		insert into points_ledger (student_id, points, origin, campaign_id, description, campaign_limit)
		values ($1, 25, 'campaign', $2, 'mig seed', null)`, studentID, campID); err != nil {
		t.Fatalf("ledger seed: %v", err)
	}
	if _, err := pool.Exec(ctx, `update point_balances set balance = 25 where student_id = $1`, studentID); err != nil {
		t.Fatalf("balance seed: %v", err)
	}
	var actorID uuid.UUID
	if err := pool.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id)
		select $1, 'Mig Actor', 'x', r.id from roles r where r.name = 'Administrator'
		returning id`, "mig-"+tag+"@test.local").Scan(&actorID); err != nil {
		t.Fatalf("actor seed: %v", err)
	}
	return migFixture{studentID: studentID, campaignID: campID, actorID: actorID}
}

// openIsolatedMigDB creates a throwaway database on the same server as
// TEST_DATABASE_URL, migrates it to head, and drops it at cleanup. The
// bundle roundtrip exports "today's" rows from the whole database, so on
// the shared test database it races every other package's inserts (and
// inherits their rows): ledger apply then fails under full-suite load
// while passing alone. Isolation makes the export window exactly the
// rows this test seeds.
func openIsolatedMigDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	admin := testdb.Open(t) // skips when TEST_DATABASE_URL is unset
	ctx := context.Background()
	raw := os.Getenv("TEST_DATABASE_URL")
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		t.Skipf("TEST_DATABASE_URL must be a URL for the isolated migration test: %v", err)
	}
	name := "migbundle_" + uuid.NewString()[:8]
	if _, err := admin.Exec(ctx, "create database "+name); err != nil {
		t.Fatalf("create isolated database: %v", err)
	}
	fresh := *u
	fresh.Path = "/" + name
	dsn := fresh.String()
	cleanup := func() {
		_, _ = admin.Exec(ctx, "drop database if exists "+name+" with (force)")
	}
	if err := store.RunMigrationsUp(ctx, dsn); err != nil {
		cleanup()
		t.Fatalf("migrate isolated database: %v", err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		cleanup()
		t.Fatalf("open isolated database: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		cleanup()
	})
	return pool
}

func TestMigrationBundleRoundtripAndConflict(t *testing.T) {
	pool := openIsolatedMigDB(t)
	ctx := context.Background()
	fx := migSeed(t, pool)

	db := store.New(pool)
	loc, _ := time.LoadLocation("Asia/Bangkok")
	mig := legacy.New(db, service.MigrationConfig{Bangkok: loc}, nil, service.TestPhoneCrypto())
	actor := domain.User{ID: fx.actorID}

	nowBKK := time.Now().In(loc)
	from := time.Date(nowBKK.Year(), nowBKK.Month(), nowBKK.Day(), 0, 0, 0, 0, loc).UTC()
	to := from.AddDate(0, 0, 1)

	zipBytes, _, err := mig.ExportBundle(ctx, from, to, from.Format("2006-01-02"), to.Format("2006-01-02"), actor)
	if err != nil {
		t.Fatalf("export: %v", err)
	}

	// Stage + diff against the same DB: everything already exists.
	report, err := mig.StageBundle(ctx, zipBytes, actor)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	var students, ledger *service.EntityDiffView
	for i := range report.Entities {
		switch report.Entities[i].Entity {
		case "students":
			students = &report.Entities[i]
		case "ledger":
			ledger = &report.Entities[i]
		}
	}
	if students == nil || students.Total < 1 {
		t.Fatalf("students diff = %+v, want the seeded student in today's range", students)
	}
	if ledger == nil || ledger.Total < 1 || ledger.New != 0 {
		t.Fatalf("ledger diff = %+v, want total>=1 new=0 (already applied)", ledger)
	}
	uploadID, err := uuid.Parse(report.UploadID)
	if err != nil {
		t.Fatal(err)
	}
	res, err := mig.ApplyBundle(ctx, uploadID, actor)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if res.BatchID == 0 || len(res.Failures) > 0 {
		t.Fatalf("apply result = %+v, want batch with no failures", res)
	}
	var balance int
	if err := pool.QueryRow(ctx, `select balance from point_balances where student_id = $1`, fx.studentID).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if balance != 25 {
		t.Fatalf("balance after re-apply = %d, want 25 (idempotent, no double count)", balance)
	}

	// Conflict: watermark in the past, then edit the student here.
	if err := db.SetWatermark(ctx, time.Now().Add(-time.Hour), "test"); err != nil {
		t.Fatal(err)
	}
	conflictHash := service.TestPhoneCrypto().Hash("0899999999")
	conflictEnc, _ := service.TestPhoneCrypto().Encrypt("0899999999")
	if _, err := pool.Exec(ctx, `update students set phone_hash = $2, phone_enc = $3, updated_at = now() where id = $1`, fx.studentID, conflictHash, conflictEnc); err != nil {
		t.Fatal(err)
	}
	report2, err := mig.StageBundle(ctx, zipBytes, actor)
	if err != nil {
		t.Fatalf("stage2: %v", err)
	}
	var conflictCount int64
	for _, e := range report2.Entities {
		if e.Entity == "students" {
			conflictCount = e.Conflict
		}
	}
	if conflictCount < 1 {
		t.Fatalf("students conflict = %d, want >=1 (edited after watermark): %+v", conflictCount, report2.Entities)
	}
	upload2, _ := uuid.Parse(report2.UploadID)
	if _, err := mig.ApplyBundle(ctx, upload2, actor); err != nil {
		t.Fatalf("apply2: %v", err)
	}
	var phoneHash string
	if err := pool.QueryRow(ctx, `select phone_hash from students where id = $1`, fx.studentID).Scan(&phoneHash); err != nil {
		t.Fatal(err)
	}
	if phoneHash != service.TestPhoneCrypto().Hash("0899999999") {
		t.Fatalf("phone hash after conflict apply = %q, want the local edit preserved (INV-1)", phoneHash)
	}
}
