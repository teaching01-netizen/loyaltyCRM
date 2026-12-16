package service

// Phase-1 reproductions for the production audit (2026-12-10). Each test
// asserts the invariant production needs, so it FAILS against the audited
// code and must pass once the corresponding fix lands. They are not
// regression tests for current behaviour; do not "fix" them to match the
// bug. Assumptions recorded where the audit left a decision open:
//   - staff sessions: 12h idle + 7d absolute, as the code comments promise;
//   - student limiter: distinct students behind one school IP must not be
//     locked out by the shared-IP bucket.

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
	"github.com/warwick/checkin/internal/xlsx"
)

// F1: Deliver (staff) races student Refund. Deliver pre-checks status on
// the pool outside its transaction and SetRedemptionStatus updates
// unconditionally, so a refund that commits in between is overwritten:
// the redemption is reported delivered AND the student keeps the refunded
// points. Deterministic interleaving: a test transaction holds the
// redemption row lock so both actors pass their status reads (awaiting)
// and queue their writes; releasing the lock lets them commit in queue
// order -- the exact production interleaving, on demand.
func TestReproRedemptionDeliverVsRefundRace(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	db := store.New(pool)
	ledger := testLedger(db, nil)
	rewardsSvc := NewRewards(db, db.Rewards(), ledger)
	ctx := context.Background()

	fx := newRaceFixture(t, pool, nil)
	seedLedgerBalance(t, pool, fx.studentID, 100, fx.actor.ID)

	var rewardID int64
	if err := pool.QueryRow(ctx, `
		insert into rewards (name, points, starts_on, ends_on, is_active)
		values ('Repro race reward ' || $1, 60, current_date - 1, current_date + 30, true)
		returning id`, uuid.NewString()[:8]).Scan(&rewardID); err != nil {
		t.Fatalf("reward: %v", err)
	}
	spent, err := ledger.Spend(ctx, fx.studentID, rewardID)
	if err != nil || spent.RedemptionID == nil {
		t.Fatalf("spend: %v", err)
	}
	redemptionID := *spent.RedemptionID

	// Hold the redemption row so both writers block inside their update,
	// after their status reads.
	hold, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin hold: %v", err)
	}
	defer hold.Rollback(ctx)
	var heldStatus string
	if err := hold.QueryRow(ctx, `select status from redemptions where id = $1 for update`, redemptionID).Scan(&heldStatus); err != nil {
		t.Fatalf("hold lock: %v", err)
	}
	waitBlocked := func(want int) {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			var blocked int
			_ = pool.QueryRow(ctx, `
				select count(*) from pg_locks where not granted`).Scan(&blocked)
			if blocked >= want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		// Proceed anyway: the sleeps in the poll loop have given the
		// goroutines far longer than their few queries need.
	}

	// Refund queues first: it reads awaiting, then blocks on the held row.
	// Deliver then also reads awaiting and blocks behind it. On release the
	// refund commits (cancelled + refund entry) and only then does
	// Deliver's already-checked update run -- against a cancelled row the
	// transition guard does not protect. That is the production order in
	// which staff hand over a reward the student has already cancelled.
	refundCh := make(chan error, 1)
	go func() {
		_, err := ledger.Refund(ctx, fx.studentID, redemptionID)
		refundCh <- err
	}()
	waitBlocked(1)

	deliverCh := make(chan BulkResult, 1)
	go func() {
		res, _ := rewardsSvc.Deliver(ctx, []int64{redemptionID}, fx.actor, uuid.New())
		deliverCh <- res
	}()
	waitBlocked(2)

	if err := hold.Commit(ctx); err != nil {
		t.Fatalf("release hold: %v", err)
	}

	var res BulkResult
	select {
	case res = <-deliverCh:
	case <-time.After(5 * time.Second):
		t.Fatal("deliver did not finish after lock release (deadlock?)")
	}
	var refundErr error
	select {
	case refundErr = <-refundCh:
	case <-time.After(5 * time.Second):
		t.Fatal("refund did not finish after lock release (deadlock?)")
	}

	deliveredReported := false
	for _, id := range res.Done {
		if id == fmt.Sprint(redemptionID) {
			deliveredReported = true
		}
	}
	var refunds int
	if err := pool.QueryRow(ctx, `
		select count(*) from points_ledger
		where student_id = $1 and origin = 'redemption' and points > 0`,
		fx.studentID).Scan(&refunds); err != nil {
		t.Fatalf("refunds: %v", err)
	}
	var finalStatus string
	if err := pool.QueryRow(ctx, `select status from redemptions where id = $1`, redemptionID).Scan(&finalStatus); err != nil {
		t.Fatalf("status: %v", err)
	}
	t.Logf("deliveredReported=%v refunds=%d finalStatus=%q refundErr=%v deliver=%+v", deliveredReported, refunds, finalStatus, refundErr, res)
	if deliveredReported && refunds > 0 {
		t.Fatalf("invariant violated: redemption reported delivered to staff (final status %q, refundErr=%v) AND student refunded %d time(s): reward handed over and points kept", finalStatus, refundErr, refunds)
	}
}

// F2: enrol commits, then awards run in a separate loop. A crash between the
// two leaves the student enrolled but never awarded, and re-enrolling
// retries nothing (added=0 stops the award loop). This simulates the crash
// aftermath directly: enrollment row present, award never ran.
func TestReproEnrollRetryCompletesCrashedAward(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newParityFixture(t, pool)
	db := store.New(pool)
	admin := NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), testLedger(db, nil), TestPhoneCrypto())
	ctx := context.Background()

	if _, err := pool.Exec(ctx, `
		insert into enrollments (course_id, student_id, enrolled_by)
		values ($1, $2, $3)`, fx.courseID, fx.studentID, fx.actor.ID); err != nil {
		t.Fatalf("simulate crashed enrol: %v", err)
	}

	res, err := admin.Enroll(ctx, fx.courseID, []uuid.UUID{fx.studentID}, fx.actor)
	if err != nil {
		t.Fatalf("retry enrol: %v", err)
	}
	if got := ledgerBalance(t, pool, fx.studentID); res.Awarded != 1 || got != 25 {
		t.Fatalf("retry after crash between enrol-commit and award: awarded=%d balance=%d, want awarded=1 balance=25", res.Awarded, got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// F3: scan check-in autocommits, then the scan award runs separately. Fault
// injection: no balance row, so the award's LockBalance fails AFTER the
// check-in insert. Today the scan still reports success (AwardOutcome is
// log-only): the check-in stands, points are silently lost.
func TestReproScanAwardFailureIsNotSilentSuccess(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ctx := context.Background()

	var wcode string
	if err := pool.QueryRow(ctx, `select wcode from students where id = $1`, fx.studentID).Scan(&wcode); err != nil {
		t.Fatalf("wcode: %v", err)
	}
	if _, err := pool.Exec(ctx, `delete from point_balances where student_id = $1`, fx.studentID); err != nil {
		t.Fatalf("fault injection: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(),
			`insert into point_balances (student_id, balance) values ($1, 0) on conflict do nothing`, fx.studentID)
	})

	gen := qr.New([]byte("test-secret-test-secret-test-secret"), 45*time.Second)
	token := gen.Issue(fx.sessionID, 0, time.Now())
	attend := newRaceAttendance(pool)
	outcome, err := attend.CheckIn.ByToken(ctx, token, wcode, "10.0.0.1")

	var ledgerRows int
	if err := pool.QueryRow(ctx, `select count(*) from points_ledger where student_id = $1`, fx.studentID).Scan(&ledgerRows); err != nil {
		t.Fatalf("ledger count: %v", err)
	}
	if err == nil && ledgerRows == 0 {
		t.Fatalf("scan reported success (already=%v, awardOutcome=%q) but no award landed: points silently lost", outcome.Already, outcome.AwardOutcome)
	}
}

// F5: imports run row-by-row inside the request and only write the batch
// record at the end. Interrupting the request mid-import leaves committed
// students with no batch evidence. Invariant: if any row landed, a batch
// record must exist.
func TestReproInterruptedImportLeavesBatchRecord(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newParityFixture(t, pool)
	db := store.New(pool)
	ledger := testLedger(db, nil)
	imp := NewImporter(db, db.Students(), db.Imports(), NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), ledger, TestPhoneCrypto()), ledger)

	rows := [][]string{{"wcode", "first_name", "last_name"}}
	wcodes := make([]string, 0, 2000)
	for i := 0; i < 2000; i++ {
		wc := nextWCode(t, pool)
		wcodes = append(wcodes, wc)
		rows = append(rows, []string{wc, "Repro", "Import"})
	}
	data, err := xlsx.Write("Students", rows)
	if err != nil {
		t.Fatalf("write sheet: %v", err)
	}

	// Interrupt deterministically: run the import in the background and
	// cancel as soon as the first rows have landed, instead of racing a
	// fixed short deadline (flaky under -race / suite load, where parsing
	// and the first inserts alone can exceed a few hundred ms).
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = imp.ImportStudents(ctx, data, "repro-import.xlsx", fx.actor)
	}()
	created := 0
	deadline := time.Now().Add(30 * time.Second)
	for created == 0 {
		if err := pool.QueryRow(context.Background(),
			`select count(*) from students where wcode = any($1)`, wcodes).Scan(&created); err != nil {
			t.Fatalf("created count: %v", err)
		}
		if created > 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatal("repro precondition failed: import created no rows within 30s")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done

	if err := pool.QueryRow(context.Background(),
		`select count(*) from students where wcode = any($1)`, wcodes).Scan(&created); err != nil {
		t.Fatalf("created count: %v", err)
	}
	var batches int
	if err := pool.QueryRow(context.Background(),
		`select count(*) from import_batches where actor_id = $1 and filename = 'repro-import.xlsx'`,
		fx.actor.ID).Scan(&batches); err != nil {
		t.Fatalf("batch count: %v", err)
	}
	if batches == 0 {
		t.Fatalf("import created %d students but left no batch record (interrupted before finish)", created)
	}
}

// F6: the staff login limiter is one global bucket. An attacker burning it
// locks out every legitimate staff member, from any IP, with correct
// passwords.
func TestReproStaffLoginLimiterGlobalLockout(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	ctx := context.Background()
	users := store.NewUsers(pool)
	auth := NewAuth(users, store.New(pool), 12*time.Hour, 7*24*time.Hour)

	hash, err := HashPassword("repro-password-1")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	var roleID int64
	if err := pool.QueryRow(ctx, `select id from roles where name = 'Administrator'`).Scan(&roleID); err != nil {
		t.Fatalf("role: %v", err)
	}
	email := "repro-staff-" + uuid.NewString()[:8] + "@test.local"
	id, err := users.Create(ctx, email, "Repro Staff", hash, roleID, nil)
	if err != nil {
		t.Fatalf("create staff: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `delete from users where id = $1`, id)
	})

	for i := 0; i < 11; i++ {
		_, _ = auth.SignIn(ctx, "ghost@nowhere.test", "whatever-1", "203.0.113.7", "repro")
	}
	if _, err := auth.SignIn(ctx, email, "repro-password-1", "198.51.100.23", "repro"); err != nil {
		t.Fatalf("legitimate staff sign-in after attacker exhausted the global bucket: %v", err)
	}
}

// F7: staff session semantics. SignIn promises idle 12h / max 7d (see
// Authenticate), but expires_at is fixed at creation+12h and SessionByID
// filters on it, while TouchSession only moves last_seen_at. An active
// session seen 1 minute ago at age 13h must still authenticate.
func TestReproStaffSessionIdleSemantics(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	ctx := context.Background()
	users := store.NewUsers(pool)
	auth := NewAuth(users, store.New(pool), 12*time.Hour, 7*24*time.Hour)

	var roleID int64
	if err := pool.QueryRow(ctx, `select id from roles where name = 'Administrator'`).Scan(&roleID); err != nil {
		t.Fatalf("role: %v", err)
	}
	email := "repro-session-" + uuid.NewString()[:8] + "@test.local"
	id, err := users.Create(ctx, email, "Repro Session", "x", roleID, nil)
	if err != nil {
		t.Fatalf("create staff: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `delete from users where id = $1`, id)
	})

	token := "repro-session-token-" + uuid.NewString()
	if err := users.CreateSession(ctx, store.Session{
		ID: token, UserID: id, CSRFToken: "csrf-token",
		ExpiresAt: time.Now().Add(-time.Hour), IP: "203.0.113.9", UserAgent: "repro",
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		update auth_sessions
		set created_at = now() - interval '13 hours',
		    last_seen_at = now() - interval '1 minute'
		where id = $1`, store.HashToken(token)); err != nil {
		t.Fatalf("age session: %v", err)
	}

	if _, _, _, err := auth.Authenticate(ctx, token); err != nil {
		t.Fatalf("active staff session (seen 1m ago, age 13h < 7d cap) rejected: %v", err)
	}
}

// F9: thirty distinct students behind one school NAT IP, in the same
// instant, must all pass the limiter (bounded per student + globally).
// Today the shared IP key's burst of 10 locks the corridor out.
func TestReproStudentLimiterSharedIPLockout(t *testing.T) {
	clock := &testClock{at: time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)}
	lim := newLoginLimiter(clock.now)

	allowed := 0
	for i := 0; i < 30; i++ {
		if lim.Allow("ip:10.20.0.5", fmt.Sprintf("wcode:W%06d", 100000+i)) {
			allowed++
		}
	}
	if allowed < 30 {
		t.Fatalf("30 distinct students behind one school IP: only %d allowed in the same instant, want 30", allowed)
	}
}

// F10: correcting an award the student has already spent must be a named
// field refusal judged on the locked balance, not the balance>=0 check
// constraint surfacing as a raw 500.
func TestLedgerCorrectBelowZeroIsNamedRefusal(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	res, err := ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor)
	if err != nil {
		t.Fatalf("award: %v", err)
	}
	if _, err := ledger.Adjust(ctx, fx.studentID, -10, "spent elsewhere", fx.actor); err != nil {
		t.Fatalf("adjust to zero: %v", err)
	}

	_, err = ledger.Correct(ctx, res.EntryID, "undo", fx.actor)
	if err == nil {
		t.Fatal("correcting a spent award passed; want named refusal")
	}
	e := errs.As(err)
	if e.Code == errs.CodeInternal {
		t.Fatalf("correcting a spent award surfaced as INTERNAL (%v); want field validation naming the floor", err)
	}
	var corrections int
	if err := pool.QueryRow(ctx,
		`select count(*) from points_ledger where corrects_entry_id = $1`, res.EntryID).Scan(&corrections); err != nil {
		t.Fatalf("corrections: %v", err)
	}
	if corrections != 0 {
		t.Fatalf("refused correction wrote %d rows, want 0", corrections)
	}
	if got := ledgerBalance(t, pool, fx.studentID); got != 0 {
		t.Fatalf("balance after refused correction: got %d, want 0", got)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// Scan doors were the only unlimited door, and they answered differently
// for unknown, terminated and unenrolled numbers -- an enumeration oracle
// for anyone holding a photo of the QR. Now: throttled per IP+W-code, and
// one uniform refusal.
func TestScanDoorIsThrottledAndUniform(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	fx := newRaceFixture(t, pool, nil)

	gen := qr.New([]byte("test-secret-test-secret-test-secret"), 45*time.Second)
	token := gen.Issue(fx.sessionID, 0, clock.at)

	// Unknown number: NOT_ENROLLED ten times, then the throttle answers.
	for i := 0; i < 11; i++ {
		_, err := svc.IssueScan(ctx, token, "W999999", "10.9.9.9", "test", "")
		if err == nil {
			t.Fatal("unknown W-code scan identified a student")
		}
		code := errs.As(err).Code
		if i < 10 && code != errs.CodeNotEnrolled {
			t.Fatalf("attempt %d: got code %s, want NOT_ENROLLED", i+1, code)
		}
		if i == 10 && code != errs.CodeRateLimited {
			t.Fatalf("attempt 11: got code %s (%v), want RATE_LIMITED", code, err)
		}
	}

	// Terminated student: same uniform refusal as unknown -- the door must
	// not disclose which state the account is in.
	studentID, wcode := newSessionStudent(t, pool, "")
	if _, err := pool.Exec(ctx, `update students set is_active = false where id = $1`, studentID); err != nil {
		t.Fatalf("terminate student: %v", err)
	}
	_, err := svc.IssueScan(ctx, token, wcode, "10.9.9.10", "test", "")
	if err == nil || errs.As(err).Code != errs.CodeNotEnrolled {
		t.Fatalf("terminated student scan: got %v, want uniform NOT_ENROLLED", err)
	}
}

// Uploads that no course/reward/avatar references (abandoned forms) must
// be collectable; referenced images must never be touched, however old.
func TestMediaOrphanGarbageCollection(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 24)
	fx := newParityFixture(t, pool)
	db := store.New(pool)
	media := NewMediaService(db.MediaStore(), nil)
	ctx := context.Background()

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := 0; x < 4; x++ {
		for y := 0; y < 4; y++ {
			img.Set(x, y, color.Black)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	orphan, err := media.Upload(ctx, buf.Bytes(), "orphan.png", fx.actor)
	if err != nil {
		t.Fatalf("upload orphan: %v", err)
	}
	kept, err := media.Upload(ctx, buf.Bytes(), "kept.png", fx.actor)
	if err != nil {
		t.Fatalf("upload kept: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		insert into courses (name, starts_on, ends_on, image_url)
		values ('GC course', current_date, current_date + 30, $1)`, MediaURL(kept.ID)); err != nil {
		t.Fatalf("reference course: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		update media_assets set created_at = now() - interval '30 days'
		where id in ($1, $2)`, orphan.ID, kept.ID); err != nil {
		t.Fatalf("age uploads: %v", err)
	}

	if _, err := store.NewMediaStore(pool).DeleteOrphans(ctx, time.Now().Add(-7*24*time.Hour)); err != nil {
		t.Fatalf("delete orphans: %v", err)
	}
	if _, err := media.Get(ctx, orphan.ID); err == nil {
		t.Fatal("orphan upload survived garbage collection")
	}
	if _, err := media.Get(ctx, kept.ID); err != nil {
		t.Fatalf("referenced upload was collected: %v", err)
	}
}
