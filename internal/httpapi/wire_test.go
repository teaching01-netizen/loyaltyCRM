package httpapi

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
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
	{teacherRow{}, "TeacherOption"},
	{courseCampaignsResponse{}, "CourseCampaignLinks"},
	{sessionResponse{}, "Session"},
	{campaignResponse{}, "Campaign"},
	{studentResponse{}, "Student"},
	{qrResponse{}, "QR"},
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
	{roleResponse{}, "RoleRow"},
	{roleListResponse{}, "RoleList"},
	{studentRow{}, "StudentIdentity"},
	{studentRewardRow{}, "StudentReward"},
	{catalogueResponse{}, "StudentCatalogue"},
	{bagRow{}, "StudentBagRow"},
	{sessionStateRow{}, "StudentSessionState"},
	{profileResponse{}, "StudentProfile"},
	{classRow{}, "StudentClass"},
	{homeResponse{}, "StudentHome"},
	{auditRow{}, "AuditEntry"},
	{sessionRow{}, "MySession"},
	{ledgerRow{}, "LedgerEntry"},
	{bulkFailure{}, "BulkFailure"},
}

// TestClientKeysExistOnTheWire checks one direction only, the one that breaks a
// screen: every key the client reads must be a key the server writes. The other
// direction is allowed, because a payload may carry an id the client ignores.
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
