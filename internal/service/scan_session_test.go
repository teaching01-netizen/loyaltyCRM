package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/realtime"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// Finding 08: a scan and a close/reopen/rotate/restart must serialise on
// the session row. Whichever transaction commits first wins whole; the
// loser re-reads the live status under the lock and refuses (close first)
// or proceeds (scan first). No check-in, points or event may appear for
// the close-first order, and exactly one of each for scan-first.

// Close commits first: a manual transaction holding the session row lock
// stands in for the Close transaction in flight. The scan must block on
// that lock, then refuse after the close commits -- no row, no points.
func TestScanCloseCloseCommitsFirstRefuses(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin close tx: %v", err)
	}
	// A failed assertion below skips the commit; the rollback keeps the
	// session lock from outliving the test and wedging pool.Close in cleanup.
	defer tx.Rollback(ctx)
	var lockedID int64
	if err := tx.QueryRow(ctx,
		"select id from attendance_sessions where id = $1 for update", fx.sessionID).Scan(&lockedID); err != nil {
		t.Fatalf("lock session: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := ledger.RecordScan(ctx, recordScanCmd(fx))
		done <- err
	}()

	select {
	case err := <-done:
		t.Fatalf("scan finished while close held the session lock (err=%v): scan-vs-close is not serialised", err)
	case <-time.After(200 * time.Millisecond):
	}

	if _, err := tx.Exec(ctx,
		"update attendance_sessions set status = 'closed' where id = $1", fx.sessionID); err != nil {
		t.Fatalf("close update: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("close commit: %v", err)
	}

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("scan after close committed: want SESSION_CLOSED, got success")
		}
		if code := errs.As(err).Code; code != errs.CodeSessionClosed {
			t.Fatalf("scan after close: got code %s (%v), want SESSION_CLOSED", code, err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("scan did not finish after close committed")
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 0 || entries != 0 {
		t.Fatalf("close-first scan left rows: checkins=%d entries=%d, want 0/0", checkins, entries)
	}
}

// A session already closed when the scan's transaction starts refuses the
// same way, whatever the campaign would have paid (the skipped-award
// campaign must not commit a check-in into a closed class either).
func TestScanCloseClosedSessionRefuses(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	fx := newRaceFixture(t, pool, nil) // nil limit: award would be skipped
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	if _, err := pool.Exec(ctx,
		"update attendance_sessions set status = 'closed' where id = $1", fx.sessionID); err != nil {
		t.Fatalf("close session: %v", err)
	}
	_, err := ledger.RecordScan(ctx, recordScanCmd(fx))
	if err == nil {
		t.Fatal("scan into closed session: want SESSION_CLOSED, got success")
	}
	if code := errs.As(err).Code; code != errs.CodeSessionClosed {
		t.Fatalf("scan into closed session: got code %s (%v), want SESSION_CLOSED", code, err)
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 0 || entries != 0 {
		t.Fatalf("closed-session scan left rows: checkins=%d entries=%d, want 0/0", checkins, entries)
	}
}

// Scan commits first: the scan holds the session lock (barrier hook
// inside its transaction), so a concurrent Close must wait, publish
// nothing, and only then close. The scan lands exactly once -- one
// check-in, one award, one event -- and the event appears only after
// the scan transaction committed.
func TestScanCloseScanCommitsFirstCloseWaits(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 6)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ctx := context.Background()

	db := store.New(pool)
	gen := qr.New([]byte("test-secret-test-secret-test-secret"), 45*time.Second)
	hub := realtime.NewHub()
	pub := &recordingPublisher{}
	ledger := testLedger(db, nil)
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	ledger.afterScanLock = func() {
		once.Do(func() { close(entered) })
		<-release
	}
	capability := NewCapability(db.Students(), db.StudentSessions(), db.Courses(), gen, db.Attendance(),
		30*time.Minute, 30*24*time.Hour, 365*24*time.Hour, time.Hour, time.Now, TestPhoneCrypto())
	attend := NewAttendance(db, db.Courses(), db.Students(), db.Attendance(), testEligibility(db), hub, pub, gen, 5, 480, ledger, capability)

	var wcode string
	if err := pool.QueryRow(ctx, "select wcode from students where id = $1", fx.studentID).Scan(&wcode); err != nil {
		t.Fatalf("wcode: %v", err)
	}
	if _, err := pool.Exec(ctx,
		"insert into qr_rotations (session_id, rotation, expires_at) values ($1, 0, now() + interval '1 minute')",
		fx.sessionID); err != nil {
		t.Fatalf("rotation row: %v", err)
	}
	token := gen.Issue(fx.sessionID, 0, time.Now())

	type scanRes struct {
		out CheckInOutcome
		err error
	}
	scanDone := make(chan scanRes, 1)
	go func() {
		out, err := attend.CheckIn.ByToken(ctx, token, wcode, "10.2.0.1")
		scanDone <- scanRes{out, err}
	}()

	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("scan never took the session lock")
	}

	closeDone := make(chan error, 1)
	go func() { closeDone <- attend.Room.Close(ctx, fx.sessionID, fx.actor) }()

	select {
	case err := <-closeDone:
		t.Fatalf("close finished while scan held the session lock (err=%v): transitions are not serialised", err)
	case <-time.After(200 * time.Millisecond):
	}
	if pub.count() != 0 {
		t.Fatalf("check-in event published before scan commit: %d events, want 0", pub.count())
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 0 || entries != 0 {
		t.Fatalf("uncommitted scan visible: checkins=%d entries=%d, want 0/0", checkins, entries)
	}

	close(release)

	select {
	case res := <-scanDone:
		if res.err != nil {
			t.Fatalf("scan-first scan: %v", res.err)
		}
		if res.out.Already || res.out.AwardOutcome != ScanAwarded {
			t.Fatalf("scan-first scan outcome: %+v, want fresh awarded", res.out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("scan did not finish after release")
	}
	select {
	case err := <-closeDone:
		if err != nil {
			t.Fatalf("close after scan commit: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("close did not finish after scan committed")
	}
	if pub.count() != 1 {
		t.Fatalf("check-in events after commit: %d, want exactly 1", pub.count())
	}
	if checkins, entries := recordScanCounts(t, pool, fx.sessionID, fx.studentID); checkins != 1 || entries != 1 {
		t.Fatalf("scan-first rows: checkins=%d entries=%d, want 1/1 (recorded exactly once)", checkins, entries)
	}
	var status string
	if err := pool.QueryRow(ctx, "select status from attendance_sessions where id = $1", fx.sessionID).Scan(&status); err != nil {
		t.Fatalf("status: %v", err)
	}
	if status != "closed" {
		t.Fatalf("status after close: got %q, want closed", status)
	}
}

// A second scan may read the same live room while another reader holds it.
// The close-first and scan-first tests above cover the incompatible writer.
func TestScanSharesSessionWithReader(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "select id from attendance_sessions where id=$1 for share", fx.sessionID); err != nil {
		t.Fatal(err)
	}
	scanCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if _, err := testLedger(store.New(pool), nil).RecordScan(scanCtx, recordScanCmd(fx)); err != nil {
		t.Fatal(err)
	}
}
