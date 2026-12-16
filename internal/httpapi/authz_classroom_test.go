package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/realtime"
	"github.com/warwick/checkin/internal/service"
)

// SEC-001 attacker-seat tests: a home-only staff session (the seeded
// Tester role) must be refused on the classroom surface, a
// class_attendance session must succeed, and student phones (the student
// login credential) must ride only to PermStudent consumers.

type authzRoom struct{ roomSvc }

func (authzRoom) State(context.Context, int64) (service.RoomView, error) {
	return service.RoomView{}, nil
}
func (authzRoom) Open(context.Context, int64, domain.User) (service.RoomView, error) {
	return service.RoomView{}, nil
}
func (authzRoom) Close(context.Context, int64, domain.User) error { return nil }
func (authzRoom) Rotate(context.Context, int64, domain.User) (service.QRPayload, error) {
	return service.QRPayload{}, nil
}
func (authzRoom) Pause(context.Context, int64, domain.User) error { return nil }
func (authzRoom) Restart(context.Context, int64, domain.User) (service.QRPayload, error) {
	return service.QRPayload{}, nil
}

type authzLedger struct{ ledgerWriter }

func (authzLedger) AwardClassWithOperation(context.Context, int64, uuid.UUID, int32, domain.User, uuid.UUID) (service.Result, error) {
	return service.Result{Balance: 7}, nil
}
func (authzLedger) Correct(context.Context, int64, string, domain.User) (service.Result, error) {
	return service.Result{Balance: 7}, nil
}

type authzCheckIn struct{ checkInSvc }

func (authzCheckIn) Manual(context.Context, int64, uuid.UUID, string, domain.User) error { return nil }
func (authzCheckIn) Undo(context.Context, int64, uuid.UUID, domain.User) error           { return nil }

type authzAbsences struct{ absencesSvc }

func (authzAbsences) Report(context.Context, int64) (service.AbsenceReport, error) {
	return service.AbsenceReport{}, nil
}
func (authzAbsences) Note(context.Context, int64, uuid.UUID, string, domain.User) error { return nil }

func authzStudents() []domain.Student {
	crypto := service.TestPhoneCrypto()
	phoneEnc, _ := crypto.Encrypt("0810000567")
	parentEnc, _ := crypto.Encrypt("0820000567")
	return []domain.Student{{
		ID: uuid.MustParse("33333333-3333-3333-3333-333333333333"), WCode: "W240567",
		FullName: "Payton Rodboon", PhoneHash: crypto.Hash("0810000567"), ParentPhoneHash: crypto.Hash("0820000567"),
		PhoneEnc: phoneEnc, ParentPhoneEnc: parentEnc, IsActive: true,
	}}
}

type authzCatalog struct{ catalogSvc }

func (authzCatalog) Students(context.Context, string, int, *domain.Page) ([]domain.Student, error) {
	return authzStudents(), nil
}

type authzAdminCourses struct{ adminCoursesSvc }

func (authzAdminCourses) EnrolledStudents(context.Context, int64) ([]domain.Student, error) {
	return authzStudents(), nil
}

type authzPoints struct{ pointsSvc }

type authzAdminStaff struct{ adminStaffSvc }

func (authzPoints) Balances(context.Context, string, int, *domain.Page) ([]domain.Student, error) {
	return authzStudents(), nil
}
func (authzPoints) BulkAdjustByPreset(context.Context, int64, []string, domain.User, uuid.UUID) (service.BulkAdjustResult, error) {
	return service.BulkAdjustResult{}, nil
}

func authzTestUser(id string, mustChange bool, perms ...domain.Permission) domain.User {
	return domain.User{
		ID: uuid.MustParse(id), Email: "authz@test.local", FullName: "Authz Probe", IsActive: true,
		MustChangePassword: mustChange,
		Role:               domain.Role{Name: "Probe", Permissions: perms},
	}
}

func authzRouter() http.Handler { return authzRouterEnv("dev") }

func authzRouterEnv(env string) http.Handler {
	auth := &fakeAuth{bySession: map[string]fakeAuthResult{
		"tester-token":        {authzTestUser("44444444-4444-4444-4444-444444444444", false, domain.PermHome), "csrf-token", "stored-tester"},
		"teacher-token":       {authzTestUser("55555555-5555-5555-5555-555555555555", false, domain.PermHome, domain.PermClassAttendance), "csrf-token", "stored-teacher"},
		"course-token":        {authzTestUser("66666666-6666-6666-6666-666666666666", false, domain.PermCourse), "csrf-token", "stored-course"},
		"editor-token":        {authzTestUser("77777777-7777-7777-7777-777777777777", false, domain.PermStudent, domain.PermCourse), "csrf-token", "stored-editor"},
		"points-token":        {authzTestUser("88888888-8888-8888-8888-888888888888", false, domain.PermPoint), "csrf-token", "stored-points"},
		"points-editor-token": {authzTestUser("99999999-9999-9999-9999-999999999999", false, domain.PermPoint, domain.PermStudent), "csrf-token", "stored-points-editor"},
		"mustchange-token":    {authzTestUser("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", true, domain.AllPermissions...), "csrf-token", "stored-mustchange"},
	}}
	adminUser := authzTestUser("cccccccc-cccc-cccc-cccc-cccccccccccc", false, domain.AllPermissions...)
	auth.bySession["admin-token"] = fakeAuthResult{adminUser, "csrf-token", "stored-admin"}
	auth.signInSession = service.Session{ID: "login-token", CSRFToken: "login-csrf", ExpiresAt: time.Now().Add(time.Hour), User: authzTestUser("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", false, domain.AllPermissions...)}
	return (&Server{
		Config:       &config.Config{Env: env},
		Log:          slog.New(slog.NewTextHandler(io.Discard, nil)),
		Auth:         auth,
		Room:         authzRoom{},
		Ledger:       authzLedger{},
		CheckIn:      authzCheckIn{},
		Absences:     authzAbsences{},
		Catalog:      authzCatalog{},
		AdminCourses: authzAdminCourses{},
		Points:       authzPoints{},
		Hub:          realtime.NewHub(),
		Media:        authzMedia{},
		AdminStaff:   authzAdminStaff{},
		PhoneCrypto:  service.TestPhoneCrypto(),
		Migration:    &fakeMigration{},
	}).Router()
}

func authzRequest(t *testing.T, router http.Handler, token, method, path, body string, cancelled bool) *httptest.ResponseRecorder {
	t.Helper()
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rdr)
	req.AddCookie(&http.Cookie{Name: "sid", Value: token})
	req.Header.Set("X-CSRF-Token", "csrf-token")
	if cancelled {
		ctx, cancel := context.WithCancel(req.Context())
		cancel()
		req = req.WithContext(ctx)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestClassroomRoutesRefuseHomeOnlySession(t *testing.T) {
	router := authzRouter()
	studentID := "33333333-3333-3333-3333-333333333333"
	cases := []struct {
		name, method, path, body string
		wantOK                   int
		cancelled                bool
	}{
		{"room state", http.MethodGet, "/api/v1/sessions/1", "", http.StatusOK, false},
		{"open room", http.MethodPost, "/api/v1/sessions/1/open", "", http.StatusOK, false},
		{"close room", http.MethodPost, "/api/v1/sessions/1/close", "", http.StatusNoContent, false},
		{"rotate qr", http.MethodPost, "/api/v1/sessions/1/qr/rotate", "", http.StatusOK, false},
		{"pause qr", http.MethodPost, "/api/v1/sessions/1/qr/pause", "", http.StatusNoContent, false},
		{"restart qr", http.MethodPost, "/api/v1/sessions/1/qr/restart", "", http.StatusOK, false},
		{"roster stream", http.MethodGet, "/api/v1/sessions/1/stream", "", http.StatusOK, true},
		{"award points", http.MethodPost, "/api/v1/sessions/1/awards", `{"student_id":"` + studentID + `","points":1}`, http.StatusCreated, false},
		{"correct award", http.MethodPost, "/api/v1/awards/9/correct", `{"reason":"fix"}`, http.StatusCreated, false},
		{"absence report", http.MethodGet, "/api/v1/sessions/1/absences", "", http.StatusOK, false},
		{"absence csv", http.MethodGet, "/api/v1/sessions/1/absences.csv", "", http.StatusOK, false},
		{"manual check-in", http.MethodPost, "/api/v1/sessions/1/checkins/manual", `{"student_id":"` + studentID + `","note":"with teacher"}`, http.StatusCreated, false},
		{"undo manual check-in", http.MethodDelete, "/api/v1/sessions/1/checkins/" + studentID, "", http.StatusNoContent, false},
		{"absence note", http.MethodPut, "/api/v1/sessions/1/absences/" + studentID, `{"note":"sick"}`, http.StatusOK, false},
	}
	for _, tc := range cases {
		rec := authzRequest(t, router, "tester-token", tc.method, tc.path, tc.body, tc.cancelled)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: home-only session got %d, want 403 (body: %s)", tc.name, rec.Code, rec.Body.String())
		}
		rec = authzRequest(t, router, "teacher-token", tc.method, tc.path, tc.body, tc.cancelled)
		if rec.Code != tc.wantOK {
			t.Errorf("%s: class_attendance session got %d, want %d (body: %s)", tc.name, rec.Code, tc.wantOK, rec.Body.String())
		}
	}
}

func TestStudentPhonesFieldLevelGate(t *testing.T) {
	router := authzRouter()
	const phone, parentPhone = "0810000567", "0820000567"
	cases := []struct {
		name, token, path string
		wantStatus        int
		wantPhones        bool
	}{
		{"students list home-only refused", "tester-token", "/api/v1/students", http.StatusForbidden, false},
		{"students list course-only redacted", "course-token", "/api/v1/students", http.StatusOK, false},
		{"students list editor keeps phones", "editor-token", "/api/v1/students", http.StatusOK, true},
		{"enrollments course-only redacted", "course-token", "/api/v1/courses/1/enrollments", http.StatusOK, false},
		{"enrollments editor keeps phones", "editor-token", "/api/v1/courses/1/enrollments", http.StatusOK, true},
		{"balances point-only redacted", "points-token", "/api/v1/points/balances", http.StatusOK, false},
		{"balances point+student keeps phones", "points-editor-token", "/api/v1/points/balances", http.StatusOK, true},
	}
	for _, tc := range cases {
		rec := authzRequest(t, router, tc.token, http.MethodGet, tc.path, "", false)
		if rec.Code != tc.wantStatus {
			t.Errorf("%s: got %d, want %d (body: %s)", tc.name, rec.Code, tc.wantStatus, rec.Body.String())
			continue
		}
		body := rec.Body.String()
		// SEC-002 masked display: PermStudent sees the masked suffix only,
		// never full digits; everyone else sees neither.
		hasPhones := strings.Contains(body, "\u2022\u2022\u2022\u2022")
		if strings.Contains(body, phone) || strings.Contains(body, parentPhone) {
			t.Errorf("%s: full phone digits leaked (body: %s)", tc.name, body)
		}
		if tc.wantPhones && !hasPhones {
			t.Errorf("%s: PermStudent consumer lost the phone round-trip (body: %s)", tc.name, body)
		}
		if !tc.wantPhones && hasPhones {
			t.Errorf("%s: phone values leaked to a non-PermStudent consumer (body: %s)", tc.name, body)
		}
		if !tc.wantPhones && tc.wantStatus == http.StatusOK && strings.Contains(body, `"phone"`) {
			t.Errorf("%s: redacted row still carries a phone field (body: %s)", tc.name, body)
		}
	}
}

func TestMustChangeSessionIsRestricted(t *testing.T) {
	router := authzRouter()
	rec := authzRequest(t, router, "mustchange-token", http.MethodGet, "/api/v1/courses", "", false)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "PASSWORD_CHANGE_REQUIRED") {
		t.Errorf("must-change session on ordinary route: got %d (%s), want 403 PASSWORD_CHANGE_REQUIRED", rec.Code, rec.Body.String())
	}
	rec = authzRequest(t, router, "mustchange-token", http.MethodGet, "/api/v1/auth/me", "", false)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"must_change_password":true`) {
		t.Errorf("must-change session on /auth/me: got %d (%s), want 200 flagging must-change", rec.Code, rec.Body.String())
	}
	rec = authzRequest(t, router, "mustchange-token", http.MethodPost, "/api/v1/auth/password/change", `{"current_password":"initial-password-1","new_password":"chosen-password-2"}`, false)
	if rec.Code != http.StatusNoContent {
		t.Errorf("must-change session on password change: got %d (%s), want 204", rec.Code, rec.Body.String())
	}
	rec = authzRequest(t, router, "teacher-token", http.MethodGet, "/api/v1/auth/me", "", false)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "must_change_password") {
		t.Errorf("ordinary session /auth/me: got %d (%s), want 200 without the flag", rec.Code, rec.Body.String())
	}
}
