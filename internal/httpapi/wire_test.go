package httpapi

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
)

// clientTypes is the payload the wire sends and the type the client declares
// for it. Every key the client declares must exist on the wire: a key that does
// not is a field that silently reads undefined, which is how the staff role
// select came to submit an empty role id and the absence row came to promise a
// checked_in it was never sent.
// clientType pairs one payload with the client's declaration of it.
type clientType struct {
	payload any
	name    string
}

var clientTypes = []clientType{
	{meResponse{}, "Me"},
	{courseResponse{}, "CourseRow"},
	{courseListResponse{}, "CourseList"},
	{service.TeacherOption{}, "TeacherOption"},
	{service.CourseCampaignLinks{}, "CourseCampaignLinks"},
	{sessionResponse{}, "Session"},
	{domain.Campaign{}, "Campaign"},
	{studentResponse{}, "Student"},
	{service.QRPayload{}, "QR"},
	{rosterResponse{}, "RosterEntry"},
	{roomResponse{}, "Room"},
	{ledgerResponse{}, "Ledger"},
	{absenceRow{}, "Absence"},
	{absenceListResponse{}, "AbsenceReport"},
	{checkInInfoResponse{}, "CheckInInfo"},
	{publicCheckInResponse{}, "PublicCheckIn"},
	{rewardRow{}, "Reward"},
	{redemptionRow{}, "Redemption"},
	{redemptionListResponse{}, "RedemptionsPage"},
	{deliverResponse{}, "BulkOutcome"},
	{domain.Role{}, "RoleRow"},
	{roleListResponse{}, "RoleList"},
	{studentRow{}, "StudentIdentity"},
	{studentRewardRow{}, "StudentReward"},
	{catalogueResponse{}, "StudentCatalogue"},
	{bagRow{}, "StudentBagRow"},
	{service.SessionState{}, "StudentSessionState"},
	{profileResponse{}, "StudentProfile"},
	{service.Class{}, "StudentClass"},
	{homeResponse{}, "StudentHome"},
	{auditRow{}, "AuditEntry"},
	{sessionRow{}, "MySession"},
	{ledgerRow{}, "LedgerEntry"},
	{service.BulkFailure{}, "BulkFailure"},
	{service.StaffView{}, "StaffRow"},
	{movementRow{}, "MovementEntry"},
	{presetRow{}, "AdjustmentPreset"},
	{mediaResponse{}, "MediaUpload"},
	{service.ImportResult{}, "ImportResult"},
	{service.EntityDiffView{}, "MigrationEntityCount"},
	{service.QuarantineView{}, "MigrationQuarantine"},
	{service.SyncReportView{}, "MigrationReport"},
	{service.UploadReportView{}, "MigrationUpload"},
	{service.ApplyEntityView{}, "MigrationApplyEntity"},
	{service.ApplyResultView{}, "MigrationApply"},
	{syncJobResponse{}, "SyncJob"},
	{service.JobHistoryView{}, "MigrationJob"},
	{migrationJobsResponse{}, "MigrationJobs"},
	{service.HarvestStatsView{}, "HarvestStats"},
}

// TestClientKeysExistOnTheWire checks both directions: every key the client
// reads must be a key the server writes (the direction that breaks a screen
// with undefined values), and every key the server writes must be a key the
// client declares (the direction that lets the client's model of a payload
// silently fall behind the wire). A Go field the client genuinely ignores
// must be declared on the client type, so the ignore is visible in review.
func TestClientKeysExistOnTheWire(t *testing.T) {
	source, err := os.ReadFile("../../web/src/shared/api/types.ts")
	if err != nil {
		t.Fatalf("read types.ts: %v", err)
	}
	types := parseClientTypes(t, string(source))

	for _, c := range clientTypes {
		want, ok := types[c.name]
		if !ok {
			t.Errorf("%T is declared as %s, which types.ts does not define", c.payload, c.name)
			continue
		}
		got := jsonKeys(reflect.TypeOf(c.payload))
		for key := range want {
			if !got[key] {
				t.Errorf("%T sends no %q, but the client's %s reads it", c.payload, key, c.name)
			}
		}
		for key := range got {
			if !want[key] {
				t.Errorf("%T sends %q, but the client's %s does not declare it", c.payload, key, c.name)
			}
		}
	}
}

// TestHandlersEncodeTheWireTypes keeps the inline map out of the handlers: a
// response shape belongs in wire.go, where the test above can see it.
func TestHandlersEncodeTheWireTypes(t *testing.T) {
	for _, name := range []string{"handlers.go", "admin.go", "student.go"} {
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if strings.Contains(string(source), "map[string]any{") {
			t.Errorf("%s encodes an inline map; declare it in wire.go instead", name)
		}
	}
}

// jsonKeys is the set of field names a payload's tags put on the wire.
func jsonKeys(t reflect.Type) map[string]bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	keys := make(map[string]bool, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name != "" && name != "-" {
			keys[name] = true
		}
	}
	return keys
}

var (
	blockType = regexp.MustCompile(`(?s)export type (\w+) = \{\n(.*?)\n\}`)
	blockKey  = regexp.MustCompile(`(?m)^\s{2}(\w+)\??:`)
	lineType  = regexp.MustCompile(`export type (\w+) = \{ ([^}]*?) \}`)
)

// parseClientTypes reads the hand-written DTOs. It knows the two shapes they
// are written in, a multi-line object and a one-line one, and nothing else;
// an intersection is not a payload and is skipped.
func parseClientTypes(t *testing.T, source string) map[string]map[string]bool {
	t.Helper()
	out := make(map[string]map[string]bool)

	for _, m := range blockType.FindAllStringSubmatch(source, -1) {
		keys := make(map[string]bool)
		for _, k := range blockKey.FindAllStringSubmatch(m[2], -1) {
			keys[k[1]] = true
		}
		out[m[1]] = keys
	}
	for _, m := range lineType.FindAllStringSubmatch(source, -1) {
		keys := make(map[string]bool)
		for _, part := range strings.Split(m[2], ";") {
			name, _, ok := strings.Cut(strings.TrimSpace(part), ":")
			if !ok {
				continue
			}
			keys[strings.TrimSuffix(strings.TrimSpace(name), "?")] = true
		}
		out[m[1]] = keys
	}
	return out
}

func TestCatalogueWirePerClassPoints(t *testing.T) {
	raw, err := json.Marshal(toCatalogue(service.Catalogue{
		Balance:        5,
		PerClassPoints: 10,
		Rewards:        []service.CatalogueReward{{ID: 1, Name: "Reward", Points: 10}},
	}))
	if err != nil {
		t.Fatalf("marshal catalogue: %v", err)
	}
	if !strings.Contains(string(raw), `"per_class_points":10`) {
		t.Fatalf("catalogue wire: got %s, want per_class_points 10", raw)
	}
}

func TestProfileWireCollectionWords(t *testing.T) {
	raw, err := json.Marshal(toProfile(service.Profile{}, "the front office", "9:00-17:00"))
	if err != nil {
		t.Fatalf("marshal profile: %v", err)
	}
	if !strings.Contains(string(raw), `"collection_place":"the front office"`) || !strings.Contains(string(raw), `"collection_hours":"9:00-17:00"`) {
		t.Fatalf("profile wire: got %s, want collection words", raw)
	}
	raw, err = json.Marshal(toProfile(service.Profile{}, "", ""))
	if err != nil {
		t.Fatalf("marshal empty profile: %v", err)
	}
	if strings.Contains(string(raw), "collection_") {
		t.Fatalf("unset collection config must be omitted, got %s", raw)
	}
}
