package httpapi

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/legacy"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// Embedded-interface stubs for the consumer interfaces in server.go. Only
// the methods a converted test actually drives are overridden; any other
// call panics on the nil embedded interface, loudly and on purpose: a
// converted test must never silently pass through behaviour it did not
// stub. The semantics these fakes skip (password verification, session
// storage, role mapping from the database) stay covered by the service
// and store suites; permission strings stay covered by routes_test.go.

type fakeAuthResult struct {
	user   domain.User
	csrf   string
	stored string
}

type fakeAuth struct {
	authSvc
	bySession         map[string]fakeAuthResult
	changePasswordErr error
	signInSession     service.Session
	signInErr         error
}

func (f *fakeAuth) SignOut(_ context.Context, _ string) error { return nil }

func (f *fakeAuth) SignIn(_ context.Context, _, _, _, _ string) (service.Session, error) {
	return f.signInSession, f.signInErr
}

func (f *fakeAuth) ChangePassword(_ context.Context, _ uuid.UUID, _, _, _ string) error {
	return f.changePasswordErr
}

func (f *fakeAuth) Authenticate(_ context.Context, sessionID string) (domain.User, string, string, error) {
	r, ok := f.bySession[sessionID]
	if !ok {
		return domain.User{}, "", "", errs.Unauthenticated()
	}
	return r.user, r.csrf, r.stored, nil
}

// fakeCapability resolves any token to its canned student, deriving the
// CSRF token exactly as production Capability.Resolve does
// (StudentCSRFToken over the stored hash), so middleware assertions keep
// their meaning without a database row behind the session.
type fakeCapability struct {
	kind string
	capabilitySvc
	student       domain.Student
	loginSessions []store.LoginSessionRow
	revokedLogin  string
	revokeLoginOK bool
}

func (f *fakeCapability) LoginSessions(context.Context, uuid.UUID) ([]store.LoginSessionRow, error) {
	return f.loginSessions, nil
}

func (f *fakeCapability) RevokeLoginSession(_ context.Context, _ uuid.UUID, hash string) (bool, error) {
	f.revokedLogin = hash
	return f.revokeLoginOK, nil
}

func (f *fakeCapability) Resolve(_ context.Context, token string) (service.Resolved, error) {
	return service.Resolved{
		Kind: f.kind, Student: f.student,
		CSRFToken: service.StudentCSRFToken(store.HashToken(token)),
	}, nil
}

type fakeLedgerWriter struct {
	ledgerWriter
	redeemErr error
}

func (f *fakeLedgerWriter) Redeem(_ context.Context, _ uuid.UUID, _ int64, _ *int32) (service.Redeemed, error) {
	return service.Redeemed{}, f.redeemErr
}

type fakeMigration struct {
	MigrationService
	jobsConfigured    bool
	rebuildConfigured bool
	fullSyncErr       error
}

func (f *fakeMigration) ExportBundle(_ context.Context, _, _ time.Time, fromLabel, toLabel string, _ domain.User) ([]byte, service.BundleManifest, error) {
	return legacy.BuildBundleZip(map[string][][]string{}, time.Now().UTC(), service.BundleRange{
		From: fromLabel,
		To:   toLabel,
	})
}

func (f *fakeMigration) Jobs(_ context.Context, _ int, _ string, _ *domain.Page) ([]service.JobHistoryView, bool, error) {
	return nil, f.jobsConfigured, nil
}

func (f *fakeMigration) FullSyncConfigured() bool { return f.rebuildConfigured }

func (f *fakeMigration) StageBundle(context.Context, []byte, domain.User) (service.UploadReportView, error) {
	return service.UploadReportView{}, nil
}
func (f *fakeMigration) ApplyBundle(context.Context, uuid.UUID, domain.User) (service.ApplyResultView, error) {
	return service.ApplyResultView{}, nil
}
func (f *fakeMigration) StartSync(context.Context, uuid.UUID) (int64, error) { return 7, nil }
func (f *fakeMigration) GetSyncJob(context.Context, int64) (service.SyncJobView, error) {
	return service.SyncJobView{}, nil
}
func (f *fakeMigration) ApplySync(context.Context, int64, uuid.UUID) (service.ApplyResultView, error) {
	return service.ApplyResultView{}, nil
}
func (f *fakeMigration) StartFullSync(_ context.Context, _ uuid.UUID) (int64, error) {
	if f.fullSyncErr != nil {
		return 0, f.fullSyncErr
	}
	return 1, nil
}

func fakeAdminUser() domain.User {
	return domain.User{
		ID:       uuid.MustParse("11111111-1111-1111-1111-111111111111"),
		Email:    "admin@test.local",
		FullName: "Fake Admin",
		IsActive: true,
		Role:     domain.Role{Name: "Administrator", Permissions: domain.AllPermissions},
	}
}

func fakeTeacherUser() domain.User {
	perms := []domain.Permission{}
	for _, p := range domain.AllPermissions {
		if p != domain.PermAdministrator {
			perms = append(perms, p)
		}
	}
	return domain.User{
		ID:       uuid.MustParse("22222222-2222-2222-2222-222222222222"),
		Email:    "teacher@test.local",
		FullName: "Fake Teacher",
		IsActive: true,
		Role:     domain.Role{Name: "Teacher", Permissions: perms},
	}
}
