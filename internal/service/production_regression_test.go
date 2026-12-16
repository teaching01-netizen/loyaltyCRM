package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
	"github.com/warwick/checkin/internal/xlsx"
)

func TestAttendanceImportAndRepairInvariants(t *testing.T) {
	p := testdb.Open(t)
	ctx := context.Background()
	db := store.New(p)
	one := int32(1)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	fx := newRaceFixture(t, p, &one)
	a := newRaceAttendance(p)
	l := raceLedger(p)
	exec := func(q string, args ...any) { _, err := p.Exec(ctx, q, args...); check(err) }
	count := func(q string, args ...any) int { var n int; check(p.QueryRow(ctx, q, args...).Scan(&n)); return n }

	st, w := addScanStudent(t, p, fx.courseID)
	bal := func() int { return count("select balance from point_balances where student_id=$1", st) }
	sum := func() int { return count("select coalesce(sum(points),0) from points_ledger where student_id=$1", st) }
	v, err := a.Room.Open(ctx, fx.sessionID, fx.actor)
	check(err)
	_, err = l.AwardClass(ctx, fx.sessionID, st, 1, fx.actor)
	check(err)
	scan, err := a.CheckIn.ByToken(ctx, v.QR.Token, w, "127.0.0.1")
	check(err)
	if scan.AwardOutcome != ScanAwarded || bal() != 11 {
		t.Fatal(scan.AwardOutcome, bal())
	}
	st, w = addScanStudent(t, p, fx.courseID)
	scan, err = a.CheckIn.ByToken(ctx, v.QR.Token, w, "127.0.0.1")
	check(err)
	_, err = l.AwardClass(ctx, fx.sessionID, st, 1, fx.actor)
	check(err)
	if scan.AwardOutcome != ScanAwarded || bal() != 11 {
		t.Fatal(scan.AwardOutcome, bal())
	}
	st, w = addScanStudent(t, p, fx.courseID)
	a.Room.now = func() time.Time { return v.QR.IssuedAt.Add(30 * time.Second) }
	u := uuid.New()
	check(db.StageBundleRows(ctx, u, map[string][][]string{"attendance_sessions.csv": {{fmt.Sprint(fx.sessionID), fmt.Sprint(fx.courseID), fmt.Sprint(fx.campaignID), "1", "stale", "", "", "scheduled", "", "", "2026-01-01T00:00:00Z"}}}, TestPhoneCrypto(), SanitizeRichText))
	results, err := db.ApplyBundle(ctx, u, nil, true)
	check(err)
	for _, row := range results {
		if row.Err != "" {
			t.Fatal(row.Err)
		}
	}
	if count("select count(*) from attendance_sessions where id=$1 and status='live'", fx.sessionID) != 1 {
		t.Fatal("sync interrupted class")
	}
	next, err := a.Room.State(ctx, fx.sessionID)
	check(err)
	if !next.QR.ExpiresAt.Equal(v.QR.ExpiresAt) {
		t.Fatal("expiry moved")
	}
	display := WithRotationExpiry(ctx, next.QR.ExpiresAt)
	_, err = a.Room.Rotate(display, fx.sessionID, fx.actor)
	check(err)
	if _, err = a.Room.Rotate(display, fx.sessionID, fx.actor); err == nil {
		t.Fatal("stale projector rotated twice")
	}
	exec("update courses set is_active=false where id=$1", fx.courseID)
	if _, err = a.CheckIn.ByToken(ctx, v.QR.Token, w, "127.0.0.1"); err == nil {
		t.Fatal("archived scan")
	}
	exec("update courses set is_active=true where id=$1", fx.courseID)
	check(a.Room.Close(ctx, fx.sessionID, fx.actor))
	exec("delete from enrollments where student_id=$1", st)
	if _, err = l.AwardClass(ctx, fx.sessionID, st, 1, fx.actor); err == nil {
		t.Fatal("removed student awarded")
	}
	cid := count("insert into campaigns(name,kind,points) values ('audit','normal',7) returning id")
	imp := NewImporter(db, db.Students(), db.Imports(), NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), l, TestPhoneCrypto()), l)
	data, err := xlsx.Write("codes", [][]string{{"wcode"}, {w}, {w}})
	check(err)
	for i := 0; i < 2; i++ {
		_, err = imp.ImportCampaignAwards(ctx, int64(cid), data, "audit.xlsx", fx.actor)
		check(err)
		if bal() != 7 {
			t.Fatal("duplicate award", bal())
		}
	}
	exec("update point_balances set balance=balance+1 where student_id=$1", st)
	tx, err := p.Begin(ctx)
	check(err)
	defer tx.Rollback(ctx)
	_, err = db.Attendance().LockBalance(ctx, tx, st)
	check(err)
	_, err = tx.Exec(ctx, "insert into points_ledger(student_id,origin,points,description)values ($1,'adjustment',5,'concurrent')", st)
	check(err)
	_, err = db.Points().AddToBalance(ctx, tx, st, 5)
	check(err)
	done := make(chan error, 1)
	go func() { _, e := db.Points().RebalanceAll(ctx); done <- e }()
	blocked := false
	for i := 0; i < 150; i++ {
		if count("select count(*) from pg_stat_activity where wait_event_type='Lock' and query like '%from point_balances order by student_id%'") > 0 {
			blocked = true
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	check(tx.Commit(ctx))
	rebalanceErr := <-done
	// The test database is shared and append-only, so unrelated probe rows
	// may leave another student with a negative ledger sum. RebalanceAll
	// reports those as a named NegativeLedgerError after rebuilding every
	// representable balance; only any other error is a failure here.
	var negative *store.NegativeLedgerError
	if rebalanceErr != nil && !errors.As(rebalanceErr, &negative) {
		check(rebalanceErr)
	}
	if !blocked {
		t.Fatal("did not observe concurrent repair lock wait")
	}
	t.Log("after concurrent reconcile cached", bal(), "ledger", sum())
	if bal() != sum() {
		t.Fatal("repair lost concurrent credit")
	}
}
