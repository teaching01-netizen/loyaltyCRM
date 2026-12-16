package service

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/store"
)

// These tests prove the Capability scan/manual gates (C4) against
// in-memory fakes: no TEST_DATABASE_URL needed. The store-backed suites
// in student_session_test.go / repro_phase1_test.go keep covering the
// same doors against Postgres when a test database is configured.

type proveStudents struct {
	byWCode  map[string]domain.Student
	byID     map[uuid.UUID]domain.Student
	enrolled map[uuid.UUID]bool
}

func (f *proveStudents) ByID(_ context.Context, id uuid.UUID) (domain.Student, error) {
	if s, ok := f.byID[id]; ok {
		return s, nil
	}
	return domain.Student{}, store.ErrNoRows
}

func (f *proveStudents) ByWCode(_ context.Context, wcode string) (domain.Student, error) {
	if s, ok := f.byWCode[domain.NormalizeWCode(wcode)]; ok {
		return s, nil
	}
	return domain.Student{}, store.ErrNoRows
}

func (f *proveStudents) IsEnrolled(_ context.Context, _ int64, studentID uuid.UUID) (bool, error) {
	return f.enrolled[studentID], nil
}

func (f *proveStudents) IsEnrolledQ(_ context.Context, _ store.Querier, _ int64, studentID uuid.UUID) (bool, error) {
	return f.enrolled[studentID], nil
}

func (f *proveStudents) StudentBlockedQ(_ context.Context, _ store.Querier, _ uuid.UUID) (bool, error) {
	return false, nil
}

func (f *proveStudents) add(s domain.Student, enrolled bool) {
	f.byWCode[s.WCode] = s
	f.byID[s.ID] = s
	f.enrolled[s.ID] = enrolled
}

type proveSessions struct {
	created  []store.StudentSession
	attempts []recordedAttempt
}

func (f *proveSessions) Create(_ context.Context, s store.StudentSession) error {
	f.created = append(f.created, s)
	return nil
}

func (f *proveSessions) CreateCappedLogin(_ context.Context, s store.StudentSession, _ int) error {
	f.created = append(f.created, s)
	return nil
}

func (f *proveSessions) ListLoginSessions(context.Context, uuid.UUID) ([]store.LoginSessionRow, error) {
	return nil, nil
}

func (f *proveSessions) DeleteLoginByHash(context.Context, string, uuid.UUID) (bool, error) {
	return true, nil
}

type recordedAttempt struct {
	wcode, ip, door string
	succeeded       bool
}

func (f *proveSessions) RecordStudentAttempt(_ context.Context, wcode, ip, door string, succeeded bool) error {
	f.attempts = append(f.attempts, recordedAttempt{wcode, ip, door, succeeded})
	return nil
}

func (f *proveSessions) Resolve(_ context.Context, _ string, _ time.Time) (domain.Student, store.StudentSession, error) {
	return domain.Student{}, store.StudentSession{}, store.ErrNoRows
}

func (f *proveSessions) Renew(_ context.Context, _ string, now time.Time, _, _ time.Duration) (time.Time, bool, error) {
	return now, false, nil
}

func (f *proveSessions) Delete(_ context.Context, _ string) error { return nil }

func (f *proveSessions) DeleteForStudent(_ context.Context, _ uuid.UUID, _ string) (int64, error) {
	return 0, nil
}

type proveCourses struct {
	session domain.Session
	found   bool
}

func (f *proveCourses) SessionByID(_ context.Context, id int64) (domain.Session, error) {
	if !f.found || f.session.ID != id {
		return domain.Session{}, store.ErrNoRows
	}
	return f.session, nil
}

func (f *proveCourses) SetSessionStatus(_ context.Context, _ int64, _ domain.SessionStatus, _ any) error {
	return nil
}

func (f *proveCourses) CourseIsActive(_ context.Context, _ int64) (bool, error) {
	return true, nil
}

type proveRotations struct {
	current    int16
	generation int64
}

func (f *proveRotations) CurrentRotation(_ context.Context, _ int64) (int16, error) {
	return f.current, nil
}

func (f *proveRotations) RotationState(_ context.Context, _ int64) (int16, int64, error) {
	return f.current, f.generation, nil
}

type proveTx struct{}

func (proveTx) InTx(_ context.Context, fn func(store.Querier) error) error { return fn(nil) }

func (proveTx) Audited(_ context.Context, fn func(q store.Querier) (*store.AuditSpec, error)) error {
	_, err := fn(nil)
	return err
}

func (proveTx) Exec(_ context.Context, _ string, _ ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (proveTx) Query(_ context.Context, _ string, _ ...any) (pgx.Rows, error) { return nil, nil }

func (proveTx) QueryRow(_ context.Context, _ string, _ ...any) pgx.Row { return nil }

type proveAttend struct {
	already  bool
	courseID int64
	current  int16
}

func (f *proveAttend) CheckIn(_ context.Context, _ store.Querier, _ int64, _ uuid.UUID, _ string, _ *int16, _ *uuid.UUID, _ *string) (int64, bool, error) {
	return 1, f.already, nil
}

func (f *proveAttend) DeleteCheckIn(_ context.Context, _ store.Querier, _ int64, _ uuid.UUID) (bool, error) {
	return false, nil
}

func (f *proveAttend) Roster(_ context.Context, _ int64) ([]domain.RosterEntry, error) {
	return nil, nil
}

func (f *proveAttend) AbsenceNotes(_ context.Context, _ int64) (map[uuid.UUID]store.AbsenceNote, error) {
	return nil, nil
}

func (f *proveAttend) UpsertAbsenceNote(_ context.Context, _ int64, _ uuid.UUID, _ string, _ uuid.UUID) error {
	return nil
}

func (f *proveAttend) CurrentRotation(_ context.Context, _ int64) (int16, error) { return 0, nil }

func (f *proveAttend) DeleteRotations(_ context.Context, _ int64) error { return nil }

func (f *proveAttend) InsertRotation(_ context.Context, _ int64, _ int16, _ time.Time, _ uuid.UUID) error {
	return nil
}

func (f *proveAttend) ShareSession(ctx context.Context, q store.Querier, id int64) (store.SessionLock, error) {
	return f.LockSession(ctx, q, id)
}

func (f *proveAttend) LockSession(_ context.Context, _ store.Querier, _ int64) (store.SessionLock, error) {
	return store.SessionLock{CourseID: f.courseID, Status: domain.StatusLive, CourseIsActive: true, Generation: qr.DefaultGeneration}, nil
}

func (f *proveAttend) BumpSessionGenerationQ(_ context.Context, _ store.Querier, _ int64) (int64, error) {
	return qr.DefaultGeneration + 1, nil
}

func (f *proveAttend) RotationState(_ context.Context, _ int64) (int16, int64, error) {
	return f.current, qr.DefaultGeneration, nil
}

func (f *proveAttend) SetSessionStatusQ(_ context.Context, _ store.Querier, _ int64, _ domain.SessionStatus, _ any) error {
	return nil
}

func (f *proveAttend) CurrentRotationQ(_ context.Context, _ store.Querier, _ int64) (int16, error) {
	return f.current, nil
}

func (f *proveAttend) DeleteRotationsQ(_ context.Context, _ store.Querier, _ int64) error { return nil }

func (f *proveAttend) InsertRotationQ(_ context.Context, _ store.Querier, _ int64, _ int16, _ time.Time, _ uuid.UUID) error {
	return nil
}

type proveFx struct {
	svc       *Capability
	checkin   *CheckIn
	students  *proveStudents
	sessions  *proveSessions
	courses   *proveCourses
	rotations *proveRotations
	clock     *testClock
	gen       *qr.Generator
	session   domain.Session
	actor     domain.User
}

func newProveFx() *proveFx {
	clock := &testClock{at: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC)}
	gen := qr.New([]byte("test-secret-test-secret-test-secret"), 45*time.Second)
	session := domain.Session{
		ID: 42, CourseID: 7, CourseName: "Course", CampaignID: 1,
		Name: "Class 1", Status: domain.StatusLive,
	}
	students := &proveStudents{
		byWCode:  map[string]domain.Student{},
		byID:     map[uuid.UUID]domain.Student{},
		enrolled: map[uuid.UUID]bool{},
	}
	sessions := &proveSessions{}
	courses := &proveCourses{session: session, found: true}
	rotations := &proveRotations{current: 0, generation: qr.DefaultGeneration}
	svc := NewCapability(students, sessions, courses, gen, rotations,
		30*time.Minute, 30*24*time.Hour, 365*24*time.Hour, time.Hour, clock.now, TestPhoneCrypto())

	ci := &CheckIn{}
	ci.capability = svc
	ci.courses = courses
	ci.students = students
	ci.attend = &proveAttend{already: true, courseID: session.CourseID}
	// forScan degrades through Ledger.RecordScan now; over these fakes
	// the insert always reports already, so the award is never reached.
	ci.ledger = NewLedger(proveTx{}, nil, nil, nil, nil, nil, students, ci.attend, nil, nil)
	ci.db = proveTx{}
	ci.qr = gen
	ci.now = clock.now

	return &proveFx{
		svc: svc, checkin: ci, students: students, sessions: sessions,
		courses: courses, rotations: rotations, clock: clock, gen: gen,
		session: session,
		// The actor carries class_attendance (SEC-001): these tests exercise
		// the capability gate behind Manual, not the permission backstop.
		actor: domain.User{ID: uuid.New(), FullName: "Teacher", IsActive: true, Role: domain.Role{Permissions: []domain.Permission{domain.PermClassAttendance}}},
	}
}

func (f *proveFx) token(rotation int16) string {
	return f.gen.Issue(f.session.ID, rotation, f.clock.at)
}

func proveErrCode(t *testing.T, err error) errs.Code {
	t.Helper()
	if err == nil {
		t.Fatal("want error, got nil")
	}
	return errs.As(err).Code
}

// (1) Divergence table: unknown / terminated / expired / unenrolled are
// byte-identical NotEnrolled refusals from ProveScan, with zero proof
// and nothing minted.
func TestProveScanUniformRefusal(t *testing.T) {
	ctx := context.Background()
	past := time.Date(2026, 1, 4, 9, 0, 0, 0, time.UTC)

	cases := []struct {
		name string
		make func(fx *proveFx) string
	}{
		{"unknown", func(fx *proveFx) string { return "W999999" }},
		{"terminated", func(fx *proveFx) string {
			s := domain.Student{ID: uuid.New(), WCode: "W100001", IsActive: false}
			fx.students.add(s, true)
			return s.WCode
		}},
		{"expired", func(fx *proveFx) string {
			s := domain.Student{ID: uuid.New(), WCode: "W100002", IsActive: true, ExpiresAt: &past}
			fx.students.add(s, true)
			return s.WCode
		}},
		{"unenrolled", func(fx *proveFx) string {
			s := domain.Student{ID: uuid.New(), WCode: "W100003", IsActive: true}
			fx.students.add(s, false)
			return s.WCode
		}},
	}

	var wantCode errs.Code
	var wantErr string
	var wantDetail string
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newProveFx()
			wcode := tc.make(fx)
			proof, err := fx.svc.ProveScan(ctx, fx.token(0), wcode, "10.0.0.1")
			if code := proveErrCode(t, err); code != errs.CodeNotEnrolled {
				t.Fatalf("code: got %s, want NOT_ENROLLED (%v)", code, err)
			}
			if !reflect.DeepEqual(proof, ScanProof{}) {
				t.Fatalf("proof on refusal: got %+v, want zero", proof)
			}
			if len(fx.sessions.created) != 0 {
				t.Fatalf("minted on refusal: %d sessions, want 0", len(fx.sessions.created))
			}
			e := errs.As(err)
			if wantCode == "" {
				wantCode, wantErr, wantDetail = e.Code, err.Error(), e.Detail
				return
			}
			if e.Code != wantCode || err.Error() != wantErr || e.Detail != wantDetail {
				t.Fatalf("refusal differs: got (%s, %q, %q), want (%s, %q, %q)",
					e.Code, err.Error(), e.Detail, wantCode, wantErr, wantDetail)
			}
		})
	}
}

// (2) Rotation: a token two rotations stale is refused by BOTH scan
// doors (IssueScan now judges rotation too); the previous rotation
// (and the current one) pass both.
func TestProveScanRotationBothDoors(t *testing.T) {
	ctx := context.Background()
	fx := newProveFx()
	fx.rotations.current = 5
	fx.checkin.attend.(*proveAttend).current = 5
	student := domain.Student{ID: uuid.New(), WCode: "W100010", IsActive: true}
	fx.students.add(student, true)

	stale := fx.token(3)
	if _, err := fx.svc.IssueScan(ctx, stale, student.WCode, "10.0.0.2", "test", ""); proveErrCode(t, err) != errs.CodeQRExpired {
		t.Fatalf("IssueScan stale rotation: got %v, want QR_EXPIRED", err)
	}
	if _, err := fx.checkin.ByToken(ctx, stale, student.WCode, "10.0.0.2"); proveErrCode(t, err) != errs.CodeQRExpired {
		t.Fatalf("ByToken stale rotation: got %v, want QR_EXPIRED", err)
	}
	if len(fx.sessions.created) != 0 {
		t.Fatalf("stale rotation minted %d sessions, want 0", len(fx.sessions.created))
	}

	previous := fx.token(4)
	identified, err := fx.svc.IssueScan(ctx, previous, student.WCode, "10.0.0.2", "test", "")
	if err != nil {
		t.Fatalf("IssueScan previous rotation: %v", err)
	}
	if identified.Student.ID != student.ID {
		t.Fatalf("IssueScan previous rotation student: got %s, want %s", identified.Student.ID, student.ID)
	}
	outcome, err := fx.checkin.ByToken(ctx, previous, student.WCode, "10.0.0.2")
	if err != nil {
		t.Fatalf("ByToken previous rotation: %v", err)
	}
	if !outcome.Already || outcome.Student.ID != student.ID {
		t.Fatalf("ByToken previous rotation outcome: %+v, want already=true for student", outcome)
	}

	current := fx.token(5)
	if _, err := fx.svc.IssueScan(ctx, current, student.WCode, "10.0.0.2", "test", ""); err != nil {
		t.Fatalf("IssueScan current rotation: %v", err)
	}
	if _, err := fx.checkin.ByToken(ctx, current, student.WCode, "10.0.0.2"); err != nil {
		t.Fatalf("ByToken current rotation: %v", err)
	}
}

// (3) Manual gate (ProveForSession, reached by CheckIn.Manual):
// terminated and expired keep their distinct staff errors, unenrolled
// is NOT_ENROLLED, and a reactivated student passes.
func TestProveForSessionManualGate(t *testing.T) {
	ctx := context.Background()
	past := time.Date(2026, 1, 4, 9, 0, 0, 0, time.UTC)

	t.Run("terminated distinct", func(t *testing.T) {
		fx := newProveFx()
		s := domain.Student{ID: uuid.New(), WCode: "W100020", IsActive: false}
		fx.students.add(s, true)
		proof, err := fx.svc.ProveForSession(ctx, fx.session.ID, s.ID)
		if code := proveErrCode(t, err); code != errs.CodeTerminated {
			t.Fatalf("code: got %s, want STUDENT_TERMINATED (%v)", code, err)
		}
		if !reflect.DeepEqual(proof, ManualProof{}) {
			t.Fatalf("proof on refusal: got %+v, want zero", proof)
		}
		if code := proveErrCode(t, fx.checkin.Manual(ctx, fx.session.ID, s.ID, "a note", fx.actor)); code != errs.CodeTerminated {
			t.Fatalf("Manual terminated: got %s, want STUDENT_TERMINATED", code)
		}
	})

	t.Run("expired distinct", func(t *testing.T) {
		fx := newProveFx()
		s := domain.Student{ID: uuid.New(), WCode: "W100021", IsActive: true, ExpiresAt: &past}
		fx.students.add(s, true)
		proof, err := fx.svc.ProveForSession(ctx, fx.session.ID, s.ID)
		if code := proveErrCode(t, err); code != errs.CodeAccountExpired {
			t.Fatalf("code: got %s, want ACCOUNT_EXPIRED (%v)", code, err)
		}
		if !reflect.DeepEqual(proof, ManualProof{}) {
			t.Fatalf("proof on refusal: got %+v, want zero", proof)
		}
		if code := proveErrCode(t, fx.checkin.Manual(ctx, fx.session.ID, s.ID, "a note", fx.actor)); code != errs.CodeAccountExpired {
			t.Fatalf("Manual expired: got %s, want ACCOUNT_EXPIRED", code)
		}
	})

	t.Run("unenrolled", func(t *testing.T) {
		fx := newProveFx()
		s := domain.Student{ID: uuid.New(), WCode: "W100022", IsActive: true}
		fx.students.add(s, false)
		if _, err := fx.svc.ProveForSession(ctx, fx.session.ID, s.ID); proveErrCode(t, err) != errs.CodeNotEnrolled {
			t.Fatalf("ProveForSession unenrolled: got %v, want NOT_ENROLLED", err)
		}
		if code := proveErrCode(t, fx.checkin.Manual(ctx, fx.session.ID, s.ID, "a note", fx.actor)); code != errs.CodeNotEnrolled {
			t.Fatalf("Manual unenrolled: got %s, want NOT_ENROLLED", code)
		}
	})

	t.Run("unknown student and session", func(t *testing.T) {
		fx := newProveFx()
		if _, err := fx.svc.ProveForSession(ctx, fx.session.ID, uuid.New()); proveErrCode(t, err) != errs.CodeNotFound {
			t.Fatalf("unknown student: got %v, want NOT_FOUND", err)
		}
		fx.courses.found = false
		if _, err := fx.svc.ProveForSession(ctx, fx.session.ID, uuid.New()); proveErrCode(t, err) != errs.CodeNotFound {
			t.Fatalf("unknown session: got %v, want NOT_FOUND", err)
		}
	})

	t.Run("reactivated passes", func(t *testing.T) {
		fx := newProveFx()
		s := domain.Student{ID: uuid.New(), WCode: "W100023", IsActive: false}
		fx.students.add(s, true)
		if _, err := fx.svc.ProveForSession(ctx, fx.session.ID, s.ID); err == nil {
			t.Fatal("terminated student proved")
		}
		s.IsActive = true
		fx.students.add(s, true)
		proof, err := fx.svc.ProveForSession(ctx, fx.session.ID, s.ID)
		if err != nil {
			t.Fatalf("reactivated student: %v", err)
		}
		if proof.Student.ID != s.ID || proof.Session.ID != fx.session.ID {
			t.Fatalf("proof: got student %s session %d, want %s / %d",
				proof.Student.ID, proof.Session.ID, s.ID, fx.session.ID)
		}
	})
}

// (4) Spend timing: a bad QR and a malformed W-code spend no limiter
// token; a well-formed unknown W-code spends (10 refusals, 11th
// RATE_LIMITED -- the existing limiter burst, clock frozen).
func TestProveScanSpendTiming(t *testing.T) {
	ctx := context.Background()

	t.Run("bad QR spends nothing", func(t *testing.T) {
		fx := newProveFx()
		s := domain.Student{ID: uuid.New(), WCode: "W100030", IsActive: true}
		fx.students.add(s, true)
		for i := 0; i < 15; i++ {
			if _, err := fx.svc.ProveScan(ctx, "not-a-token", s.WCode, "10.0.0.3"); proveErrCode(t, err) != errs.CodeInvalidToken {
				t.Fatalf("bad QR attempt %d: got %v, want INVALID_TOKEN", i+1, err)
			}
		}
		if _, err := fx.svc.ProveScan(ctx, fx.token(0), s.WCode, "10.0.0.3"); err != nil {
			t.Fatalf("good scan after bad-QR attempts (limiter must be unspent): %v", err)
		}
	})

	t.Run("malformed W-code spends nothing", func(t *testing.T) {
		fx := newProveFx()
		s := domain.Student{ID: uuid.New(), WCode: "W100031", IsActive: true}
		fx.students.add(s, true)
		for i := 0; i < 15; i++ {
			if _, err := fx.svc.ProveScan(ctx, fx.token(0), "BAD", "10.0.0.4"); proveErrCode(t, err) != errs.CodeValidation {
				t.Fatalf("malformed attempt %d: got %v, want VALIDATION", i+1, err)
			}
		}
		if _, err := fx.svc.ProveScan(ctx, fx.token(0), s.WCode, "10.0.0.4"); err != nil {
			t.Fatalf("good scan after malformed attempts (limiter must be unspent): %v", err)
		}
	})

	t.Run("well-formed unknown spends", func(t *testing.T) {
		fx := newProveFx()
		for i := 0; i < 11; i++ {
			_, err := fx.svc.ProveScan(ctx, fx.token(0), "W999998", "10.0.0.5")
			code := proveErrCode(t, err)
			want := errs.CodeNotEnrolled
			if i == 10 {
				want = errs.CodeRateLimited
			}
			if code != want {
				t.Fatalf("attempt %d: got code %s (%v), want %s", i+1, code, err, want)
			}
		}
	})
}
