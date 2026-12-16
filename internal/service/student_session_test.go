package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// The session rules are the promise the product makes to a student: a scan
// lasts one class, a login is remembered. These tests use a real database and
// an injected clock, because an expiry is a comparison against a time, not a
// field to assert.
//
// A test database is required, exactly as for the award race test. Without one
// the tests skip, so a developer without Postgres still gets a green suite.

type testClock struct{ at time.Time }

func (c *testClock) now() time.Time { return c.at }

func sessionService(t *testing.T, pool *pgxpool.Pool, clock *testClock) *Student {
	t.Helper()
	db := store.New(pool)
	ledger := testLedger(db, nil)
	points := NewPoints(db, db.Points(), db.Presets(), db.Students(), timeBangkok(t), ledger)
	return NewStudent(db.Students(), db.Rewards(), db.Attendance(), points, db.Courses(), ledger, clock.now)
}

// capabilityService wires the Capability module with the fake clock injected
// through its constructor, the way production injects time.Now.
func capabilityService(t *testing.T, pool *pgxpool.Pool, clock *testClock) *Capability {
	t.Helper()
	db := store.New(pool)
	gen := qr.New([]byte("test-secret-test-secret-test-secret"), 45*time.Second)
	return NewCapability(db.Students(), db.StudentSessions(), db.Courses(), gen, db.Attendance(),
		30*time.Minute, 30*24*time.Hour, 365*24*time.Hour, time.Hour, clock.now, TestPhoneCrypto())
}

// nextWCode returns a six-digit W-code nobody has used in this test database.
// It ensures the sequence exists, as testPool used to do before these tests
// moved to testdb.Open (testPool still creates it for the race suite).
func nextWCode(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `create sequence if not exists test_wcode_seq`); err != nil {
		t.Fatalf("wcode sequence: %v", err)
	}
	var n int64
	if err := pool.QueryRow(context.Background(),
		`select nextval('test_wcode_seq')`).Scan(&n); err != nil {
		t.Fatalf("wcode sequence: %v", err)
	}
	return fmt.Sprintf("W%06d", n%1000000)
}

// newSessionStudent inserts a fresh student so repeated runs never collide.
func newSessionStudent(t *testing.T, pool *pgxpool.Pool, phone string) (uuid.UUID, string) {
	t.Helper()
	for attempt := 0; ; attempt++ {
		wcode := nextWCode(t, pool)
		var id uuid.UUID
		crypto := TestPhoneCrypto()
		phoneHash, phoneEnc := "", ""
		if phone != "" {
			phoneHash = crypto.Hash(phone)
			phoneEnc, _ = crypto.Encrypt(phone)
		}
		err := pool.QueryRow(context.Background(), `
			insert into students (wcode, first_name_en, last_name_en, phone_hash, phone_enc)
			values ($1, 'Session', 'Test', nullif($2,''), nullif($3,'')) returning id`,
			wcode, phoneHash, phoneEnc).Scan(&id)
		if err == nil {
			return id, wcode
		}
		if !store.IsUniqueViolation(err, "students_wcode_key") || attempt >= 5 {
			t.Fatalf("student: %v", err)
		}
	}
}

func countSessions(t *testing.T, pool *pgxpool.Pool, studentID uuid.UUID, kind string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `
		select count(*) from student_sessions where student_id = $1 and kind = $2`,
		studentID, kind).Scan(&n); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	return n
}

// The pocket module must be constructible without a later nil check: spends
// go through the Ledger module, and a nil ledger would panic on redeem,
// which reads to the student as "failed" and invites a retry.
func TestStudentServiceWiresLedger(t *testing.T) {
	svc := sessionService(t, testdb.Open(t), &testClock{at: time.Now()})
	if svc.ledger == nil {
		t.Fatal("ledger is nil: a redemption would panic on the spend")
	}
}

func TestScanSessionIsFixedAtThirtyMinutes(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, _ := newSessionStudent(t, pool, "")

	identified, err := svc.newSession(ctx, store.SessionScan, studentID, "10.0.0.1", "test")
	if err != nil {
		t.Fatalf("create scan session: %v", err)
	}
	if identified.Kind != store.SessionScan {
		t.Fatalf("kind: got %q, want %q", identified.Kind, store.SessionScan)
	}

	hash := store.HashToken(identified.Token)
	var firstExpiry time.Time
	if err := pool.QueryRow(ctx, `select expires_at from student_sessions where token_hash = $1`, hash).
		Scan(&firstExpiry); err != nil {
		t.Fatalf("read expiry: %v", err)
	}

	clock.at = clock.at.Add(29 * time.Minute)
	for i := 0; i < 3; i++ {
		if _, err := svc.Resolve(ctx, identified.Token); err != nil {
			t.Fatalf("authenticate at 29m (call %d): %v", i, err)
		}
	}

	var afterCalls time.Time
	if err := pool.QueryRow(ctx, `select expires_at from student_sessions where token_hash = $1`, hash).
		Scan(&afterCalls); err != nil {
		t.Fatalf("read expiry after use: %v", err)
	}
	if !afterCalls.Equal(firstExpiry) {
		t.Fatalf("scan expiry moved: got %s, want %s", afterCalls, firstExpiry)
	}

	// Renewal is login-only inside Resolve; this is what makes the next
	// assertion true. Let a scan slide and this test fails, which is the
	// point of testing a promise.
	if res, err := svc.Resolve(ctx, identified.Token); err != nil {
		t.Fatalf("resolve scan: %v", err)
	} else if res.RenewedExpiry != nil {
		t.Fatal("a scan session was renewed; its 30 minutes must be fixed")
	}

	clock.at = clock.at.Add(2 * time.Minute)
	_, err = svc.Resolve(ctx, identified.Token)
	if err == nil || errs.As(err).Code != errs.CodeUnauthenticated {
		t.Fatalf("scan at 31m: got %v, want UNAUTHENTICATED", err)
	}
}

func TestLoginSlidesAndHasAnAbsoluteCap(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, _ := newSessionStudent(t, pool, "")

	identified, err := svc.newSession(ctx, store.SessionLogin, studentID, "", "")
	if err != nil {
		t.Fatalf("create login session: %v", err)
	}
	created := clock.at

	// Resolve at 179 days both proves the login and, being inside the
	// refresh window, renews it in the same call.
	clock.at = created.Add(29 * 24 * time.Hour)
	res, err := svc.Resolve(ctx, identified.Token)
	if err != nil {
		t.Fatalf("login at 29 days: %v", err)
	}
	if res.RenewedExpiry == nil {
		t.Fatal("a login with a day left was not renewed")
	}
	if want := clock.at.Add(30 * 24 * time.Hour); !res.RenewedExpiry.Equal(want) {
		t.Fatalf("renewed expiry: got %s, want %s", *res.RenewedExpiry, want)
	}

	// A second call inside the same hour is throttled by the gate itself.
	again, err := svc.Resolve(ctx, identified.Token)
	if err != nil {
		t.Fatalf("second resolve: %v", err)
	} else if again.RenewedExpiry != nil {
		t.Fatal("renew ran twice inside the refresh interval")
	}

	// The absolute cap is 365 days from creation (SEC-002), not from the
	// last renewal.
	clock.at = created.Add(365*24*time.Hour + time.Second)
	if _, err := svc.Resolve(ctx, identified.Token); err == nil {
		t.Fatal("a login outlived its absolute cap")
	}
}

// TestRenewNeverExceedsTheAbsoluteCap isolates the least() in the UPDATE: a
// renewal late in the fifth year must clamp to the cap, not add another window.
func TestRenewNeverExceedsTheAbsoluteCap(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, _ := newSessionStudent(t, pool, "")

	token := "cap-" + uuid.NewString()
	created := clock.at
	cap := created.Add(5 * 365 * 24 * time.Hour)
	if err := svc.sessions.Create(ctx, store.StudentSession{
		Hash: store.HashToken(token), StudentID: studentID, Kind: store.SessionLogin,
		ExpiresAt: cap.Add(-24 * time.Hour), AbsoluteExpiresAt: cap,
	}); err != nil {
		t.Fatalf("create near-cap login: %v", err)
	}

	clock.at = cap.Add(-25 * time.Hour)
	res, err := svc.Resolve(ctx, token)
	if err != nil {
		t.Fatalf("resolve near cap: %v", err)
	}
	if res.RenewedExpiry == nil {
		t.Fatal("a login with a day left was not renewed")
	}
	if !res.RenewedExpiry.Equal(cap) {
		t.Fatalf("renewed expiry: got %s, want the cap %s", *res.RenewedExpiry, cap)
	}

	// At the cap there is nothing left to extend, so the row is not rewritten.
	clock.at = cap.Add(-23 * time.Hour)
	if again, err := svc.Resolve(ctx, token); err != nil {
		t.Fatalf("resolve at cap: %v", err)
	} else if again.RenewedExpiry != nil {
		t.Fatal("a capped session was rewritten")
	}

	clock.at = cap.Add(time.Second)
	if _, err := svc.Resolve(ctx, token); err == nil {
		t.Fatal("a login outlived its absolute cap")
	}
}

func TestLoginIsRememberedAndStoredHashed(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, wcode := newSessionStudent(t, pool, "0812345678")

	identified, err := svc.IssueLogin(ctx, wcode, "0812345678", "10.0.0.1", "test-agent")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if identified.Kind != store.SessionLogin {
		t.Fatalf("kind: got %q, want %q", identified.Kind, store.SessionLogin)
	}

	var raw, hashed int
	if err := pool.QueryRow(ctx,
		`select count(*) from student_sessions where token_hash = $1`, identified.Token).
		Scan(&raw); err != nil {
		t.Fatalf("raw count: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`select count(*) from student_sessions where token_hash = $1`, store.HashToken(identified.Token)).
		Scan(&hashed); err != nil {
		t.Fatalf("hash count: %v", err)
	}
	if raw != 0 || hashed != 1 {
		t.Fatalf("token at rest: raw=%d hashed=%d, want raw=0 hashed=1", raw, hashed)
	}

	// The login retires the scan capability this browser held. A fresh student
	// has none, so this also proves the delete is scoped to scan rows.
	if n := countSessions(t, pool, studentID, store.SessionScan); n != 0 {
		t.Fatalf("scan rows after login: got %d, want 0", n)
	}
}

func TestLoginRetiresAnExistingScanSession(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, wcode := newSessionStudent(t, pool, "0812345678")

	if _, err := svc.newSession(ctx, store.SessionScan, studentID, "", ""); err != nil {
		t.Fatalf("scan session: %v", err)
	}
	if n := countSessions(t, pool, studentID, store.SessionScan); n != 1 {
		t.Fatalf("scan rows before login: got %d, want 1", n)
	}

	if _, err := svc.IssueLogin(ctx, wcode, "0812345678", "", ""); err != nil {
		t.Fatalf("login: %v", err)
	}
	if n := countSessions(t, pool, studentID, store.SessionScan); n != 0 {
		t.Fatalf("scan rows after login: got %d, want 0", n)
	}
	if n := countSessions(t, pool, studentID, store.SessionLogin); n != 1 {
		t.Fatalf("login rows: got %d, want 1", n)
	}
}

func TestScanReusesALoginInsteadOfMintingAnOrphan(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	fx := newRaceFixture(t, pool, nil)

	var wcode string
	if err := pool.QueryRow(ctx, `select wcode from students where id = $1`, fx.studentID).
		Scan(&wcode); err != nil {
		t.Fatalf("wcode: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		insert into qr_rotations (session_id, rotation, issued_at, expires_at)
		values ($1, 0, $2, $3)`, fx.sessionID, clock.at, clock.at.Add(45*time.Second)); err != nil {
		t.Fatalf("rotation: %v", err)
	}
	token := svc.qr.Issue(fx.sessionID, 0, clock.at)

	login, err := svc.newSession(ctx, store.SessionLogin, fx.studentID, "", "")
	if err != nil {
		t.Fatalf("login session: %v", err)
	}

	identified, err := svc.IssueScan(ctx, token, wcode, "10.0.0.1", "test", login.Token)
	if err != nil {
		t.Fatalf("identify: %v", err)
	}
	if identified.Token != login.Token {
		t.Fatal("scan replaced a live login instead of reusing it")
	}
	if identified.Kind != store.SessionLogin {
		t.Fatalf("kind: got %q, want %q", identified.Kind, store.SessionLogin)
	}
	if n := countSessions(t, pool, fx.studentID, store.SessionLogin); n != 1 {
		t.Fatalf("login rows: got %d, want 1", n)
	}
	if n := countSessions(t, pool, fx.studentID, store.SessionScan); n != 0 {
		t.Fatalf("orphan scan rows: got %d, want 0", n)
	}
}

func TestRenewIsRaceSafeAndThrottled(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, _ := newSessionStudent(t, pool, "")

	identified, err := svc.newSession(ctx, store.SessionLogin, studentID, "", "")
	if err != nil {
		t.Fatalf("login session: %v", err)
	}
	created := clock.at

	// Outside the refresh interval, nothing should be written.
	if res, err := svc.Resolve(ctx, identified.Token); err != nil || res.RenewedExpiry != nil {
		t.Fatalf("resolve at creation: renewedExpiry=%v err=%v, want nil", res.RenewedExpiry, err)
	}

	clock.at = created.Add(2 * time.Hour)

	const racers = 16
	var renewedCount int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if res, err := svc.Resolve(ctx, identified.Token); err == nil && res.RenewedExpiry != nil {
				atomic.AddInt32(&renewedCount, 1)
			}
		}()
	}
	close(start)
	wg.Wait()

	if got := atomic.LoadInt32(&renewedCount); got != 1 {
		t.Fatalf("concurrent renewals that wrote: got %d, want 1", got)
	}
}

func TestPurgeRemovesBothKinds(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, _ := newSessionStudent(t, pool, "")

	if _, err := svc.newSession(ctx, store.SessionScan, studentID, "", ""); err != nil {
		t.Fatalf("scan: %v", err)
	}
	if _, err := svc.newSession(ctx, store.SessionLogin, studentID, "", ""); err != nil {
		t.Fatalf("login: %v", err)
	}

	clock.at = clock.at.Add(31 * time.Minute)
	if _, err := store.NewStudentSessions(pool).Purge(ctx, clock.at); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if n := countSessions(t, pool, studentID, store.SessionScan); n != 0 {
		t.Fatalf("scan rows after purge: got %d, want 0", n)
	}
	if n := countSessions(t, pool, studentID, store.SessionLogin); n != 1 {
		t.Fatalf("login rows after purge: got %d, want 1", n)
	}

	// An abandoned login dies at its absolute cap, not at its sliding window.
	if _, err := pool.Exec(ctx,
		`update student_sessions set absolute_expires_at = $2 where student_id = $1`,
		studentID, clock.at.Add(-time.Minute)); err != nil {
		t.Fatalf("age login: %v", err)
	}
	if _, err := store.NewStudentSessions(pool).Purge(ctx, clock.at); err != nil {
		t.Fatalf("purge capped: %v", err)
	}
	if n := countSessions(t, pool, studentID, store.SessionLogin); n != 0 {
		t.Fatalf("capped login rows: got %d, want 0", n)
	}
}

func TestSignOutEndsTheSession(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, _ := newSessionStudent(t, pool, "")

	identified, err := svc.newSession(ctx, store.SessionLogin, studentID, "", "")
	if err != nil {
		t.Fatalf("login session: %v", err)
	}
	if err := svc.SignOut(ctx, identified.Token); err != nil {
		t.Fatalf("sign out: %v", err)
	}
	if _, err := svc.Resolve(ctx, identified.Token); err == nil {
		t.Fatal("a signed-out token still authenticated")
	}
}

func TestExpiredAccountIsRefused(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, wcode := newSessionStudent(t, pool, "0812345678")

	if _, err := pool.Exec(ctx,
		`update students set expires_at = $2 where id = $1`,
		studentID, clock.at.Add(-time.Hour)); err != nil {
		t.Fatalf("expire student: %v", err)
	}

	// SEC-002: the unauthenticated door answers every credential failure
	// identically — an expired account with the correct phone is
	// indistinguishable from a wrong phone. (The authenticated-context
	// Resolve below still gets the distinct ACCOUNT_EXPIRED.)
	if _, err := svc.IssueLogin(ctx, wcode, "0812345678", "", ""); err == nil ||
		errs.As(err).Code != errs.CodeUnauthenticated {
		t.Fatalf("login for an expired account: got %v, want uniform BAD_CREDENTIALS", err)
	}

	// A session minted before the expiry must stop working too.
	scan, err := svc.newSession(ctx, store.SessionScan, studentID, "", "")
	if err != nil {
		t.Fatalf("scan session: %v", err)
	}
	if _, err := svc.Resolve(ctx, scan.Token); err == nil ||
		errs.As(err).Code != errs.CodeAccountExpired {
		t.Fatalf("authenticate for an expired account: got %v, want ACCOUNT_EXPIRED", err)
	}
}

// TestLoginCheckInRecordsItsSource makes the two doors distinguishable in the
// record. Without this, the page's claim that a login proves presence less has
// no evidence behind it.
func TestLoginCheckInRecordsItsSource(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	attend := newRaceAttendance(pool)
	fx := newRaceFixture(t, pool, nil)

	student := domain.Student{ID: fx.studentID, IsActive: true}
	if _, err := attend.CheckIn.Class(ctx, fx.sessionID, student); err != nil {
		t.Fatalf("check in: %v", err)
	}

	var source string
	if err := pool.QueryRow(ctx,
		`select source from checkins where session_id = $1 and student_id = $2`,
		fx.sessionID, fx.studentID).Scan(&source); err != nil {
		t.Fatalf("read source: %v", err)
	}
	if source != "login" {
		t.Fatalf("source: got %q, want %q", source, "login")
	}
}

// TestTerminationEndsSessions closes the account and the device in one act.
func TestTerminationEndsSessions(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, _ := newSessionStudent(t, pool, "0812345678")

	if _, err := svc.newSession(ctx, store.SessionLogin, studentID, "", ""); err != nil {
		t.Fatalf("login session: %v", err)
	}
	if n := countSessions(t, pool, studentID, store.SessionLogin); n != 1 {
		t.Fatalf("login rows before termination: got %d, want 1", n)
	}

	admin := NewAdmin(store.New(pool), store.NewAdmin(pool), store.NewStudentSessions(pool), store.NewUsers(pool), nil, TestPhoneCrypto())
	if err := admin.Terminate(ctx, studentID, domain.User{}); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	if n := countSessions(t, pool, studentID, store.SessionLogin); n != 0 {
		t.Fatalf("login rows after termination: got %d, want 0", n)
	}
}

// TestLoginLimiterIsPerKey is the regression for the school-wide bucket: two
// people, or the same person from two IPs, must not share ten attempts.
func TestLoginLimiterIsPerKey(t *testing.T) {
	clock := &testClock{at: time.Unix(0, 0)}
	l := newLoginLimiter(clock.now)
	l.perKey = 1 // one attempt a minute, for a readable test
	l.burst = 2
	l.global = rate.NewLimiter(rate.Inf, 10)

	if !l.Allow("10.0.0.1", "W123456") || !l.Allow("10.0.0.1", "W123456") {
		t.Fatal("first two attempts for one key were refused")
	}
	if l.Allow("10.0.0.1", "W123456") {
		t.Fatal("a third attempt passed a burst of two")
	}
	// Each dimension is enforced on its own, so a new IP cannot rescue an
	// exhausted W-code, and a new W-code cannot rescue an exhausted IP.
	if l.Allow("10.0.0.2", "W123456") {
		t.Fatal("an exhausted W-code was rescued by a new IP")
	}
	if l.Allow("10.0.0.1", "W654321") {
		t.Fatal("an exhausted IP was rescued by a new W-code")
	}
	// A pair with headroom on both dimensions still passes.
	if !l.Allow("10.0.0.3", "W654321") {
		t.Fatal("an independent pair was throttled by someone else's bucket")
	}
}

// Resolve on a fresh login must not renew (and therefore not write): the
// in-memory gate is what keeps ordinary pocket requests off the UPDATE path.
// The scan kind is covered by TestScanSessionIsFixedAtThirtyMinutes.
func TestResolveDoesNotRenewFreshLogin(t *testing.T) {
	pool := testdb.Open(t)
	ctx := context.Background()
	clock := &testClock{at: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)}
	svc := capabilityService(t, pool, clock)
	studentID, _ := newSessionStudent(t, pool, "")

	identified, err := svc.newSession(ctx, store.SessionLogin, studentID, "", "")
	if err != nil {
		t.Fatalf("login session: %v", err)
	}
	hash := store.HashToken(identified.Token)
	var before time.Time
	if err := pool.QueryRow(ctx, `select expires_at from student_sessions where token_hash = $1`, hash).Scan(&before); err != nil {
		t.Fatalf("read expiry: %v", err)
	}

	res, err := svc.Resolve(ctx, identified.Token)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if res.RenewedExpiry != nil {
		t.Fatal("a fresh login was renewed")
	}

	var after time.Time
	if err := pool.QueryRow(ctx, `select expires_at from student_sessions where token_hash = $1`, hash).Scan(&after); err != nil {
		t.Fatalf("read expiry after: %v", err)
	}
	if !after.Equal(before) {
		t.Fatalf("fresh login expiry moved without renewal: %s -> %s", before, after)
	}
}

// meTestPoints records what Me passed it and answers canned month entries.
type meTestPoints struct {
	gotID    uuid.UUID
	gotMonth string
	out      MonthEntries
	err      error
}

func (f *meTestPoints) EntriesForMonth(_ context.Context, id uuid.UUID, month string) (MonthEntries, error) {
	f.gotID, f.gotMonth = id, month
	return f.out, f.err
}

type meTestRewards struct{}

func (meTestRewards) MyBag(context.Context, uuid.UUID) ([]store.RedemptionRow, error) {
	return nil, nil
}

func (meTestRewards) RewardsForStudent(context.Context, uuid.UUID, time.Time) ([]store.StudentReward, error) {
	return nil, nil
}

// Me must not compute the month window itself: the month string goes to
// Points verbatim, and Profile's month fields come from Points' answer.
func TestMePassesMonthToPointsVerbatim(t *testing.T) {
	id := uuid.New()
	fake := &meTestPoints{out: MonthEntries{
		Month:   "2026-04",
		Months:  []string{"2026-04", "2026-03"},
		Entries: []domain.LedgerEntry{{Points: 5}},
	}}
	svc := &Student{points: fake, rewards: meTestRewards{}}
	profile, err := svc.Me(context.Background(), domain.Student{ID: id}, "2026-03", nil)
	if err != nil {
		t.Fatalf("Me: %v", err)
	}
	if fake.gotID != id || fake.gotMonth != "2026-03" {
		t.Fatalf("Points got (%s, %q), want (%s, %q)", fake.gotID, fake.gotMonth, id, "2026-03")
	}
	if profile.Month != fake.out.Month || len(profile.Months) != 2 || profile.Months[0] != "2026-04" {
		t.Fatalf("profile month window: got month=%q months=%v, want Points' %q", profile.Month, profile.Months, fake.out.Month)
	}
	if len(profile.Entries) != 1 || profile.Entries[0].Points != 5 {
		t.Fatalf("profile entries: got %+v, want Points' one 5-point entry", profile.Entries)
	}
}

// An invalid month must stay a field validation all the way out of Me,
// not be re-wrapped as an internal error.
func TestMeReturnsPointsMonthErrorUnwrapped(t *testing.T) {
	want := errs.FieldValidation("month", "That month is not valid.")
	svc := &Student{points: &meTestPoints{err: want}, rewards: meTestRewards{}}
	_, err := svc.Me(context.Background(), domain.Student{ID: uuid.New()}, "bogus", nil)
	if err != error(want) {
		t.Fatalf("Me error: got %v, want Points' error returned as-is (%v)", err, want)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeValidation {
		t.Fatalf("Me error code: got %v, want VALIDATION", err)
	}
}

func TestStudentScanPreview(t *testing.T) {
	one := int32(1)
	session := domain.Session{Status: domain.StatusLive, Campaign: domain.Campaign{Kind: domain.KindAttendance, LimitPerStudent: &one, Points: 10}}
	for _, tc := range []struct {
		enrolled             bool
		awarded, count, want int32
		reason               string
	}{
		{false, 0, 0, 0, "NOT_ENROLLED"}, {true, 0, 0, 10, ""}, {true, 0, 1, 0, "ALREADY_AWARDED"}, {true, 1, 0, 0, "LIMIT_REACHED"},
	} {
		cap := int32(10)
		session.LimitParticipationPoints = &cap
		points, reason := scanPreview(session, tc.enrolled, tc.awarded, tc.count)
		if points != tc.want || reason != tc.reason {
			t.Fatalf("preview %+v: %d, %s", tc, points, reason)
		}
	}
	session.Campaign.LimitPerStudent = nil
	if points, _ := scanPreview(session, true, 0, 0); points != 0 {
		t.Fatal("manual-only class promised scan points")
	}
}

func TestStudentScanStateMatchesRecord(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	ctx := context.Background()
	one := int32(1)
	fx := newRaceFixture(t, pool, &one)
	student := domain.Student{ID: fx.studentID}
	session, err := store.NewCourses(pool).SessionByID(ctx, fx.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	svc := sessionService(t, pool, &testClock{at: time.Now()})
	read := func() *SessionState {
		state, err := svc.ScanState(ctx, student, &session)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	if state := read(); state.ScanPoints == nil || *state.ScanPoints != 10 {
		t.Fatalf("before scan: %+v", state)
	}
	if _, err := svc.ledger.AwardScan(ctx, session.ID, student.ID); err != nil {
		t.Fatal(err)
	}
	if state := read(); state.ScanReason != "ALREADY_AWARDED" || *state.ScanPoints != 0 {
		t.Fatalf("before duplicate award: %+v", state)
	}
	if _, err := svc.ledger.RecordScan(ctx, recordScanCmd(fx)); err != nil {
		t.Fatal(err)
	}
	if state := read(); !state.CheckedIn || state.ScanPoints != nil || state.PointsEarned != 10 {
		t.Fatalf("after scan: %+v", state)
	}
}

func TestStudentRedeemOnlyAtConfirmedCost(t *testing.T) {
	pool := testdb.OpenWithMaxConns(t, 4)
	fx := newRaceFixture(t, pool, nil)
	ctx := context.Background()
	ledger := testLedger(store.New(pool), nil)
	seedLedgerBalance(t, pool, fx.studentID, 200, fx.actor.ID)
	id := integrityReward(t, pool, 90)
	cost := int32(60)
	if _, err := ledger.Redeem(ctx, fx.studentID, id, &cost); err == nil {
		t.Fatal("charged more than confirmed")
	}
	if balance := ledgerBalance(t, pool, fx.studentID); balance != 200 {
		t.Fatalf("after stale price: %d", balance)
	}
	cost = 90
	result, err := ledger.Redeem(ctx, fx.studentID, id, &cost)
	if err != nil || result.Points != 90 || result.Balance != 110 {
		t.Fatalf("confirmed price: %+v %v", result, err)
	}
}
