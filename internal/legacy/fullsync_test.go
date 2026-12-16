package legacy

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

const (
	fsStaffGUID = "11111111-1111-4111-8111-111111111111"
	fsStuGUID   = "22222222-2222-4222-8222-222222222222"
)

func fsInput(name, value string, checked bool) string {
	c := ""
	if checked {
		c = " checked"
	}
	return fmt.Sprintf(`<input type="text" name="%s" value="%s"%s>`, name, value, c)
}

func fixtureDetailHTML(path string) string {
	switch {
	case strings.HasPrefix(path, "/admin/UserGroup/Edit/"):
		return "<html><body><form>" +
			fsInput("STUDENT_ID", "W240001", false) +
			fsInput("FIRST_NAME_EN", "Araya", false) +
			fsInput("LAST_NAME_EN", "Example", false) +
			fsInput("SCHOOL_NAME", "X School", false) +
			fsInput("PHONE", "081-234-5678", false) +
			fsInput("CREATE_DATE", "01/01/2026", false) +
			"</form></body></html>"
	case strings.HasPrefix(path, "/admin/Administrator/Edit/"):
		return "<html><body><form>" +
			fsInput("FULL_NAME", "Admin Name", false) +
			fsInput("IS_ACTIVE", "true", true) +
			"</form></body></html>"
	case strings.HasPrefix(path, "/admin/RolePermission/Edit/"):
		return `<html><body><form>` +
			`<input type="checkbox" name="ListPermission" value="1" checked><span>permission one</span>` +
			`<input type="checkbox" name="ListPermission" value="10" checked><span>permission ten</span>` +
			`</form></body></html>`
	case strings.HasPrefix(path, "/admin/Reward/Edit/"):
		return "<html><body><form>" +
			fsInput("REWARD_NAME", "Sticker", false) +
			fsInput("POINT_REDEEM", "20", false) +
			"</form></body></html>"
	case strings.HasPrefix(path, "/admin/Campaign/Edit/"):
		return "<html><body><form>" +
			fsInput("POINT", "50", false) +
			fsInput("IS_ACTIVE", "true", true) +
			fsInput("CAMPAIGN_CODE", "C1", false) +
			fsInput("CAMPAIGN_NAME", "Join Bonus", false) +
			fsInput("CREATE_DATE", "01/01/2021", false) +
			fsInput("CREATE_BY", fsStaffGUID, false) +
			"</form></body></html>"
	case strings.HasPrefix(path, "/admin/Course/Edit/"):
		return "<html><body><form>" +
			fsInput("COURSE_NAME", "Math", false) +
			fsInput("IS_DELETE", "false", false) +
			fsInput("STATUS", "1", true) +
			fsInput("CREATE_DATE", "01/01/2026", false) +
			`<script>$("#TEACHER_ID").data('select2').trigger('select', { data: { "id": '` + fsStaffGUID + `' } });` +
			`var enroll = []; var Attend = []; var other = [];</script>` +
			"</form></body></html>"
	}
	return "<html><body><form></form></body></html>"
}

func seedFixtureLegacy(t *testing.T, f *fakeLegacySite) {
	t.Helper()
	f.detailHTML = fixtureDetailHTML
	f.movementsXLSX = fixtureMovementsXLSX(t)
	f.listRows["/admin/api/UserGroupSearch"] = []map[string]any{{"StudentGuid": fsStuGUID, "StudentID": "W240001", "IsActive": true, "School": "X School", "MobilePhone": "0812345678", "ExpireDate": ""}}
	f.listRows["/admin/api/AdminSearch"] = []map[string]any{{"ADMIN_ID": fsStaffGUID, "EMAIL": "Admin@Test.local", "ROLE_NAME": "Administrator", "CREATE_DATE": "01/01/2021", "UPDATE_DATE": "01/01/2021", "CREATE_BY": "", "UPDATE_BY": ""}}
	f.listRows["/admin/api/PermisisonSearch"] = []map[string]any{{"ID": 1, "ROLE_NAME": "Administrator", "CREATE_DATE": "01/01/2021", "UPDATE_DATE": "01/01/2021", "CREATE_BY": "", "UPDATE_BY": ""}}
	f.listRows["/admin/api/RewardSearch"] = []map[string]any{{"RewardID": 7, "RewardName": "Sticker", "PointRedeem": 20, "StartDate": "01/01/2026", "EndDate": "31/12/2026", "Status": "Active", "Ordering": 1}}
	f.listRows["/admin/api/SearchCampaignIndex"] = []map[string]any{{"ID": 5, "Name": "Join Bonus", "Type": 3, "Point": 50, "Limit": nil, "Active": true, "Code": "C1", "CREATE_DATE": "01/01/2021", "UPDATE_DATE": "01/01/2021"}}
	f.listRows["/admin/api/SearchCourseIndex"] = []map[string]any{{"ID": 9, "Name": "Math", "StatusInt": 1, "Start": "01/01/2026", "End": "31/12/2026"}}
	f.listRows["/admin/api/SearchSummaryPoint"] = []map[string]any{{"UserID": fsStuGUID, "StudentID": "W240001", "CurrentPoint": 50}}
	f.listRows["/admin/api/RewardRedemption"] = []map[string]any{{"RedemptionID": 11, "UserID": fsStuGUID, "RewardID": 7, "RedemptionPoint": 20, "Status": 1, "RedemptionDate": "05/01/2026 10:00:00", "Reason": ""}}
	f.listRows["/admin/api/ClassAttendanceSearch"] = []map[string]any{}
	f.postRows["/admin/api/SearchEnrollment"] = []map[string]any{{"Name": "W240001 - Araya Example", "AdminName": "Admin Name", "Date": "01/01/2026"}}
}

// migSeed/migFixture copied verbatim from service migration_integration_test.go
// (same package-local helper; the legacy move split the two test files
// across packages).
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

func pollJob(t *testing.T, m *Legacy, jobID int64, timeout time.Duration) service.SyncJobView {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		job, err := m.GetSyncJob(context.Background(), jobID)
		if err != nil {
			t.Fatalf("get job %d: %v", jobID, err)
		}
		if job.Status != "running" {
			return job
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("job %d still running after %s", jobID, timeout)
	return service.SyncJobView{}
}

// NOTE: testdb.Open is not adopted here: this test derives scratch-DB
// DSNs from TEST_DATABASE_URL (admin/live/target), which a pool-only
// helper cannot supply. Skip semantics are preserved manually below.
// Doc 10 appendix A integration: fake legacy -> full rebuild into a fresh
// target DB (counts, gates, temp-password login), live DB untouched,
// second run refused by the fresh-target check, same-DB refused at start.
func TestFullSyncRebuildIntegration(t *testing.T) {
	testDSN := os.Getenv("TEST_DATABASE_URL")
	if testDSN == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	adminCfg, err := pgxpool.ParseConfig(testDSN)
	if err != nil {
		t.Fatal(err)
	}
	adminCfg.ConnConfig.Database = "postgres"
	adminPool, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		t.Fatal(err)
	}
	defer adminPool.Close()
	suffix := uuid.NewString()[:8]
	liveName := "checkin_fs_live_" + suffix
	targetName := "checkin_fs_tgt_" + suffix
	for _, name := range []string{liveName, targetName} {
		if _, err := adminPool.Exec(ctx, "create database "+name); err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
	}
	defer func() {
		for _, name := range []string{liveName, targetName} {
			_, _ = adminPool.Exec(ctx, "select pg_terminate_backend(pid) from pg_stat_activity where datname = $1", name)
			_, _ = adminPool.Exec(ctx, "drop database if exists "+name)
		}
	}()
	dsnFor := func(name string) string {
		u, err := url.Parse(testDSN)
		if err != nil {
			t.Fatal(err)
		}
		u.Path = "/" + name
		return u.String()
	}
	liveDSN, targetDSN := dsnFor(liveName), dsnFor(targetName)
	if err := store.RunMigrationsUp(ctx, liveDSN); err != nil {
		t.Fatalf("migrate live: %v", err)
	}
	livePool, err := pgxpool.New(ctx, liveDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer livePool.Close()
	fx := migSeed(t, livePool)

	f := newFakeLegacySite(t)
	seedFixtureLegacy(t, f)
	loc, _ := time.LoadLocation("Asia/Bangkok")
	cfg := f.cfg()
	cfg.DataDir = t.TempDir()
	cfg.Bangkok = loc
	cfg.FullSyncTargetDatabaseURL = targetDSN
	mig := New(store.New(livePool), cfg, nil, service.TestPhoneCrypto())

	var liveStudentsBefore int
	if err := livePool.QueryRow(ctx, "select count(*) from students").Scan(&liveStudentsBefore); err != nil {
		t.Fatal(err)
	}

	jobID, err := mig.StartFullSync(ctx, fx.actorID)
	if err != nil {
		t.Fatalf("start full sync: %v", err)
	}
	job := pollJob(t, mig, jobID, 120*time.Second)
	if job.Status != "completed" {
		t.Fatalf("fullsync job status=%s stage=%s err=%s, want completed", job.Status, job.Stage, job.Error)
	}
	if job.Report == nil || !strings.Contains(job.Report.Summary, targetName) {
		t.Fatalf("report summary = %+v, want target db name %s", job.Report, targetName)
	}
	// Credentials path is the summary's last token.
	parts := strings.Fields(job.Report.Summary)
	credsPath := parts[len(parts)-1]
	pwBytes, err := os.ReadFile(credsPath)
	if err != nil {
		t.Fatalf("credentials file: %v", err)
	}
	if info, serr := os.Stat(credsPath); serr != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("credentials file mode = %v err=%v, want 0600", info, serr)
	}
	lines := strings.Split(strings.TrimSpace(string(pwBytes)), "\n")
	if len(lines) < 2 {
		t.Fatalf("credentials file lines = %d, want header + staff row:\n%s", len(lines), pwBytes)
	}
	credParts := strings.Split(lines[1], "\t")
	if len(credParts) != 3 {
		t.Fatalf("cred line = %q, want email<TAB>password<TAB>id", lines[1])
	}

	targetPool, err := pgxpool.New(ctx, targetDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer targetPool.Close()
	counts := map[string]int{}
	for _, tbl := range []string{"students", "users", "courses", "rewards", "points_ledger", "enrollments"} {
		var n int
		if err := targetPool.QueryRow(ctx, "select count(*) from "+tbl).Scan(&n); err != nil {
			t.Fatalf("target count %s: %v", tbl, err)
		}
		counts[tbl] = n
	}
	if counts["students"] != 1 || counts["users"] != 1 || counts["courses"] != 1 || counts["points_ledger"] != 1 {
		t.Fatalf("target counts = %v, want 1 student/user/course/ledger row from the fixture", counts)
	}
	// Temp-password login works against the rebuilt DB.
	auth := service.NewAuth(store.NewUsers(targetPool), store.New(targetPool), time.Hour, 24*time.Hour)
	sess, err := auth.SignIn(ctx, credParts[0], credParts[1], "127.0.0.1", "fullsync-test")
	if err != nil {
		t.Fatalf("temp password login on rebuilt DB: %v", err)
	}
	if sess.User.Email != strings.ToLower(credParts[0]) {
		t.Fatalf("login email = %s, want %s", sess.User.Email, credParts[0])
	}
	// Live DB untouched (INV-R1).
	var liveStudentsAfter int
	if err := livePool.QueryRow(ctx, "select count(*) from students").Scan(&liveStudentsAfter); err != nil {
		t.Fatal(err)
	}
	if liveStudentsAfter != liveStudentsBefore {
		t.Fatalf("live students changed %d -> %d during full sync", liveStudentsBefore, liveStudentsAfter)
	}
	if !job.ApplyReady {
		t.Fatal("missing full sync preview")
	}
	receipt, err := mig.ApplySync(ctx, jobID, fx.actorID)
	if err != nil {
		t.Fatal(err)
	}
	if len(receipt.Entities) != 7 {
		t.Fatal(receipt)
	}
	var count int
	if err := livePool.QueryRow(ctx, "select count(*) from students where wcode='W240001'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("full apply: %v students=%d receipt=%v", err, count, receipt)
	}
	if _, err := mig.ApplySync(ctx, jobID, fx.actorID); err != nil {
		t.Fatal(err)
	}
	if _, err = livePool.Exec(ctx, "update students set first_name_en='Local' where wcode='W240001'"); err != nil {
		t.Fatal(err)
	}
	// Force real source changes for both a locally edited and an untouched record.
	if _, err = livePool.Exec(ctx, "update sync_origin set source_hash='previous'"); err != nil {
		t.Fatal(err)
	}
	in := service.ScheduleInput{Mode: "safe", Minutes: 5}
	if err = mig.SaveSchedule(ctx, in, fx.actorID); err != nil {
		t.Fatal(err)
	}
	if err = mig.SaveSchedule(ctx, in, fx.actorID); err == nil {
		t.Fatal("accepted stale settings")
	}
	if _, err = livePool.Exec(ctx, "update sync_schedule set next_run=now()"); err != nil {
		t.Fatal(err)
	}
	if err = mig.tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err = mig.tick(ctx); err != nil {
		t.Fatal(err)
	}
	schedule, err := mig.Schedule(ctx)
	if err != nil || schedule.LastJob == nil {
		t.Fatalf("schedule: %v %+v", err, schedule)
	}
	scheduled := pollJob(t, mig, *schedule.LastJob, 20*time.Second)
	for until := time.Now().Add(5 * time.Second); scheduled.AppliedAt == nil && time.Now().Before(until); {
		time.Sleep(50 * time.Millisecond)
		scheduled, err = mig.GetSyncJob(ctx, *schedule.LastJob)
		if err != nil {
			t.Fatal(err)
		}
	}
	if scheduled.AppliedAt == nil {
		t.Fatalf("auto apply failed %+v", scheduled)
	}
	var name string
	if err = livePool.QueryRow(ctx, "select first_name_en from students where wcode='W240001'").Scan(&name); err != nil || name != "Local" {
		t.Fatalf("local name: %q %v", name, err)
	}
	var synced bool
	if err = livePool.QueryRow(ctx, "select source_hash<>'previous' from sync_origin where entity='campaigns' and source_id='5'").Scan(&synced); err != nil || !synced {
		t.Fatalf("untouched campaign was not synced: %v", err)
	}
	// Simulate an older completed rebuild with only the audit manifest.
	if _, err = livePool.Exec(ctx, "update sync_jobs set manifest_hash=null,staged_id=null where id=$1", jobID); err != nil {
		t.Fatal(err)
	}
	if _, err = livePool.Exec(ctx, "insert into courses(id,name,starts_on,ends_on) values(9,'Local Math','2026-01-01','2026-12-31') on conflict(id) do update set name='Local Math'"); err != nil {
		t.Fatal(err)
	}
	// Review is read-only, approval is bound to the target snapshot.
	review, err := mig.FullMerge(ctx, jobID, fx.actorID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(review.Courses) != 1 || review.Courses[0].Live != "Local Math" || review.Courses[0].Rebuilt != "Math" {
		t.Fatal(review.Courses)
	}
	if _, err = mig.FullMerge(ctx, jobID, fx.actorID, review.Digest, nil); err == nil {
		t.Fatal("accepted unconfirmed match")
	}
	if _, err = mig.FullMerge(ctx, jobID, fx.actorID, review.Digest, []string{"10"}); err == nil {
		t.Fatal("accepted wrong match")
	}
	if review.Applied || review.Counts["points_ledger"] != 1 || review.Counts["users"] != 1 || review.Counts["rewards"] != 1 || review.Counts["redemptions"] != 1 {
		t.Fatalf("review %+v", review)
	}
	if _, err = mig.FullMerge(ctx, jobID, fx.actorID, "wrong", nil); err == nil {
		t.Fatal("accepted stale confirmation")
	}
	if err = livePool.QueryRow(ctx, "select count(*) from users where id=$1", fsStaffGUID).Scan(&count); err != nil || count != 0 {
		t.Fatal("review wrote staff")
	}
	if _, err = targetPool.Exec(ctx, "update rewards set name='Changed' where id=7"); err != nil {
		t.Fatal(err)
	}
	if _, err = mig.FullMerge(ctx, jobID, fx.actorID, review.Digest, []string{"9"}); err == nil {
		t.Fatal("accepted changed snapshot")
	}
	if _, err = targetPool.Exec(ctx, "update rewards set name='Sticker' where id=7"); err != nil {
		t.Fatal(err)
	}
	// Fail after staff and rewards were inserted. Neither may survive.
	if _, err = livePool.Exec(ctx, "alter table redemptions add constraint test_refuse check (id<>11)"); err != nil {
		t.Fatal(err)
	}
	if _, err = mig.FullMerge(ctx, jobID, fx.actorID, review.Digest, []string{"9"}); err == nil {
		t.Fatal("expected redemption error")
	}
	if err = livePool.QueryRow(ctx, "select count(*) from users where id=$1", fsStaffGUID).Scan(&count); err != nil || count != 0 {
		t.Fatal("partial import survived rollback")
	}
	if _, err = livePool.Exec(ctx, "alter table redemptions drop constraint test_refuse"); err != nil {
		t.Fatal(err)
	}
	applied, err := mig.FullMerge(ctx, jobID, fx.actorID, review.Digest, []string{"9"})
	if err != nil || !applied.Applied {
		t.Fatalf("full apply: %v %+v", err, applied)
	}
	if _, err = mig.FullMerge(ctx, jobID, fx.actorID, review.Digest, []string{"9"}); err != nil {
		t.Fatal(err)
	}
	if err = livePool.QueryRow(ctx, `select count(*) from points_ledger p join point_balances b using(student_id)
 where p.student_id=$1 and p.points=b.balance`, fsStuGUID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("ledger/balance %d %v", count, err)
	}
	if err = livePool.QueryRow(ctx, "select count(*) from users where id=$1 and not is_active and must_change_password and password_hash='!'", fsStaffGUID).Scan(&count); err != nil || count != 1 {
		t.Fatal("unsafe staff import", err)
	}
	// Populated rebuild targets remain protected.
	jobID2, err := mig.StartFullSync(ctx, fx.actorID)
	if err != nil {
		t.Fatalf("second start: %v", err)
	}
	job2 := pollJob(t, mig, jobID2, 120*time.Second)
	if job2.Status != "failed" {
		t.Fatalf("second job status=%s, want failed (populated target refused)", job2.Status)
	}
	if !strings.Contains(job2.Error, "not empty") {
		t.Fatalf("second job error = %q, want fresh-target refusal", job2.Error)
	}
	var targetStudents int
	if err := targetPool.QueryRow(ctx, "select count(*) from students").Scan(&targetStudents); err != nil {
		t.Fatal(err)
	}
	if targetStudents != 1 {
		t.Fatalf("target students after refused rebuild = %d, want untouched 1", targetStudents)
	}
	// Same-database target is refused before a job is created.
	cfgSame := cfg
	cfgSame.FullSyncTargetDatabaseURL = liveDSN
	migSame := New(store.New(livePool), cfgSame, nil, service.TestPhoneCrypto())
	if _, err := migSame.StartFullSync(ctx, fx.actorID); err == nil || !strings.Contains(err.Error(), "different database") {
		t.Fatalf("same-db start err = %v, want different-database refusal", err)
	}
	t.Logf("fullsync ok summary=%s", job.Report.Summary)
}
