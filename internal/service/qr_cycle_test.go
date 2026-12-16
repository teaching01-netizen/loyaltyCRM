package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/realtime"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// Finding 09 (integration half): a QR token from a previous cycle must
// never revive after close+reopen or restart resets the rotation counter
// to 0 -- not even in the same second, where the old stateless payload
// (session, rotation, issued-at second) is byte-identical.

func addScanStudent(t *testing.T, pool *pgxpool.Pool, courseID int64) (uuid.UUID, string) {
	t.Helper()
	ctx := context.Background()
	wcode := nextWCode(t, pool)
	var id uuid.UUID
	if err := pool.QueryRow(ctx,
		"insert into students (wcode, first_name_en, last_name_en) values ($1, 'Cycle', 'Student') returning id",
		wcode).Scan(&id); err != nil {
		t.Fatalf("cycle student: %v", err)
	}
	if _, err := pool.Exec(ctx,
		"insert into enrollments (course_id, student_id) values ($1, $2)", courseID, id); err != nil {
		t.Fatalf("cycle enrol: %v", err)
	}
	return id, wcode
}

func TestReopenStaleTokenSameSecondRefused(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 6)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ctx := context.Background()
	attend := newRaceAttendance(pool)

	// Freeze the room clock at one instant: the pre-fix token payload has
	// one-second resolution, so cycle 1 and cycle 2 issue identical tokens.
	fixed := time.Now().Truncate(time.Second)
	attend.Room.now = func() time.Time { return fixed }

	studentB, wcodeB := addScanStudent(t, pool, fx.courseID)

	view1, err := attend.Room.Open(ctx, fx.sessionID, fx.actor)
	if err != nil {
		t.Fatalf("open cycle 1: %v", err)
	}
	oldToken := view1.QR.Token
	if oldToken == "" {
		t.Fatal("cycle 1 issued no token")
	}

	if err := attend.Room.Close(ctx, fx.sessionID, fx.actor); err != nil {
		t.Fatalf("close: %v", err)
	}
	view2, err := attend.Room.Open(ctx, fx.sessionID, fx.actor)
	if err != nil {
		t.Fatalf("reopen cycle 2: %v", err)
	}
	newToken := view2.QR.Token
	if newToken == oldToken {
		t.Fatal("reopen in the same second reissued the previous cycle's token byte-identically: a stale-cycle code revives")
	}

	if _, err := attend.CheckIn.ByToken(ctx, oldToken, wcodeB, "10.1.0.1"); err == nil {
		t.Fatal("stale-cycle token scanned after reopen: want QR_EXPIRED, got success (stale code revived)")
	} else if code := errs.As(err).Code; code != errs.CodeQRExpired {
		t.Fatalf("stale-cycle token: got code %s (%v), want QR_EXPIRED", code, err)
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, studentB); checkins != 0 || entries != 0 {
		t.Fatalf("stale token left rows: checkins=%d entries=%d, want 0/0", checkins, entries)
	}

	outcome, err := attend.CheckIn.ByToken(ctx, newToken, wcodeB, "10.1.0.1")
	if err != nil {
		t.Fatalf("current-cycle token: %v", err)
	}
	if outcome.Already || outcome.AwardOutcome != ScanAwarded {
		t.Fatalf("current-cycle scan: got %+v, want fresh awarded", outcome)
	}
	// Duplicate scan of the current token is free and writes nothing twice.
	dup, err := attend.CheckIn.ByToken(ctx, newToken, wcodeB, "10.1.0.1")
	if err != nil {
		t.Fatalf("duplicate current token: %v", err)
	}
	if !dup.Already {
		t.Fatalf("duplicate current token: got %+v, want Already", dup)
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, studentB); checkins != 1 || entries != 1 {
		t.Fatalf("current-cycle rows: checkins=%d entries=%d, want 1/1", checkins, entries)
	}
}

// Restart starts a new cycle: previous-rotation tolerance works within a
// cycle, and after Restart every spent-cycle token is refused -- including
// the rotation-0 token, which a naive rotation reset would revive.
func TestRestartStaleTokenRefusedRotationTolerancePreserved(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 6)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ctx := context.Background()
	attend := newRaceAttendance(pool)

	fixed := time.Now().Truncate(time.Second)
	attend.Room.now = func() time.Time { return fixed }

	_, wcodeB := addScanStudent(t, pool, fx.courseID)
	_, wcodeC := addScanStudent(t, pool, fx.courseID)
	studentD, wcodeD := addScanStudent(t, pool, fx.courseID)

	view, err := attend.Room.Open(ctx, fx.sessionID, fx.actor)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	token0 := view.QR.Token

	rotated, err := attend.Room.Rotate(ctx, fx.sessionID, fx.actor)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if rotated.Rotation != 1 {
		t.Fatalf("rotated rotation: got %d, want 1", rotated.Rotation)
	}
	token1 := rotated.Token
	if token1 == token0 {
		t.Fatal("rotation did not change the token")
	}

	// Current rotation scans; previous rotation still scans within the cycle.
	if _, err := attend.CheckIn.ByToken(ctx, token1, wcodeB, "10.3.0.1"); err != nil {
		t.Fatalf("current rotation scan: %v", err)
	}
	if _, err := attend.CheckIn.ByToken(ctx, token0, wcodeC, "10.3.0.2"); err != nil {
		t.Fatalf("previous rotation scan (tolerance): %v", err)
	}

	restarted, err := attend.Room.Restart(ctx, fx.sessionID, fx.actor)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if restarted.Rotation != 0 {
		t.Fatalf("restart rotation: got %d, want 0", restarted.Rotation)
	}
	tokenR := restarted.Token
	if tokenR == token0 {
		t.Fatal("restart reissued the spent cycle's rotation-0 token byte-identically")
	}

	for name, stale := range map[string]string{"rotation0": token0, "rotation1": token1} {
		if _, err := attend.CheckIn.ByToken(ctx, stale, wcodeD, "10.3.0.3"); err == nil {
			t.Fatalf("spent-cycle %s token after restart: want QR_EXPIRED, got success", name)
		} else if code := errs.As(err).Code; code != errs.CodeQRExpired {
			t.Fatalf("spent-cycle %s token: got code %s (%v), want QR_EXPIRED", name, code, err)
		}
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, studentD); checkins != 0 || entries != 0 {
		t.Fatalf("stale tokens left rows for student D: checkins=%d entries=%d, want 0/0", checkins, entries)
	}

	out, err := attend.CheckIn.ByToken(ctx, tokenR, wcodeD, "10.3.0.3")
	if err != nil {
		t.Fatalf("restarted-cycle token: %v", err)
	}
	if out.Already || out.AwardOutcome != ScanAwarded {
		t.Fatalf("restarted-cycle scan: got %+v, want fresh awarded", out)
	}
	dup, err := attend.CheckIn.ByToken(ctx, tokenR, wcodeD, "10.3.0.3")
	if err != nil || !dup.Already {
		t.Fatalf("duplicate restarted token: out=%+v err=%v, want Already", dup, err)
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, studentD); checkins != 1 || entries != 1 {
		t.Fatalf("restarted-cycle rows: checkins=%d entries=%d, want 1/1", checkins, entries)
	}
}

// Write-time generation validation (finding 09): bypassing resolution
// entirely, RecordScan under the lock refuses a stale or missing cycle
// generation for a QR scan, while a tokenless login scan (no generation,
// no rotation) is judged separately and still records.
func TestRecordScanTokenGenerationWriteTimeRefused(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	var liveGeneration int64
	if err := pool.QueryRow(ctx,
		"select qr_cycle_generation from attendance_sessions where id = $1", fx.sessionID).Scan(&liveGeneration); err != nil {
		t.Fatalf("live generation: %v", err)
	}
	if liveGeneration < 1 {
		t.Fatalf("live generation: got %d, want >= 1", liveGeneration)
	}

	stale := liveGeneration - 1 // 0 for a first cycle: never a live generation
	cmd := recordScanCmd(fx)
	cmd.Generation = &stale
	if _, err := ledger.RecordScan(ctx, cmd); err == nil {
		t.Fatal("stale-generation QR scan at write time: want QR_EXPIRED, got success")
	} else if code := errs.As(err).Code; code != errs.CodeQRExpired {
		t.Fatalf("stale-generation scan: got code %s (%v), want QR_EXPIRED", code, err)
	}

	missing := recordScanCmd(fx)
	missing.Generation = nil
	if _, err := ledger.RecordScan(ctx, missing); err == nil {
		t.Fatal("generationless QR scan at write time: want QR_EXPIRED, got success")
	} else if code := errs.As(err).Code; code != errs.CodeQRExpired {
		t.Fatalf("generationless scan: got code %s (%v), want QR_EXPIRED", code, err)
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 0 || entries != 0 {
		t.Fatalf("refused scans left rows: checkins=%d entries=%d, want 0/0", checkins, entries)
	}

	// The live generation records exactly once.
	good := recordScanCmd(fx)
	good.Generation = &liveGeneration
	recorded, err := ledger.RecordScan(ctx, good)
	if err != nil {
		t.Fatalf("live-generation scan: %v", err)
	}
	if recorded.Already || recorded.Scan.Outcome != ScanAwarded {
		t.Fatalf("live-generation scan: got %+v, want fresh awarded", recorded)
	}
}

func TestRecordScanLoginTokenlessSeparate(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	fx := newRaceFixture(t, pool, nil)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	cmd := recordScanCmd(fx)
	cmd.Source = "login"
	cmd.Rotation = nil
	cmd.Generation = nil
	recorded, err := ledger.RecordScan(ctx, cmd)
	if err != nil {
		t.Fatalf("tokenless login scan: %v", err)
	}
	if recorded.Already {
		t.Fatalf("tokenless login scan: got %+v, want a fresh check-in", recorded)
	}
	if checkins, _ := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 1 {
		t.Fatalf("tokenless login rows: checkins=%d, want 1", checkins)
	}
	// A login check-in scanned no rotation, so the row records none.
	var rotation *int16
	if err := pool.QueryRow(ctx,
		`select qr_rotation from checkins where session_id=$1 and student_id=$2`,
		fx.sessionID, fx.studentID).Scan(&rotation); err != nil {
		t.Fatalf("checkin rotation: %v", err)
	}
	if rotation != nil {
		t.Fatalf("tokenless login check-in stored a QR rotation (%d)", *rotation)
	}
}

// A signed-in student's class check-in is the same record as a scan, but it
// is not a QR scan: the room's SSE event must say "login" (the source the
// record carries) rather than reusing the QR label, and the row stores no
// rotation.
func TestLoginCheckInPublishesLoginSourceAndNoRotation(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	fx := newRaceFixture(t, pool, nil)
	ctx := context.Background()
	db := store.New(pool)
	gen := qr.New([]byte("test-secret-test-secret-test-secret"), 45*time.Second)
	hub := realtime.NewHub()
	pub := &recordingPublisher{}
	ledger := testLedger(db, nil)
	capability := NewCapability(db.Students(), db.StudentSessions(), db.Courses(), gen, db.Attendance(),
		30*time.Minute, 30*24*time.Hour, 365*24*time.Hour, time.Hour, time.Now, TestPhoneCrypto())
	attend := NewAttendance(db, db.Courses(), db.Students(), db.Attendance(), testEligibility(db), hub, pub, gen, 5, 480, ledger, capability)

	student, err := db.Students().ByID(ctx, fx.studentID)
	if err != nil {
		t.Fatalf("student: %v", err)
	}
	outcome, err := attend.CheckIn.Class(ctx, fx.sessionID, student)
	if err != nil {
		t.Fatalf("class check-in: %v", err)
	}
	if outcome.Already {
		t.Fatal("class check-in reported already checked in on a fresh fixture")
	}
	if pub.count() != 1 {
		t.Fatalf("check-in events: got %d, want 1", pub.count())
	}
	if ev := pub.last(); ev.Source != "login" {
		t.Fatalf("check-in event source: got %q, want login", ev.Source)
	}
	var rotation *int16
	if err := pool.QueryRow(ctx,
		`select qr_rotation from checkins where session_id=$1 and student_id=$2`,
		fx.sessionID, fx.studentID).Scan(&rotation); err != nil {
		t.Fatalf("checkin rotation: %v", err)
	}
	if rotation != nil {
		t.Fatalf("login check-in stored a QR rotation (%d)", *rotation)
	}
}

func TestStaffPauseAndCorrectAtCap(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 6)
	fx := newRaceFixture(t, pool, nil)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "update courses set limit_participation_points=10 where id=$1", fx.courseID); err != nil {
		t.Fatal(err)
	}
	a := newRaceAttendance(pool)
	view, err := a.Room.Open(ctx, fx.sessionID, fx.actor)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Room.Pause(ctx, fx.sessionID, fx.actor); err != nil {
		t.Fatal(err)
	}
	state, err := a.Room.State(ctx, fx.sessionID)
	if err != nil || !state.QR.Paused || state.QR.Token != "" {
		t.Fatalf("pause: %v %v", state.QR.Paused, err)
	}
	if _, err = a.Room.Rotate(ctx, fx.sessionID, fx.actor); err == nil {
		t.Fatal("rotated while paused")
	}
	_, wc := addScanStudent(t, pool, fx.courseID)
	if _, err = a.CheckIn.ByToken(ctx, view.QR.Token, wc, "10.0.0.1"); err == nil {
		t.Fatal("paused code worked")
	}
	fresh, err := a.Room.Restart(ctx, fx.sessionID, fx.actor)
	if err != nil || fresh.Token == view.QR.Token {
		t.Fatalf("resume: %v", err)
	}
	ledger := raceLedger(pool)
	if _, err = ledger.AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor); err != nil {
		t.Fatal(err)
	}
	state, err = a.Room.State(ctx, fx.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range state.Roster {
		if row.Student.ID != fx.studentID {
			continue
		}
		if row.CanAward || len(row.CorrectableAwards) != 1 {
			t.Fatalf("cap: %v %+v", row.CanAward, row.CorrectableAwards)
		}
		id := row.CorrectableAwards[0].EntryID
		if _, err = ledger.Correct(ctx, id, "wrong student", fx.actor); err != nil {
			t.Fatal(err)
		}
		if _, err = ledger.Correct(ctx, id, "repeat", fx.actor); err == nil {
			t.Fatal("duplicate correction succeeded")
		}
		entries, err := store.New(pool).Points().LedgerMonth(ctx, fx.studentID, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
		if err != nil || len(entries) != 2 || *entries[0].BalanceAfter != 0 || *entries[1].BalanceAfter != 10 {
			t.Fatalf("ledger: %+v %v", entries, err)
		}
		return
	}
	t.Fatal("missing student")
}

func TestCancelledClassCannotBecomeLiveOrClosed(t *testing.T) {
	pool := testdb.Open(t)
	fx := newRaceFixture(t, pool, nil)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "update attendance_sessions set status='cancelled' where id=$1", fx.sessionID); err != nil {
		t.Fatal(err)
	}
	a := newRaceAttendance(pool)
	if _, err := a.Room.Open(ctx, fx.sessionID, fx.actor); err == nil {
		t.Fatal("cancelled class opened")
	}
	if err := a.Room.Close(ctx, fx.sessionID, fx.actor); err == nil {
		t.Fatal("cancelled class closed")
	}
}

func TestStaffPauseScanAndLanding(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 6)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	id, wc := addScanStudent(t, pool, fx.courseID)
	ctx := context.Background()
	a := newRaceAttendance(pool)
	student, err := store.NewStudents(pool).ByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	view, err := a.Room.Open(ctx, fx.sessionID, fx.actor)
	if err != nil {
		t.Fatal(err)
	}
	old := view.QR.Token
	if _, err = a.CheckIn.Info(ctx, old); err != nil || a.CheckIn.capability.ScanSession(ctx, old) == nil {
		t.Fatalf("initial landing: %v", err)
	}
	if err = a.Room.Pause(ctx, fx.sessionID, fx.actor); err != nil {
		t.Fatal(err)
	}
	refused := func(stage string) {
		t.Helper()
		expired := func(door string, err error) {
			t.Helper()
			if err == nil || errs.As(err).Code != errs.CodeQRExpired || errs.As(err).Status != 410 {
				t.Fatalf("%s %s: want 410 QR_EXPIRED, got %v", stage, door, err)
			}
		}
		_, err := a.CheckIn.Info(ctx, old)
		expired("info", err)
		if a.CheckIn.capability.ScanSession(ctx, old) != nil {
			t.Fatal(stage + ": stale landing restored")
		}
		_, err = a.CheckIn.ByToken(ctx, old, wc, "10.0.0.1")
		expired("by token", err)
		_, err = a.CheckIn.ForStudent(ctx, old, student)
		expired("signed-in scan", err)
		if c, l := recordScanCounts(t, pool, fx.sessionID, id); c != 0 || l != 0 {
			t.Fatalf("%s writes: %d/%d", stage, c, l)
		}
	}
	refused("paused")
	fresh, err := a.Room.Restart(ctx, fx.sessionID, fx.actor)
	if err != nil || fresh.Token == "" || fresh.Token == old {
		t.Fatalf("resume: %v", err)
	}
	refused("after resume")
	if _, err = a.CheckIn.Info(ctx, fresh.Token); err != nil || a.CheckIn.capability.ScanSession(ctx, fresh.Token) == nil {
		t.Fatalf("resumed landing: %v", err)
	}
	out, err := a.CheckIn.ByToken(ctx, fresh.Token, wc, "10.0.0.1")
	if err != nil || out.Already || out.AwardOutcome != ScanAwarded {
		t.Fatalf("resumed scan: %+v %v", out, err)
	}
	if c, l := recordScanCounts(t, pool, fx.sessionID, id); c != 1 || l != 1 {
		t.Fatalf("resumed writes: %d/%d", c, l)
	}
}

func TestStaffCrossMonthOriginal(t *testing.T) {
	pool := testdb.Open(t)
	fx := newRaceFixture(t, pool, nil)
	ctx := context.Background()
	var id int64
	if err := pool.QueryRow(ctx, `insert into points_ledger(student_id,points,origin,description,created_at)
 values($1,10,'adjustment','original','2025-10-31 18:00:00+00') returning id`, fx.studentID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `insert into points_ledger(student_id,points,origin,description,created_at,corrects_entry_id)
 values($1,-10,'adjustment','correction','2026-04-01 01:00:00+00',$2)`, fx.studentID, id); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 4, 1, 0, 0, 0, 0, timeBangkok(t))
	rows, err := store.New(pool).Points().LedgerMonth(ctx, fx.studentID, start, start.AddDate(0, 1, 0))
	if err != nil || len(rows) != 1 || rows[0].CorrectsMonth != "2025-11" {
		t.Fatalf("original month: %+v %v", rows, err)
	}
}
