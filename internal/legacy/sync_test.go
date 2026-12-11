package legacy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	gopath "path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/xlsx"
)

// A fake legacy site: form login redirecting to /admin/Home, DataTables
// POSTs answering from the request's start/length. Enough to prove the
// client contract (doc 09 test matrix: sync happy path against a fake).
func fakeLegacy(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/admin/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseForm(); err != nil || r.Form.Get("password") != "secret-pw" {
			http.Error(w, "bad login", http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, "/admin/Home", http.StatusFound)
	})
	mux.HandleFunc("/admin/Home", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("home"))
	})
	mux.HandleFunc("/admin/api/", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", 400)
			return
		}
		start, _ := strconv.Atoi(r.Form.Get("start"))
		length, _ := strconv.Atoi(r.Form.Get("length"))
		if length <= 0 {
			length = 500
		}
		end := start + length
		if end > 2 {
			end = 2
		}
		var data []any
		for i := start; i < end; i++ {
			data = append(data, map[string]any{"ADMIN_ID": "staff-guid-1", "ID": i})
		}
		if data == nil {
			data = []any{}
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"draw":1,"recordsTotal":2,"recordsFiltered":2,"data":%s}`, mustJSON(data))
	})
	return httptest.NewServer(mux)
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestLegacyLoginResolveAndHarvestLists(t *testing.T) {
	srv := fakeLegacy(t)
	defer srv.Close()
	cfg := service.MigrationConfig{OldSiteBaseURL: srv.URL, OldSiteUsername: "a@test.local", OldSitePassword: "secret-pw"}
	c, err := newLegacyClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	// Bogus password must fail without echoing the password anywhere.
	bad := cfg
	bad.OldSitePassword = "wrong-pw"
	bc, _ := newLegacyClient(bad)
	if err := bc.login(context.Background()); err == nil {
		t.Fatal("wrong password must fail login")
	} else if strings.Contains(err.Error(), "wrong-pw") {
		t.Fatal("login error must never contain the password (NFR-3)")
	}
	ctx := context.Background()
	if err := c.login(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.resolveSessionUserID(ctx); err != nil {
		t.Fatal(err)
	}
	if c.sessionUserID != "staff-guid-1" {
		t.Fatalf("session user = %q", c.sessionUserID)
	}
	out := t.TempDir()
	if err := c.harvestLists(ctx, out, nil); err != nil {
		t.Fatal(err)
	}
	for _, name := range legacySpecOrder {
		p := gopath.Join(out, name, "page-000000.json")
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected harvested page %s: %v", p, err)
		}
	}
	rows, err := readLakeListRows(out, "students")
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows = %d err=%v, want 2", len(rows), err)
	}
}

func TestParseHTMLForm(t *testing.T) {
	body := `<form>
<input type="hidden" name="ID" value="42">
<input type="text" name="FULL_NAME" value="Admin &amp; Co">
<input type="checkbox" name="IS_ACTIVE" checked>
<textarea name="DETAIL">hello &lt;world&gt;</textarea>
<select name="RoleID"><option value="1">Administrator</option><option value="2" selected>Teacher</option></select>
<img src="/theme/logo.png"><img src="/media/pic1.jpg">
</form>`
	fields, images := parseHTMLForm(body)
	if got := fields["FULL_NAME"][0].Value; got == nil || *got != "Admin & Co" {
		t.Fatalf("FULL_NAME = %v", got)
	}
	if fields["IS_ACTIVE"][0].Checked == nil || !*fields["IS_ACTIVE"][0].Checked {
		t.Fatal("IS_ACTIVE must be checked")
	}
	if got := fields["DETAIL"][0].Value; got == nil || *got != "hello <world>" {
		t.Fatalf("DETAIL = %v", got)
	}
	opts := fields["RoleID"][0].Options
	if len(opts) != 2 || opts[1].Value != "2" || !opts[1].Selected || opts[1].Text != "Teacher" {
		t.Fatalf("RoleID options = %+v", opts)
	}
	if len(images) != 1 || images[0] != "/media/pic1.jpg" {
		t.Fatalf("images = %v (theme logo must be filtered)", images)
	}
}

func writeListPage(t *testing.T, lake, name string, rows []map[string]any) {
	t.Helper()
	dir := gopath.Join(lake, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	page := map[string]any{"data": rows, "recordsTotal": len(rows), "draw": 1}
	b, _ := json.Marshal(page)
	if err := os.WriteFile(gopath.Join(dir, "page-000000.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeDetail(t *testing.T, lake, entity, key string, rec map[string]any) {
	t.Helper()
	p := detailPath(lake, entity, key)
	if err := os.MkdirAll(gopath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(rec)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func field(value string, checked bool) map[string]any {
	return map[string]any{"type": "text", "value": value, "checked": checked}
}

// A one-of-everything fixture lake: transform must emit one derived row per
// entity and classify the single movement as a campaign award (doc 09
// transform contract; parity with scripts/transform.py on the real lake is
// verified separately).
func TestTransformLakeFixture(t *testing.T) {
	lake := t.TempDir()
	staffGUID := "11111111-1111-4111-8111-111111111111"
	stuGUID := "22222222-2222-4222-8222-222222222222"
	writeListPage(t, lake, "roles", []map[string]any{{"ID": 1, "ROLE_NAME": "Administrator", "CREATE_DATE": "01/01/2021", "UPDATE_DATE": "01/01/2021", "CREATE_BY": "", "UPDATE_BY": ""}})
	writeDetail(t, lake, "roles", "1", map[string]any{
		"fields": map[string]any{},
		"permissions": []any{
			map[string]any{"value": 1, "checked": true},
			map[string]any{"value": 10, "checked": true},
		},
	})
	writeListPage(t, lake, "staff", []map[string]any{{"ADMIN_ID": staffGUID, "EMAIL": "Admin@Test.local", "ROLE_NAME": "Administrator", "CREATE_DATE": "01/01/2021", "UPDATE_DATE": "01/01/2021", "CREATE_BY": "", "UPDATE_BY": ""}})
	writeDetail(t, lake, "staff", staffGUID, map[string]any{"fields": map[string]any{
		"FULL_NAME": []any{field("Admin Name", false)},
		"IS_ACTIVE": []any{field("true", true)},
	}})
	writeListPage(t, lake, "campaigns", []map[string]any{{"ID": 5, "Name": "Join Bonus", "Type": 3, "Point": 50, "Limit": nil, "Active": true, "Code": "C1", "CREATE_DATE": "01/01/2021", "UPDATE_DATE": "01/01/2021"}})
	writeDetail(t, lake, "campaigns", "5", map[string]any{"fields": map[string]any{
		"POINT":         []any{field("50", false)},
		"IS_ACTIVE":     []any{field("true", true)},
		"CAMPAIGN_CODE": []any{field("C1", false)},
		"CAMPAIGN_NAME": []any{field("Join Bonus", false)},
		"CREATE_DATE":   []any{field("01/01/2021", false)},
		"CREATE_BY":     []any{field(staffGUID, false)},
	}})
	writeListPage(t, lake, "students", []map[string]any{{"StudentGuid": stuGUID, "StudentID": "W240001", "IsActive": true, "School": "X School", "MobilePhone": "0812345678", "ExpireDate": ""}})
	writeDetail(t, lake, "students", stuGUID, map[string]any{"fields": map[string]any{
		"STUDENT_ID":    []any{field("W240001", false)},
		"FIRST_NAME_EN": []any{field("Araya", false)},
		"LAST_NAME_EN":  []any{field("Example", false)},
		"SCHOOL_NAME":   []any{field("X School", false)},
		"PHONE":         []any{field("081-234-5678", false)},
		"CREATE_DATE":   []any{field("01/01/2026", false)},
	}})
	writeListPage(t, lake, "balances", []map[string]any{{"UserID": stuGUID, "StudentID": "W240001", "CurrentPoint": 50}})
	writeListPage(t, lake, "courses", []map[string]any{{"ID": 9, "Name": "Math", "StatusInt": 1, "Start": "01/01/2026", "End": "31/12/2026"}})
	writeDetail(t, lake, "courses", "9", map[string]any{
		"fields": map[string]any{
			"COURSE_NAME": []any{field("Math", false)},
			"IS_DELETE":   []any{field("false", false)},
			"STATUS":      []any{field("1", true)},
			"CREATE_DATE": []any{field("01/01/2026", false)},
		},
		"course_js": map[string]any{"teacher_id_js": staffGUID, "enroll": []any{}, "Attend": []any{}, "other": []any{}},
	})
	writeListPage(t, lake, "rewards", []map[string]any{{"RewardID": 7, "RewardName": "Sticker", "PointRedeem": 20, "StartDate": "01/01/2026", "EndDate": "31/12/2026", "Status": "Active", "Ordering": 1}})
	writeDetail(t, lake, "rewards", "7", map[string]any{"fields": map[string]any{
		"REWARD_NAME":  []any{field("Sticker", false)},
		"POINT_REDEEM": []any{field("20", false)},
	}})
	writeListPage(t, lake, "redemptions", []map[string]any{{"RedemptionID": 11, "UserID": stuGUID, "RewardID": 7, "RedemptionPoint": 20, "Status": 1, "RedemptionDate": "05/01/2026 10:00:00", "Reason": ""}})
	writeListPage(t, lake, "attendanceCourses", []map[string]any{})
	// enrollments detail
	ep := detailPath(lake, "enrollments", "9")
	if err := os.MkdirAll(gopath.Dir(ep), 0o700); err != nil {
		t.Fatal(err)
	}
	eb, _ := json.Marshal(map[string]any{"course_id": 9, "rows": []any{map[string]any{"Name": "W240001 - Araya Example", "AdminName": "Admin Name", "Date": "01/01/2026"}}})
	if err := os.WriteFile(ep, eb, 0o600); err != nil {
		t.Fatal(err)
	}
	// movements.xlsx
	movDir := gopath.Join(lake, "movements")
	if err := os.MkdirAll(movDir, 0o700); err != nil {
		t.Fatal(err)
	}
	mb, err := xlsx.Write("Sheet1", [][]string{
		{"Date", "StudentID", "Fullname", "Nickname", "Campaign", "Course", "Description", "Points", "Adjusted"},
		{"05/01/2026 09:00:00", "W240001", "Araya Example", "", "Join Bonus", "-", "welcome", "50", "No"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gopath.Join(movDir, "movements.xlsx"), mb, 0o600); err != nil {
		t.Fatal(err)
	}

	loc, _ := time.LoadLocation("Asia/Bangkok")
	hash, err := transformLake(context.Background(), lake, loc)
	if err != nil {
		t.Fatal(err)
	}
	if hash == "" {
		t.Fatal("expected a derived hash")
	}
	readDerived := func(file string) string {
		b, err := os.ReadFile(gopath.Join(lake, "derived", file))
		if err != nil {
			t.Fatalf("derived %s: %v", file, err)
		}
		return string(b)
	}
	if s := readDerived("students.csv"); !strings.Contains(s, "W240001") || !strings.Contains(s, "0812345678") {
		t.Fatalf("students.csv = %s", s)
	}
	if s := readDerived("points_ledger.csv"); !strings.Contains(s, ",campaign,5,") {
		t.Fatalf("points_ledger.csv must classify the movement as campaign 5: %s", s)
	}
	if s := readDerived("users.csv"); !strings.Contains(s, "admin@test.local") {
		t.Fatalf("users.csv = %s", s)
	}
}
