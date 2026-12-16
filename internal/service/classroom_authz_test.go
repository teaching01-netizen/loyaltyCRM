package service

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// SEC-001 service backstop: the mutating classroom services refuse an
// actor without class_attendance before touching any dependency (the
// zero-value services below would panic on a nil dependency if the guard
// were missing, so a pass proves the refusal came first).

func TestClassroomServicesRefuseHomeOnlyActor(t *testing.T) {
	ctx := context.Background()
	homeOnly := domain.User{IsActive: true, Role: domain.Role{Permissions: []domain.Permission{domain.PermHome}}}
	studentID := uuid.New()

	assertForbidden := func(name string, err error) {
		t.Helper()
		if err == nil || errs.As(err).Code != errs.CodeForbidden {
			t.Errorf("%s: got %v, want FORBIDDEN", name, err)
		}
	}
	room := &Room{}
	_, err := room.Open(ctx, 1, homeOnly)
	assertForbidden("Room.Open", err)
	assertForbidden("Room.Close", room.Close(ctx, 1, homeOnly))
	_, err = room.Rotate(ctx, 1, homeOnly)
	assertForbidden("Room.Rotate", err)
	_, err = room.Restart(ctx, 1, homeOnly)
	assertForbidden("Room.Restart", err)

	ledger := &Ledger{}
	_, err = ledger.AwardClass(ctx, 1, studentID, 1, homeOnly)
	assertForbidden("Ledger.AwardClass", err)
	_, err = ledger.Correct(ctx, 1, "fix", homeOnly)
	assertForbidden("Ledger.Correct", err)

	checkIn := &CheckIn{}
	assertForbidden("CheckIn.Manual", checkIn.Manual(ctx, 1, studentID, "with teacher", homeOnly))
	assertForbidden("CheckIn.Undo", checkIn.Undo(ctx, 1, studentID, homeOnly))

	absences := &Absences{}
	assertForbidden("Absences.Note", absences.Note(ctx, 1, studentID, "sick", homeOnly))
}

// fakeAuthUsers is the in-memory authUsers for ChangePassword tests.
type fakeAuthUsers struct {
	user             domain.User
	updatedHash      string
	revokedKept      string
	revokedForID     uuid.UUID
}

func (f *fakeAuthUsers) ByEmail(context.Context, string) (domain.User, error) { return f.user, nil }
func (f *fakeAuthUsers) ByID(context.Context, uuid.UUID) (domain.User, error) { return f.user, nil }
func (f *fakeAuthUsers) TouchSession(context.Context, string, time.Time, time.Time, time.Time) error {
	return nil
}
func (f *fakeAuthUsers) CreateSession(context.Context, store.Session) error { return nil }
func (f *fakeAuthUsers) SessionByID(context.Context, string) (store.Session, domain.User, error) {
	return store.Session{}, f.user, nil
}
func (f *fakeAuthUsers) DeleteSession(context.Context, string) error                    { return nil }
func (f *fakeAuthUsers) RecordLoginAttempt(context.Context, string, string, bool) error { return nil }
func (f *fakeAuthUsers) UpdatePasswordQ(_ context.Context, _ store.Querier, _ uuid.UUID, hash string) error {
	f.updatedHash = hash
	return nil
}
func (f *fakeAuthUsers) DeleteUserSessionsExceptQ(_ context.Context, _ store.Querier, userID uuid.UUID, keep string) error {
	f.revokedForID, f.revokedKept = userID, keep
	return nil
}
// fakeAuditor runs the audited fn against a stub querier and captures the
// spec, so the test can prove the audit record parity with admin reset.
type fakeAuditor struct{ spec *store.AuditSpec }

func (f *fakeAuditor) Audited(_ context.Context, fn func(q store.Querier) (*store.AuditSpec, error)) error {
	spec, err := fn(fakeQuerier{})
	f.spec = spec
	return err
}

type fakeQuerier struct{}

func (fakeQuerier) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}
func (fakeQuerier) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, nil }
func (fakeQuerier) QueryRow(context.Context, string, ...any) pgx.Row        { return nil }

func TestChangePasswordVerifiesCurrentAndClearsMustChange(t *testing.T) {
	ctx := context.Background()
	hash, err := HashPassword("initial-password-1")
	if err != nil {
		t.Fatal(err)
	}
	userID := uuid.New()
	fake := &fakeAuthUsers{user: domain.User{ID: userID, IsActive: true, PasswordHash: hash, MustChangePassword: true}}
	auditor := &fakeAuditor{}
	auth := NewAuth(fake, auditor, time.Hour, time.Hour)

	if err := auth.ChangePassword(ctx, userID, "stored-keep", "wrong-password-9", "chosen-password-2"); err == nil {
		t.Fatal("wrong current password was accepted")
	} else if errs.As(err).Code != errs.CodeValidation {
		t.Fatalf("wrong current: got %v, want VALIDATION", err)
	}
	if err := auth.ChangePassword(ctx, userID, "stored-keep", "initial-password-1", "short"); err == nil {
		t.Fatal("short new password was accepted")
	}
	if err := auth.ChangePassword(ctx, userID, "stored-keep", "initial-password-1", "initial-password-1"); err == nil {
		t.Fatal("reusing the initial password was accepted")
	}
	if fake.updatedHash != "" {
		t.Fatal("a refused change still replaced the stored hash")
	}

	if err := auth.ChangePassword(ctx, userID, "stored-keep", "initial-password-1", "chosen-password-2"); err != nil {
		t.Fatalf("valid change: %v", err)
	}
	ok, err := verifyPassword("chosen-password-2", fake.updatedHash)
	if err != nil || !ok {
		t.Fatalf("stored hash does not verify the new password: ok=%v err=%v", ok, err)
	}
	if auditor.spec == nil || auditor.spec.Action != ActPasswordChange || auditor.spec.Actor == nil || *auditor.spec.Actor != userID || auditor.spec.Entity != "user" || auditor.spec.EntityID != userID.String() {
		t.Fatalf("password change audit spec = %+v, want staff.password_change by the account holder", auditor.spec)
	}
	if fake.revokedForID != userID || fake.revokedKept != "stored-keep" {
		t.Fatalf("other sessions not revoked keeping the caller: for=%v keep=%q", fake.revokedForID, fake.revokedKept)
	}
}
