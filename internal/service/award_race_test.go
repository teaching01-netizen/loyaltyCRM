package service

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/realtime"
	"github.com/warwick/checkin/internal/store"
)

// The award limit is the one rule the Warwick documents call a trap. A count
// followed by an insert races; the row lock in award() is what stops it. This
// test races the lock rather than asserting a field, because a race is the only
// evidence that the lock works.
//
// It needs its own database, not the development one. Set TEST_DATABASE_URL to a
// second database with the schema applied, for example `checkin_test`, and run
// `cmd/migrate up` against it first. Without the variable the test is skipped,
// so a developer without Postgres still gets a green `go test`.
//
// It must not point at the development database: the fixture leaves courses,
// students and ledger rows behind, and the ledger is immutable by trigger, so
// nothing can delete them. A test that pollutes a working database is a test
// nobody runs twice.
func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; the race test needs a real database")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// Enough connections that racers really run at once. With a small pool they
	// queue behind each other, and a race that never overlaps proves nothing.
	cfg.MaxConns = 24
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	// A W-code is six digits, so a random fixture eventually collides with an
	// earlier run. A sequence makes every fixture unique for a million runs and
	// keeps a repeated local suite from failing for the wrong reason.
	if _, err := pool.Exec(context.Background(), `create sequence if not exists test_wcode_seq`); err != nil {
		t.Fatalf("wcode sequence: %v", err)
	}
	return pool
}

// raceFixture creates one class with a limit-of-one attendance campaign and one
// enrolled student, all under unique codes so repeated runs do not collide.
type raceFixture struct {
	sessionID  int64
	courseID   int64
	campaignID int64
	studentID  uuid.UUID
	actor      domain.User
}

func newRaceFixture(t *testing.T, pool *pgxpool.Pool, campaignLimit *int32) raceFixture {
	t.Helper()
	ctx := context.Background()
	tag := uuid.NewString()[:8]

	var actorID uuid.UUID
	if err := pool.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id)
		select $1, 'Race Teacher', 'x', r.id from roles r where r.name = 'Administrator'
		returning id`, "race-"+tag+"@test.local").Scan(&actorID); err != nil {
		t.Fatalf("actor: %v", err)
	}

	var campaignID int64
	if err := pool.QueryRow(ctx, `
		insert into campaigns (name, kind, points, limit_per_student)
		values ($1, 'attendance', 10, $2) returning id`,
		"Race "+tag, campaignLimit).Scan(&campaignID); err != nil {
		t.Fatalf("campaign: %v", err)
	}

	var courseID int64
	if err := pool.QueryRow(ctx, `
		insert into courses (name, starts_on, ends_on, teacher_id)
		values ($1, current_date - 1, current_date + 30, $2) returning id`,
		"Race course "+tag, actorID).Scan(&courseID); err != nil {
		t.Fatalf("course: %v", err)
	}

	var sessionID int64
	if err := pool.QueryRow(ctx, `
		insert into attendance_sessions (course_id, campaign_id, seq, name, status)
		values ($1, $2, 1, 'Race class', 'live') returning id`,
		courseID, campaignID).Scan(&sessionID); err != nil {
		t.Fatalf("session: %v", err)
	}

	var studentID uuid.UUID
	for attempt := 0; ; attempt++ {
		wcode := nextWCode(t, pool)
		err := pool.QueryRow(ctx, `
			insert into students (wcode, first_name_en, last_name_en)
			values ($1, 'Race', $2) returning id`,
			wcode, tag).Scan(&studentID)
		if err == nil {
			break
		}
		if !store.IsUniqueViolation(err, "students_wcode_key") || attempt >= 5 {
			t.Fatalf("student: %v", err)
		}
	}

	if _, err := pool.Exec(ctx, `
		insert into enrollments (course_id, student_id) values ($1, $2)`,
		courseID, studentID); err != nil {
		t.Fatalf("enrol: %v", err)
	}

	// Ledger rows are immutable by trigger, so the fixture leaves its rows in
	// place. Every run uses fresh ids, so leftovers never affect another run.
	return raceFixture{
		sessionID:  sessionID,
		courseID:   courseID,
		campaignID: campaignID,
		studentID:  studentID,
		actor:      domain.User{ID: actorID, FullName: "Race Teacher", IsActive: true},
	}
}

// newRaceAttendance wires the real service against the test database.
func newRaceAttendance(pool *pgxpool.Pool) *Attendance {
	db := store.New(pool)
	gen := qr.New([]byte("test-secret-test-secret-test-secret"), 45*time.Second)
	hub := realtime.NewHub()
	capability := NewCapability(db, gen, store.NewAttendance(db.Pool()),
		30*time.Minute, 180*24*time.Hour, 5*365*24*time.Hour, time.Hour, time.Now)
	return NewAttendance(db, hub, gen, 5, 480, NewLedger(db, HubPublisher(hub)), capability)
}

// raceLedger is the Ledger module the race fixtures award through, now that
// the Award wrapper module is gone.
func raceLedger(pool *pgxpool.Pool) *Ledger {
	return NewLedger(store.New(pool), nil)
}

// TestAwardLimitIsRaceSafe races awards for one student against a campaign that
// allows one, over many fresh fixtures. Each round must let exactly one award
// through. Without the row lock, two transactions read a count of zero and both
// insert, and the rounds catch it.
func TestAwardLimitIsRaceSafe(t *testing.T) {
	pool := testPool(t)
	one := int32(1)

	const rounds = 20
	const racers = 16
	for round := 0; round < rounds; round++ {
		fx := newRaceFixture(t, pool, &one)

		var wg sync.WaitGroup
		start := make(chan struct{})
		results := make(chan error, racers)

		for i := 0; i < racers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := raceLedger(pool).AwardClass(context.Background(), fx.sessionID, fx.studentID, 10, fx.actor)
				results <- err
			}()
		}
		close(start)
		wg.Wait()
		close(results)

		var succeeded int
		for err := range results {
			if err == nil {
				succeeded++
				continue
			}
			e := errs.As(err)
			if e.Code != errs.CodeLimitReached && e.Code != errs.CodeAlreadyAwarded {
				t.Fatalf("round %d: unexpected failure: %v", round, err)
			}
		}

		if succeeded != 1 {
			t.Fatalf("round %d: awards that passed a limit of one: got %d, want exactly 1", round, succeeded)
		}

		var rows int
		if err := pool.QueryRow(context.Background(), `
			select count(*) from points_ledger
			where student_id = $1 and session_id = $2 and origin = 'class' and corrects_entry_id is null`,
			fx.studentID, fx.sessionID).Scan(&rows); err != nil {
			t.Fatalf("round %d: count: %v", round, err)
		}
		if rows != 1 {
			t.Fatalf("round %d: ledger rows for one award: got %d, want 1", round, rows)
		}
	}
}

// TestClassCapIsRaceSafe races awards against a per-class participation cap of
// 10 when each award is 10. Only one may land in each round.
func TestClassCapIsRaceSafe(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	const rounds = 20
	const racers = 16
	for round := 0; round < rounds; round++ {
		fx := newRaceFixture(t, pool, nil)

		if _, err := pool.Exec(ctx, `
			update courses set limit_participation_points = 10
			where id = (select course_id from attendance_sessions where id = $1)`, fx.sessionID); err != nil {
			t.Fatalf("round %d: set cap: %v", round, err)
		}

		var wg sync.WaitGroup
		start := make(chan struct{})
		results := make(chan error, racers)

		for i := 0; i < racers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := raceLedger(pool).AwardClass(ctx, fx.sessionID, fx.studentID, 10, fx.actor)
				results <- err
			}()
		}
		close(start)
		wg.Wait()
		close(results)

		var succeeded int
		for err := range results {
			if err == nil {
				succeeded++
			}
		}
		if succeeded != 1 {
			t.Fatalf("round %d: awards past a 10-point class cap: got %d, want 1", round, succeeded)
		}
	}
}

// TestCampaignAwardLimitIsRaceSafe races campaign awards for one student against
// a campaign that allows one. The service's lock and the database's partial
// unique index (points_ledger_one_per_campaign) both have to hold: exactly one
// award may land per round.
func TestCampaignAwardLimitIsRaceSafe(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	const rounds = 20
	const racers = 16
	for round := 0; round < rounds; round++ {
		fx := newRaceFixture(t, pool, nil)

		var campaignID int64
		if err := pool.QueryRow(ctx, `
			insert into campaigns (name, kind, points, limit_per_student)
			values ($1, 'normal', 15, 1) returning id`,
			"Give once "+uuid.NewString()[:8]).Scan(&campaignID); err != nil {
			t.Fatalf("round %d: campaign: %v", round, err)
		}

		var wg sync.WaitGroup
		start := make(chan struct{})
		results := make(chan error, racers)

		for i := 0; i < racers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := raceLedger(pool).AwardCampaign(ctx, campaignID, fx.studentID, fx.actor)
				results <- err
			}()
		}
		close(start)
		wg.Wait()
		close(results)

		var succeeded int
		for err := range results {
			if err == nil {
				succeeded++
			}
		}
		if succeeded != 1 {
			t.Fatalf("round %d: campaign awards past a limit of one: got %d, want 1", round, succeeded)
		}

		var rows int
		if err := pool.QueryRow(ctx, `
			select count(*) from points_ledger
			where student_id = $1 and campaign_id = $2 and origin = 'campaign'`,
			fx.studentID, campaignID).Scan(&rows); err != nil {
			t.Fatalf("round %d: count: %v", round, err)
		}
		if rows != 1 {
			t.Fatalf("round %d: campaign ledger rows: got %d, want 1", round, rows)
		}
	}
}

// TestPartialUniqueIndexRefusesSecondCampaignRow proves the database itself
// refuses a second campaign award for a limit-of-one campaign, even when code
// bypasses the service. This is the guard the index was built for.
func TestPartialUniqueIndexRefusesSecondCampaignRow(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	fx := newRaceFixture(t, pool, nil)

	var campaignID int64
	if err := pool.QueryRow(ctx, `
		insert into campaigns (name, kind, points, limit_per_student)
		values ($1, 'normal', 5, 1) returning id`,
		"Index guard "+uuid.NewString()[:8]).Scan(&campaignID); err != nil {
		t.Fatalf("campaign: %v", err)
	}

	insert := func() error {
		_, err := pool.Exec(ctx, `
			insert into points_ledger (student_id, points, origin, campaign_id, campaign_limit, description)
			values ($1, 5, 'campaign', $2, 1, 'direct')`, fx.studentID, campaignID)
		return err
	}

	if err := insert(); err != nil {
		t.Fatalf("first row should be accepted: %v", err)
	}
	err := insert()
	if err == nil {
		t.Fatal("second campaign row was accepted: the partial unique index guards nothing")
	}
	if !store.IsUniqueViolation(err, "points_ledger_one_per_campaign") {
		t.Fatalf("want unique violation on points_ledger_one_per_campaign, got: %v", err)
	}
}

// TestCampaignLimitAboveOneIsRaceSafe covers the case the partial unique index
// cannot: a limit of three. The index only guards a limit of one, so for three
// the service's row lock is the only guard, and racing it is the only proof.
func TestCampaignLimitAboveOneIsRaceSafe(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()

	const limit = 3
	const rounds = 20
	const racers = 16
	for round := 0; round < rounds; round++ {
		fx := newRaceFixture(t, pool, nil)

		var campaignID int64
		if err := pool.QueryRow(ctx, `
			insert into campaigns (name, kind, points, limit_per_student)
			values ($1, 'normal', 5, $2) returning id`,
			"Give three "+uuid.NewString()[:8], limit).Scan(&campaignID); err != nil {
			t.Fatalf("round %d: campaign: %v", round, err)
		}

		var wg sync.WaitGroup
		start := make(chan struct{})
		results := make(chan error, racers)

		for i := 0; i < racers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := raceLedger(pool).AwardCampaign(ctx, campaignID, fx.studentID, fx.actor)
				results <- err
			}()
		}
		close(start)
		wg.Wait()
		close(results)

		var succeeded int
		for err := range results {
			if err == nil {
				succeeded++
			}
		}
		if succeeded != limit {
			t.Fatalf("round %d: campaign awards with a limit of %d: got %d, want %d", round, limit, succeeded, limit)
		}
	}
}
