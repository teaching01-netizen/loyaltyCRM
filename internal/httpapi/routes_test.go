package httpapi

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/domain"
)

// testRouter builds a router whose handlers are never called: mounting only
// registers them, so the nil services in Server are enough. A handler that needed
// one to be constructed would fail here, which is the point.
func testRouter(t *testing.T) chi.Routes {
	t.Helper()
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	handler := (&Server{Config: &config.Config{}, Log: log}).Router()
	routes, ok := handler.(chi.Routes)
	if !ok {
		t.Fatalf("router is %T, not chi.Routes", handler)
	}
	return routes
}

// The routes the API serves. This list is the contract: a route added, removed
// or moved fails, so the tables in routes.go and the router built from them
// cannot drift apart without somebody editing both.
var documentedRoutes = []string{
	"DELETE /api/v1/account/sessions/{sessionID}",
	"DELETE /api/v1/checkin/{token}/redemptions/{redemptionID}",
	"DELETE /api/v1/student/redemptions/{redemptionID}",
	"DELETE /api/v1/courses/{courseID}/enrollments/{studentID}",
	"DELETE /api/v1/points/presets/{presetID}",
	"DELETE /api/v1/roles/{roleID}",
	"DELETE /api/v1/sessions/{sessionID}/checkins/{studentID}",
	"GET /api/v1/account/sessions",
	"GET /api/v1/audit",
	"GET /api/v1/audit/actions",
	"GET /api/v1/auth/me",
	"GET /api/v1/campaigns",
	"GET /api/v1/campaigns/{campaignID}/recipients",
	"GET /api/v1/checkin/{token}/",
	"GET /api/v1/checkin/{token}/me",
	"GET /api/v1/checkin/{token}/rewards",
	"GET /api/v1/courses",
	"GET /api/v1/courses/{courseID}",
	"GET /api/v1/courses/{courseID}/campaigns",
	"GET /api/v1/courses/{courseID}/enrollments",
	"GET /api/v1/redemptions",
	"GET /api/v1/media/{mediaID}",
	"GET /media/{mediaID}",
	"GET /api/v1/migration/jobs",
	"GET /api/v1/migration/sync/{jobID}",
	"GET /api/v1/points/balances",
	"GET /api/v1/points/balances.csv",
	"GET /api/v1/points/movement",
	"GET /api/v1/points/movement.csv",
	"GET /api/v1/points/presets",
	"GET /api/v1/points/presets/import-template",
	"GET /api/v1/redemptions.csv",
	"GET /api/v1/templates/{kind}",
	"GET /api/v1/rewards",
	"GET /api/v1/roles",
	"GET /api/v1/sessions/{sessionID}",
	"GET /api/v1/sessions/{sessionID}/absences",
	"GET /api/v1/sessions/{sessionID}/absences.csv",
	"GET /api/v1/sessions/{sessionID}/stream",
	"GET /api/v1/staff",
	"DELETE /api/v1/student/devices/{sessionID}",
	"GET /api/v1/student/bag",
	"GET /api/v1/student/devices",
	"GET /api/v1/student/courses/{courseId}",
	"GET /api/v1/student/me",
	"GET /api/v1/student/rewards",
	"GET /api/v1/students",
	"GET /api/v1/students/{studentID}/ledger",
	"GET /api/v1/students/{studentID}/ledger.csv",
	"GET /api/v1/teachers",
	"GET /healthz",
	"GET /readyz",
	"PATCH /api/v1/courses/{courseID}",
	"PATCH /api/v1/staff/{userID}",
	"POST /api/v1/auth/login",
	"POST /api/v1/auth/password/change",
	"POST /api/v1/auth/logout",
	"POST /api/v1/awards/{entryID}/correct",
	"POST /api/v1/campaigns",
	"POST /api/v1/campaigns/{campaignID}/awards",
	"POST /api/v1/checkin/{token}/",
	"POST /api/v1/checkin/{token}/identify",
	"POST /api/v1/checkin/{token}/redeem",
	"POST /api/v1/checkin/{token}/scan",
	"POST /api/v1/checkin/{token}/signout",
	"POST /api/v1/courses",
	"POST /api/v1/courses/{courseID}/enrollments",
	"POST /api/v1/imports/campaign-awards",
	"POST /api/v1/imports/campaigns",
	"POST /api/v1/imports/courses",
	"POST /api/v1/imports/enrollments",
	"POST /api/v1/imports/students",
	"POST /api/v1/media",
	"POST /api/v1/migration/export",
	"GET /api/v1/migration/schedule",
	"POST /api/v1/migration/schedule",
	"POST /api/v1/migration/connection",
	"POST /api/v1/migration/sync/{jobID}/cancel",
	"POST /api/v1/migration/full-sync",
	"POST /api/v1/migration/full-sync/{jobID}/review",
	"POST /api/v1/migration/full-sync/{jobID}/apply",
	"POST /api/v1/migration/sync",
	"POST /api/v1/migration/sync/{jobID}/apply",
	"POST /api/v1/migration/upload",
	"POST /api/v1/migration/upload/{uploadID}/apply",
	"POST /api/v1/points/presets",
	"POST /api/v1/points/presets/{presetID}/adjustments/import",
	"POST /api/v1/roles",
	"POST /api/v1/redemptions/deliver",
	"POST /api/v1/redemptions/{redemptionID}/reject",
	"POST /api/v1/rewards",
	"POST /api/v1/sessions/{sessionID}/awards",
	"POST /api/v1/sessions/{sessionID}/checkins/manual",
	"POST /api/v1/sessions/{sessionID}/close",
	"POST /api/v1/sessions/{sessionID}/open",
	"POST /api/v1/sessions/{sessionID}/qr/pause",
	"POST /api/v1/sessions/{sessionID}/qr/restart",
	"POST /api/v1/sessions/{sessionID}/qr/rotate",
	"DELETE /api/v1/staff/{userID}/sessions",
	"DELETE /api/v1/staff/{userID}/sessions/{sessionID}",
	"GET /api/v1/staff/{userID}/sessions",
	"POST /api/v1/staff",
	"POST /api/v1/student/login",
	"POST /api/v1/student/redeem",
	"POST /api/v1/student/logout",
	"POST /api/v1/students",
	"POST /api/v1/students/{studentID}/adjustments",
	"POST /api/v1/students/{studentID}/reactivate",
	"POST /api/v1/students/{studentID}/terminate",
	"PUT /api/v1/campaigns/{campaignID}",
	"PUT /api/v1/courses/{courseID}",
	"PUT /api/v1/rewards/{rewardID}",
	"PUT /api/v1/roles/{roleID}",
	"PUT /api/v1/sessions/{sessionID}/absences/{studentID}",
	"PUT /api/v1/students/{studentID}",
}

// TestRoutesAreMountedOnce builds the router. mount panics on a duplicate
// method and pattern, which chi's own registration accepts silently: the later
// handler replaces the earlier one, including its permission.
func TestRoutesAreMountedOnce(t *testing.T) {
	testRouter(t)
}

// TestRoutesMatchTheTable walks the built router against the list above.
func TestRoutesMatchTheTable(t *testing.T) {
	var got []string
	err := chi.Walk(testRouter(t),
		func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			got = append(got, method+" "+route)
			return nil
		})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}

	slices.Sort(got)
	want := slices.Clone(documentedRoutes)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("routes differ from the table\n got: %v\nwant: %v", got, want)
	}
}

// TestCampaignAwardTakesCampaignPermission is the regression this table
// exists for: the route was registered twice and the second gate won, so a
// teacher with only the campaign permission lost the sheet the sidebar offered.
func TestCampaignAwardTakesCampaignPermission(t *testing.T) {
	for _, ro := range (&Server{}).staffRoutes() {
		if ro.method != http.MethodPost || ro.pattern != "/campaigns/{campaignID}/awards" {
			continue
		}
		if ro.permission != domain.PermCampaign {
			t.Fatalf("the campaign award takes %q, not the campaign permission", ro.permission)
		}
		return
	}
	t.Fatal("the campaign award route is not in the staff table")
}

// TestClassroomRoutesTakeClassAttendancePermission is the SEC-001
// regression: the whole classroom surface (room lifecycle, QR, stream,
// awards, corrections, manual check-in, absences) must carry the
// class_attendance permission, never merely a staff session.
func TestClassroomRoutesTakeClassAttendancePermission(t *testing.T) {
	want := map[string]bool{
		"GET /sessions/{sessionID}":                         true,
		"POST /sessions/{sessionID}/open":                   true,
		"POST /sessions/{sessionID}/close":                  true,
		"POST /sessions/{sessionID}/qr/rotate":              true,
		"POST /sessions/{sessionID}/qr/pause":               true,
		"POST /sessions/{sessionID}/qr/restart":             true,
		"GET /sessions/{sessionID}/stream":                  true,
		"POST /sessions/{sessionID}/awards":                 true,
		"POST /awards/{entryID}/correct":                    true,
		"GET /sessions/{sessionID}/absences":                true,
		"GET /sessions/{sessionID}/absences.csv":            true,
		"POST /sessions/{sessionID}/checkins/manual":        true,
		"DELETE /sessions/{sessionID}/checkins/{studentID}": true,
		"PUT /sessions/{sessionID}/absences/{studentID}":    true,
	}
	for _, ro := range (&Server{}).staffRoutes() {
		key := ro.method + " " + ro.pattern
		if !want[key] {
			continue
		}
		if ro.permission != domain.PermClassAttendance {
			t.Errorf("classroom route %s takes %q, not PermClassAttendance", key, ro.permission)
		}
		delete(want, key)
	}
	for key := range want {
		t.Errorf("classroom route %s is not in the staff table", key)
	}
}

// staffRoutesWithoutPermission lists every staff route deliberately mounted
// with permission "". Scope is the staff group only (Server.staffRoutes, the
// same table TestCampaignAwardTakesCampaignPermission reads): walking the
// built router cannot see a route's permission, and student, public, health
// and auth routes are gated by their own session/token doors rather than a
// staff permission, so they are out of scope here. A staff route added with
// permission "" fails TestStaffRoutesWithoutPermissionAreAllowlisted until
// it is given a permission or listed here with a reason. Deliberately absent:
// the student ledger and adjustments, gated on domain.PermPoint (frozen
// authz decision, docs/superpowers/plans/2026-12-11-cleanup-contracts.md).
var staffRoutesWithoutPermission = map[string]string{
	"GET /courses":                         "course catalogue read for any staff session",
	"GET /courses/{courseID}":              "course read for any staff session",
	"POST /media":                          "handler checks the course-or-reward permission; either catalogue may upload",
	"GET /templates/{kind}":                "handler checks the per-kind import permission its import route carries",
	"GET /account/sessions":                "caller's own sessions only",
	"DELETE /account/sessions/{sessionID}": "revokes a caller's own session only",

	// SEC-001: the classroom surface takes PermClassAttendance in the table
	// (see TestClassroomRoutesTakeClassAttendancePermission); it is not
	// allowlisted here. The student search stays session-read because three
	// picker surfaces share it, so its gate is in the handler: accounts
	// with none of student/course/campaign are refused, and phone fields
	// are emitted only to PermStudent consumers.
	"GET /students": "picker search for student/course/campaign roles; handler refuses other scopes and redacts phones unless PermStudent",
}

// TestStaffRoutesWithoutPermissionAreAllowlisted fails when a staff route
// carries permission "" without a listed reason, and when an allowlist entry
// no longer matches a ""-permission staff route (it gained a permission or
// was removed, so the stale entry must go).
func TestStaffRoutesWithoutPermissionAreAllowlisted(t *testing.T) {
	seen := make(map[string]struct{})
	for _, ro := range (&Server{}).staffRoutes() {
		if ro.permission != "" {
			continue
		}
		key := ro.method + " " + ro.pattern
		seen[key] = struct{}{}
		reason, ok := staffRoutesWithoutPermission[key]
		if !ok {
			t.Errorf("staff route %s has no permission and is not allowlisted: give it a permission or list it in staffRoutesWithoutPermission with a reason", key)
			continue
		}
		if strings.TrimSpace(reason) == "" {
			t.Errorf("allowlisted staff route %s has no reason", key)
		}
	}
	for key := range staffRoutesWithoutPermission {
		if _, ok := seen[key]; !ok {
			t.Errorf("allowlist entry %s no longer matches a staff route with permission \"\"; remove it or re-check the route's permission", key)
		}
	}
}

// TestMethodNotAllowedSetsAllowHeader pins the 405 contract: a wrong-method
// request to a known path answers METHOD_NOT_ALLOWED and an Allow header
// naming the methods that path does accept, derived from the route table.
func TestMethodNotAllowedSetsAllowHeader(t *testing.T) {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	router := (&Server{Config: &config.Config{}, Log: log}).Router()
	cases := []struct {
		method, path, wantAllow string
	}{
		{http.MethodDelete, "/api/v1/auth/login", http.MethodPost},
		{http.MethodPost, "/healthz", http.MethodGet},
		{http.MethodDelete, "/api/v1/courses/123", http.MethodPatch},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s %s: status got %d, want 405 (body %s)", tc.method, tc.path, rec.Code, rec.Body)
		}
		if allow := rec.Header().Get("Allow"); !strings.Contains(allow, tc.wantAllow) {
			t.Fatalf("%s %s: Allow got %q, want it to contain %s", tc.method, tc.path, allow, tc.wantAllow)
		}
		if !strings.Contains(rec.Body.String(), "METHOD_NOT_ALLOWED") {
			t.Fatalf("%s %s: body got %s, want a METHOD_NOT_ALLOWED problem", tc.method, tc.path, rec.Body)
		}
	}
}
