package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/errs"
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
}
