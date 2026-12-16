package legacy

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	gopath "path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// transformLake is the Go port of scripts/transform.py (doc 08 section 7,
// OD1 gross-balance + OD2 classification): lake lists+details+movements ->
// derived CSVs + quarantine.jsonl + manifest.json under lake/derived. It
// writes the same derived shapes the Python produced, so cmd/load and the
// sync diff stage see identical inputs either way. Deterministic per lake:
// the returned hash covers the derived file bytes in a fixed order.

type quarantineEntry struct {
	Entity string `json:"entity"`
	Key    string `json:"source_key"`
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

type detailField struct {
	Value    string
	Checked  bool
	HasValue bool
	Options  []struct {
		Value    string
		Text     string
		Selected bool
	}
}

type detailRecord struct {
	Raw    map[string]any
	Fields map[string][]detailField
}

type emitter struct {
	header []string
	rows   [][]string
}

func (e *emitter) emit(row []string) {
	if len(row) != len(e.header) {
		// Internal invariant: every emit site builds full-width rows; a
		// mismatch is a port bug, surfaced as a short row the loader rejects.
		for len(row) < len(e.header) {
			row = append(row, "")
		}
		row = row[:len(e.header)]
	}
	e.rows = append(e.rows, row)
}

type transformer struct {
	lake       string
	bkk        *time.Location
	lists      map[string][]map[string]any
	details    map[string]*detailRecord // entity/key -> record (nil cached too)
	quarantine []quarantineEntry
	notes      map[string]int
	out        map[string]*emitter

	stuByGuid       map[string]map[string]any
	stuGuidByWcode  map[string]string
	staffByGuid     map[string]map[string]any
	staffGuidByMail map[string]string
	campByID        map[int64]*campRowData
	campByName      map[string][]*campRowData
	courseByID      map[int64]map[string]any
	courseByName    map[string][]map[string]any
	roleNameByID    map[string]string
	roleIDByName    map[string]int64

	now              func() time.Time
	staffNameByGuid  map[string]string
	staffGuidByName  map[string][]string
	enrollFiles      []string
	wcodePrefix      *regexp.Regexp
	movements        []movement
	sessionsByCourse map[int64][]map[string]any
	rosterBySession  map[int64]*rosterData
	campCreated      map[int64]time.Time
	enrollByStudent  map[string]map[int64]bool
	courseLinkCamps  map[int64]map[int64]string
	ledgerMeta       []ledgerMetaEntry
	sessionDates     map[int64][]time.Time
}

type rosterData struct {
	courseID int64
	session  map[string]any
	rows     []map[string]any
}

type ledgerMetaEntry struct {
	guid string
	sid  int64
	dt   *time.Time
}

func (t *transformer) validCamp(id int64) bool {
	_, ok := t.campByID[id]
	return ok
}

type campRowData struct {
	ID     int64
	Name   string
	Point  int
	Limit  *int
	HasLim bool
	Type   int
}

func (t *transformer) quar(entity, key, reason, detail string) {
	t.quarantine = append(t.quarantine, quarantineEntry{entity, key, reason, truncateStr(detail, 300)})
}
func (t *transformer) note(name string) { t.notes[name]++ }

func (t *transformer) writer(file string, header []string) *emitter {
	e := &emitter{header: header}
	t.out[file] = e
	return e
}

var allPermissions = []string{"home", "class_attendance", "course", "campaign", "student", "reward", "redemption", "point", "role_permission", "administrator"}

var campaignTypeMap = map[int]string{1: "attendance", 2: "enrollment", 3: "normal", 4: "specify_course"}
var redemptionStatusMap = map[int]string{1: "awaiting", 2: "rejected", 3: "delivered", 4: "cancelled"}

func loadDetail(lakeDir, entity, key string) *detailRecord {
	data, err := os.ReadFile(detailPath(lakeDir, entity, key))
	if err != nil {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	fields := map[string][]detailField{}
	if fm, ok := raw["fields"].(map[string]any); ok {
		for name, entries := range fm {
			lname := strings.ToLower(name)
			list, _ := entries.([]any)
			for _, e := range list {
				em, _ := e.(map[string]any)
				f := detailField{Checked: em["checked"] == true}
				if v, ok := em["value"]; ok && v != nil {
					f.Value = strAny(v)
					f.HasValue = true
				}
				if opts, ok := em["options"].([]any); ok {
					for _, o := range opts {
						om, _ := o.(map[string]any)
						f.Options = append(f.Options, struct {
							Value    string
							Text     string
							Selected bool
						}{strAny(om["value"]), strAny(om["text"]), om["selected"] == true})
					}
				}
				fields[lname] = append(fields[lname], f)
			}
		}
	}
	return &detailRecord{Raw: raw, Fields: fields}
}

func (t *transformer) det(entity, key string) *detailRecord {
	ck := entity + "/" + key
	if d, ok := t.details[ck]; ok {
		return d
	}
	d := loadDetail(t.lake, entity, key)
	t.details[ck] = d
	return d
}

func fval(d *detailRecord, name, def string) string {
	if d == nil {
		return def
	}
	es := d.Fields[strings.ToLower(name)]
	if len(es) == 0 || !es[0].HasValue {
		return def
	}
	return es[0].Value
}

func fchecked(d *detailRecord, name string) *bool {
	if d == nil {
		return nil
	}
	es := d.Fields[strings.ToLower(name)]
	if len(es) == 0 {
		return nil
	}
	for _, e := range es {
		if e.Checked {
			b := true
			return &b
		}
	}
	b := false
	return &b
}

func fselected(d *detailRecord, name string) (string, string, bool) {
	if d == nil {
		return "", "", false
	}
	for _, e := range d.Fields[strings.ToLower(name)] {
		for _, o := range e.Options {
			if o.Selected {
				return o.Value, strings.TrimSpace(o.Text), true
			}
		}
	}
	return "", "", false
}

// --- scalar helpers (python semantics) ----------------------------------------

func toIntAny(v any, def int) int {
	if v == nil {
		return def
	}
	switch t := v.(type) {
	case float64:
		return int(t)
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		if err != nil {
			return def
		}
		return int(f)
	case bool:
		if t {
			return 1
		}
		return 0
	}
	return def
}

func toIntPtr(v any) *int {
	if v == nil {
		return nil
	}
	if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
		return nil
	}
	n := toIntAny(v, 0)
	return &n
}

func parseDt(v any, bkk *time.Location) *time.Time {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(strAny(v))
	if s == "" {
		return nil
	}
	fmts := []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999", "2006-01-02T15:04:05", "2006-01-02 15:04:05.999999", "2006-01-02 15:04:05", "2006-01-02", "02/01/2006 15:04:05.999999", "02/01/2006 15:04:05", "02/01/2006 15:04", "02/01/2006", "2/1/2006 15:04:05.999999", "2/1/2006 15:04:05", "2/1/2006 15:04", "2/1/2006"}
	for _, f := range fmts {
		if d, err := time.ParseInLocation(f, s, time.UTC); err == nil {
			if strings.Contains(f, "Z07") || strings.Contains(s, "Z") || strings.Contains(s, "+") {
				return &d
			}
			// Wall-clock formats are Asia/Bangkok (python replace(tzinfo=BKK)).
			wall := time.Date(d.Year(), d.Month(), d.Day(), d.Hour(), d.Minute(), d.Second(), d.Nanosecond(), bkk)
			u := wall.UTC()
			return &u
		}
	}
	return nil
}

func fmtDt(d *time.Time) string {
	if d == nil {
		return ""
	}
	return d.UTC().Format("2006-01-02T15:04:05Z")
}

func parseDateOnly(v any, bkk *time.Location) string {
	d := parseDt(v, bkk)
	if d == nil {
		return ""
	}
	return d.Format("2006-01-02")
}

func csBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true", "1", "yes":
			return true
		}
	}
	return false
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

var nonDigitRe = regexp.MustCompile(`\D`)

func (t *transformer) phoneOrNone(raw, entity, key, field string) string {
	d := nonDigitRe.ReplaceAllString(raw, "")
	if d == "" {
		return ""
	}
	if regexp.MustCompile(`^\d{10}$`).MatchString(d) {
		return d
	}
	t.quar(entity, key, "phone-format:"+field, raw)
	return ""
}

func truthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		s := strings.ToLower(strings.TrimSpace(t))
		return s != "" && s != "false" && s != "0"
	case float64:
		return t != 0
	case nil:
		return false
	}
	return false
}

func rowStr(r map[string]any, key string) string { return strAny(r[key]) }
func rowInt(r map[string]any, key string, def int) int {
	return toIntAny(r[key], def)
}

// --- movements xlsx -------------------------------------------------------------

type movement struct {
	Date        string
	StudentID   string
	Fullname    string
	Nickname    string
	Campaign    string
	Course      string
	Description string
	Points      int
	Adjusted    string
	Dt          *time.Time
}

func loadMovements(path string, bkk *time.Location) ([]movement, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	read := func(name string) ([]byte, error) {
		f, ok := files[name]
		if !ok {
			return nil, fmt.Errorf("movements xlsx: %s missing", name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return ReadBounded(rc, maxArchiveEntryBytes)
	}
	var shared []string
	if raw, err := read("xl/sharedStrings.xml"); err == nil {
		var doc struct {
			Items []struct {
				Texts []string `xml:"t"`
			} `xml:"si"`
		}
		if err := xml.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		for _, it := range doc.Items {
			shared = append(shared, strings.Join(it.Texts, ""))
		}
	}
	raw, err := read("xl/worksheets/sheet1.xml")
	if err != nil {
		return nil, err
	}
	type cell struct {
		Ref string   `xml:"r,attr"`
		T   string   `xml:"t,attr"`
		V   string   `xml:"v"`
		Is  []string `xml:"is>t"`
	}
	type xrow struct {
		Cells []cell `xml:"c"`
	}
	var doc struct {
		Rows []xrow `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	headers := []string{"Date", "StudentID", "Fullname", "Nickname", "Campaign", "Course", "Description", "Points", "Adjusted"}
	var out []movement
	for ri, xr := range doc.Rows {
		if ri == 0 {
			continue
		}
		vals := map[string]string{}
		for i, c := range xr.Cells {
			if i >= len(headers) {
				break
			}
			v := c.V
			switch c.T {
			case "s":
				if n, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && n >= 0 && n < len(shared) {
					v = shared[n]
				}
			case "inlineStr":
				v = strings.Join(c.Is, "")
			}
			vals[headers[i]] = v
		}
		m := movement{
			Date: vals["Date"], StudentID: vals["StudentID"], Fullname: vals["Fullname"],
			Nickname: vals["Nickname"], Campaign: vals["Campaign"], Course: vals["Course"],
			Description: vals["Description"], Adjusted: vals["Adjusted"],
			Points: toIntAny(vals["Points"], 0),
		}
		m.Dt = movementDate(m.Date, bkk)
		out = append(out, m)
	}
	return out, nil
}

func movementDate(v string, bkk *time.Location) *time.Time {
	s := strings.TrimSpace(v)
	if s == "" {
		return nil
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
		// Excel serial: 1899-12-30 + days, wall clock in Bangkok (python).
		base := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
		// Round to the nearest microsecond like python's timedelta(days=)
		// does; truncating the fraction lands a second short on serials
		// that sit just below a whole-second boundary.
		totalMicros := time.Duration(math.RoundToEven(f * float64((24*time.Hour)/time.Microsecond)))
		naive := base.Add(totalMicros * time.Microsecond)
		wall := time.Date(naive.Year(), naive.Month(), naive.Day(), naive.Hour(), naive.Minute(), naive.Second(), naive.Nanosecond(), bkk)
		u := wall.UTC()
		return &u
	}
	return parseDt(s, bkk)
}

// seqOf extracts trailing digits from a session name (python seq_of).
func seqOf(name string, fallback int) int {
	re := regexp.MustCompile(`(\d+)\s*$`)
	if m := re.FindStringSubmatch(name); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	return fallback
}

// transformLake runs the full transform over one lake directory and returns a
// deterministic hash of the derived outputs (the sync watermark fingerprint).
func (m *Legacy) transformLake(ctx context.Context, lakeDir string, bkk *time.Location) (string, error) {
	if bkk == nil {
		bkk = time.UTC
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	t := &transformer{
		lake: lakeDir, bkk: bkk, now: m.now,
		lists: map[string][]map[string]any{}, details: map[string]*detailRecord{},
		notes: map[string]int{}, out: map[string]*emitter{},
		stuByGuid: map[string]map[string]any{}, stuGuidByWcode: map[string]string{},
		staffByGuid: map[string]map[string]any{}, staffGuidByMail: map[string]string{},
		campByID: map[int64]*campRowData{}, campByName: map[string][]*campRowData{},
		courseByID: map[int64]map[string]any{}, courseByName: map[string][]map[string]any{},
		roleNameByID: map[string]string{}, roleIDByName: map[string]int64{},
	}
	for _, name := range legacySpecOrder {
		rows, err := readLakeListRows(lakeDir, name)
		if err != nil {
			return "", err
		}
		t.lists[name] = rows
	}
	studentsL := t.lists["students"]
	coursesL := t.lists["courses"]
	campaignsL := t.lists["campaigns"]
	staffL := t.lists["staff"]
	rolesL := t.lists["roles"]

	for _, r := range studentsL {
		t.stuByGuid[rowStr(r, "StudentGuid")] = r
		t.stuGuidByWcode[rowStr(r, "StudentID")] = rowStr(r, "StudentGuid")
	}
	for _, r := range staffL {
		t.staffByGuid[rowStr(r, "ADMIN_ID")] = r
		t.staffGuidByMail[strings.ToLower(rowStr(r, "EMAIL"))] = rowStr(r, "ADMIN_ID")
	}
	for _, r := range campaignsL {
		c := &campRowData{ID: int64(rowInt(r, "ID", 0)), Name: rowStr(r, "Name"), Point: rowInt(r, "Point", 0), Type: rowInt(r, "Type", 0)}
		if lv, ok := r["Limit"]; ok && lv != nil {
			n := toIntAny(lv, 0)
			c.Limit = &n
			c.HasLim = true
		}
		t.campByID[c.ID] = c
		t.campByName[c.Name] = append(t.campByName[c.Name], c)
	}
	for _, r := range coursesL {
		t.courseByID[int64(rowInt(r, "ID", 0))] = r
		t.courseByName[rowStr(r, "Name")] = append(t.courseByName[rowStr(r, "Name")], r)
	}
	for _, r := range rolesL {
		t.roleNameByID[rowStr(r, "ID")] = rowStr(r, "ROLE_NAME")
		t.roleIDByName[rowStr(r, "ROLE_NAME")] = int64(rowInt(r, "ID", 0))
	}
	t.staffNameByGuid = map[string]string{}
	t.staffGuidByName = map[string][]string{}
	for _, r := range staffL {
		d := t.det("staff", rowStr(r, "ADMIN_ID"))
		if d != nil {
			n := fval(d, "FULL_NAME", "")
			t.staffNameByGuid[rowStr(r, "ADMIN_ID")] = n
			if n != "" {
				t.staffGuidByName[n] = append(t.staffGuidByName[n], rowStr(r, "ADMIN_ID"))
			}
		}
	}
	m.transformRoles(t)
	m.transformUsers(t)
	m.transformCampaigns(t)
	m.transformStudents(t)
	m.transformCourses(t)
	m.transformRewards(t)
	m.transformRedemptions(t)
	m.transformEnrollments(t)
	if err := m.loadMovementIndexes(t); err != nil {
		return "", err
	}
	m.transformSyntheticCampaigns(t)
	m.buildCourseLinks(t)
	if err := m.transformLedger(ctx, t); err != nil {
		return "", err
	}
	m.transformSessions(t)
	m.transformCheckins(t)
	m.transformExpectedBalances(t)
	return m.writeDerived(t, lakeDir)
}

func transformLake(ctx context.Context, lakeDir string, bkk *time.Location) (string, error) {
	return (&Legacy{now: time.Now}).transformLake(ctx, lakeDir, bkk)
}

func (m *Legacy) transformRoles(t *transformer) {
	rolesL := t.lists["roles"]
	// 7.1 roles
	rw := t.writer("roles.csv", []string{"id", "name", "permissions", "created_at", "updated_at", "created_by_email", "updated_by_email"})
	for _, r := range rolesL {
		d := t.det("roles", rowStr(r, "ID"))
		if d == nil || d.Raw["permissions"] == nil {
			t.quar("roles", rowStr(r, "ID"), "pending-detail", "")
			continue
		}
		type perm struct {
			value   int
			checked bool
		}
		var perms []perm
		if arr, ok := d.Raw["permissions"].([]any); ok {
			for _, p := range arr {
				pm, _ := p.(map[string]any)
				perms = append(perms, perm{toIntAny(pm["value"], 0), pm["checked"] == true})
			}
		}
		sort.Slice(perms, func(i, j int) bool { return perms[i].value < perms[j].value })
		var names []string
		for _, p := range perms {
			if p.checked && p.value >= 1 && p.value <= 10 {
				names = append(names, allPermissions[p.value-1])
			}
		}
		rw.emit([]string{rowStr(r, "ID"), rowStr(r, "ROLE_NAME"), "{" + strings.Join(names, ",") + "}",
			fmtDt(parseDt(r["CREATE_DATE"], t.bkk)), fmtDt(parseDt(r["UPDATE_DATE"], t.bkk)),
			orEmptyStr(r["CREATE_BY"]), orEmptyStr(r["UPDATE_BY"])})
	}

}
func (m *Legacy) transformUsers(t *transformer) {
	staffL := t.lists["staff"]
	// 7.2 staff -> users
	uw := t.writer("users.csv", []string{"id", "email", "full_name", "password_hash", "role_id", "is_active", "created_at", "created_by", "updated_at", "updated_by"})
	for _, r := range staffL {
		guid := rowStr(r, "ADMIN_ID")
		d := t.det("staff", guid)
		if d == nil {
			t.quar("users", guid, "pending-detail", "")
			continue
		}
		full := fval(d, "FULL_NAME", "")
		if full == "" {
			t.quar("users", guid, "missing-full-name", "")
			continue
		}
		var roleID int
		hasRole := false
		if v, _, ok := fselected(d, "RoleID"); ok {
			roleID, hasRole = atoiOK(v)
		}
		if !hasRole {
			if v, _, ok := fselected(d, "ROLE_ID"); ok {
				roleID, hasRole = atoiOK(v)
			}
		}
		if !hasRole || roleID == 0 {
			if n, err := strconv.Atoi(fval(d, "ROLE_ID", "")); err == nil && n != 0 {
				roleID, hasRole = n, true
			}
		}
		if !hasRole || roleID == 0 {
			if id, ok := t.roleIDByName[rowStr(r, "ROLE_NAME")]; ok {
				roleID, hasRole = int(id), true
			}
		}
		active := true
		if a := fchecked(d, "IS_ACTIVE"); a != nil {
			active = *a
		} else {
			t.note("staff_active_assumed_true")
		}
		roleStr := ""
		if hasRole && roleID != 0 {
			roleStr = strconv.Itoa(roleID)
		}
		uw.emit([]string{guid, strings.ToLower(rowStr(r, "EMAIL")), full, "", roleStr, boolStr(active),
			fmtDt(parseDt(r["CREATE_DATE"], t.bkk)), t.staffGuidByMail[strings.ToLower(orEmptyStr(r["CREATE_BY"]))],
			fmtDt(parseDt(r["UPDATE_DATE"], t.bkk)), t.staffGuidByMail[strings.ToLower(orEmptyStr(r["UPDATE_BY"]))]})
	}

}
func (m *Legacy) transformCampaigns(t *transformer) {
	campaignsL := t.lists["campaigns"]
	// 7.4 campaigns
	cw := t.writer("campaigns.csv", []string{"id", "code", "name", "kind", "points", "limit_per_student", "is_active", "created_at", "created_by", "updated_at", "updated_by"})
	for _, r := range campaignsL {
		id := rowStr(r, "ID")
		d := t.det("campaigns", id)
		var pts int
		var lim *int
		isActive := false
		createdBy, updatedBy, code, name, createdAt, updatedAt := "", "", "", "", "", ""
		if d != nil {
			if v := fval(d, "POINT", ""); v != "" {
				pts = toIntAny(v, rowInt(r, "Point", 0))
			} else {
				pts = rowInt(r, "Point", 0)
			}
			limRaw := fval(d, "LIMIT", "")
			if limRaw != "" {
				n := toIntAny(limRaw, rowInt(r, "Limit", 0))
				lim = &n
			} else if lv, ok := r["Limit"]; ok && lv != nil {
				n := toIntAny(lv, 0)
				lim = &n
			}
			if a := fchecked(d, "IS_ACTIVE"); a != nil {
				isActive = *a
			} else {
				isActive = truthy(r["Active"])
			}
			createdBy = fval(d, "CREATE_BY", "")
			updatedBy = fval(d, "UPDATE_BY", "")
			createdAt = fmtDt(parseDt(fval(d, "CREATE_DATE", ""), t.bkk))
			if createdAt == "" {
				createdAt = fmtDt(parseDt(r["CREATE_DATE"], t.bkk))
			}
			updatedAt = fmtDt(parseDt(fval(d, "UPDATE_DATE", ""), t.bkk))
			if updatedAt == "" {
				updatedAt = fmtDt(parseDt(r["UPDATE_DATE"], t.bkk))
			}
			code = fval(d, "CAMPAIGN_CODE", "")
			if code == "" {
				code = orEmptyStr(r["Code"])
			}
			name = fval(d, "CAMPAIGN_NAME", "")
			if name == "" {
				name = rowStr(r, "Name")
			}
		} else {
			pts = rowInt(r, "Point", 0)
			if lv, ok := r["Limit"]; ok && lv != nil {
				n := toIntAny(lv, 0)
				lim = &n
			}
			isActive = truthy(r["Active"])
			code = orEmptyStr(r["Code"])
			name = rowStr(r, "Name")
		}
		kind, known := campaignTypeMap[rowInt(r, "Type", 0)]
		if pts <= 0 {
			t.quar("campaigns", id, "points-not-positive", fmt.Sprintf("Point=%d", pts))
			continue
		}
		if !known {
			t.quar("campaigns", id, "unknown-campaign-type", fmt.Sprintf("Type=%v", r["Type"]))
			continue
		}
		limStr := ""
		if lim != nil {
			limStr = strconv.Itoa(*lim)
		}
		cb := ""
		if _, ok := t.staffByGuid[createdBy]; ok {
			cb = createdBy
		}
		ub := ""
		if _, ok := t.staffByGuid[updatedBy]; ok {
			ub = updatedBy
		}
		cw.emit([]string{id, code, name, kind, strconv.Itoa(pts), limStr, boolStr(isActive), createdAt, cb, updatedAt, ub})
	}

}
func (m *Legacy) transformStudents(t *transformer) {
	studentsL := t.lists["students"]
	// 7.3 students
	sw := t.writer("students.csv", []string{"id", "wcode", "first_name_en", "last_name_en", "nickname", "school", "phone", "parent_phone", "avatar_url", "image_file_id", "is_active", "terminated_at", "expires_at", "created_at"})
	for _, r := range studentsL {
		guid := rowStr(r, "StudentGuid")
		d := t.det("students", guid)
		if d == nil {
			t.quar("students", guid, "pending-detail", "")
			continue
		}
		wcode := fval(d, "STUDENT_ID", "")
		if wcode == "" {
			wcode = orEmptyStr(r["StudentID"])
		}
		if !domain.ValidWCode(wcode) {
			t.quar("students", guid, "bad-wcode", wcode)
			continue
		}
		first := fval(d, "FIRST_NAME_EN", "")
		last := fval(d, "LAST_NAME_EN", "")
		if first == "" || last == "" {
			t.quar("students", guid, "missing-name-parts", fmt.Sprintf("first=%q last=%q", first, last))
			continue
		}
		school := fval(d, "SCHOOL_NAME", "")
		if school == "" {
			if s, ok := r["School"].(string); ok {
				school = s
			}
		}
		phoneRaw := fval(d, "PHONE", "")
		if phoneRaw == "" {
			phoneRaw = orEmptyStr(r["MobilePhone"])
		}
		ppRaw := fval(d, "PARENT_PHONE", "")
		if ppRaw == "" {
			ppRaw = orEmptyStr(r["ParentPhone"])
		}
		sw.emit([]string{guid, wcode, first, last, fval(d, "NICK_NAME", ""), school,
			t.phoneOrNone(phoneRaw, "students", guid, "phone"),
			t.phoneOrNone(ppRaw, "students", guid, "parent_phone"),
			"", fval(d, "IMAGE_FILE_ID", ""), boolStr(truthy(r["IsActive"])), "",
			fmtDt(parseDt(r["ExpireDate"], t.bkk)), fmtDt(parseDt(fval(d, "CREATE_DATE", ""), t.bkk))})
	}

}
func (m *Legacy) transformCourses(t *transformer) {
	coursesL := t.lists["courses"]
	// 7.5 courses + links
	crw := t.writer("courses.csv", []string{"id", "name", "detail", "image_url", "image_file_id", "teacher_id", "starts_on", "ends_on", "is_active", "limit_participation_points", "created_at", "created_by", "updated_at", "updated_by"})
	clw := t.writer("course_campaigns.csv", []string{"course_id", "campaign_id", "purpose"})
	for _, r := range coursesL {
		cid := rowStr(r, "ID")
		d := t.det("courses", cid)
		if d == nil {
			t.quar("courses", cid, "pending-detail", "")
			continue
		}
		js, _ := d.Raw["course_js"].(map[string]any)
		teacher := ""
		if js != nil {
			teacher = strAny(js["teacher_id_js"])
		}
		if teacher != "" {
			if _, ok := t.staffByGuid[teacher]; !ok {
				t.quar("courses", cid, "teacher-unresolved", teacher)
				teacher = ""
			}
		}
		isDel := csBool(fval(d, "IS_DELETE", ""))
		var statusChecked *string
		for _, e := range d.Fields["status"] {
			if e.Checked {
				v := e.Value
				statusChecked = &v
			}
		}
		statusActive := false
		if statusChecked != nil {
			statusActive = *statusChecked == "1" || *statusChecked == "Active" || *statusChecked == "ACTIVE"
		} else {
			statusActive = rowInt(r, "StatusInt", 0) == 1
		}
		isActive := statusActive && !isDel
		starts := parseDateOnly(r["Start"], t.bkk)
		if starts == "" {
			starts = parseDateOnly(fval(d, "START_DATE", ""), t.bkk)
		}
		ends := parseDateOnly(r["End"], t.bkk)
		if ends == "" {
			ends = parseDateOnly(fval(d, "END_DATE", ""), t.bkk)
		}
		if starts == "" || ends == "" {
			t.quar("courses", cid, "missing-dates", fmt.Sprintf("start=%v end=%v", r["Start"], r["End"]))
			continue
		}
		if ends < starts {
			t.quar("courses", cid, "end-before-start", starts+".."+ends)
			continue
		}
		limStr := ""
		if v := fval(d, "LIMIT_POINTS_PARTICIPATION", ""); v != "" {
			limStr = strconv.Itoa(toIntAny(v, 0))
		}
		name := fval(d, "COURSE_NAME", "")
		if name == "" {
			name = rowStr(r, "Name")
		}
		cb, ub := "", ""
		if _, ok := t.staffByGuid[fval(d, "CREATE_BY", "")]; ok {
			cb = fval(d, "CREATE_BY", "")
		}
		if _, ok := t.staffByGuid[fval(d, "UPDATE_BY", "")]; ok {
			ub = fval(d, "UPDATE_BY", "")
		}
		crw.emit([]string{cid, name, fval(d, "COURSE_DETAIL", ""), "", fval(d, "IMAGE_ID", ""), teacher,
			starts, ends, boolStr(isActive), limStr,
			fmtDt(parseDt(fval(d, "CREATE_DATE", ""), t.bkk)), cb,
			fmtDt(parseDt(fval(d, "UPDATE_DATE", ""), t.bkk)), ub})
		seen := map[string]bool{}
		for _, e := range []struct{ purpose, key string }{{"enrollment", "enroll"}, {"attendance", "Attend"}, {"other", "other"}} {
			if js == nil {
				continue
			}
			items, _ := js[e.key].([]any)
			for _, item := range items {
				im, _ := item.(map[string]any)
				campID := toIntAny(im["id"], -1)
				if campID < 0 {
					continue
				}
				k := fmt.Sprintf("%s:%d:%s", cid, campID, e.purpose)
				if seen[k] {
					continue
				}
				seen[k] = true
				if _, ok := t.campByID[int64(campID)]; !ok {
					// synthetic campaigns are not known yet at this point in
					// the python either (camp_by_id grows later); a link to a
					// yet-unsynthesised id quarantines the same way.
					t.quar("course_campaigns", cid, "campaign-missing", fmt.Sprintf("%s:%d", e.purpose, campID))
					continue
				}
				clw.emit([]string{cid, strconv.Itoa(campID), e.purpose})
			}
		}
	}

}
func (m *Legacy) transformRewards(t *transformer) {
	rewardsL := t.lists["rewards"]
	// 7.8 rewards
	rww := t.writer("rewards.csv", []string{"id", "name", "description", "image_url", "image_file_id", "points", "starts_on", "ends_on", "is_active", "ordering", "created_at"})
	for _, r := range rewardsL {
		rid := rowStr(r, "RewardID")
		d := t.det("rewards", rid)
		name := ""
		if d != nil {
			name = fval(d, "REWARD_NAME", "")
		}
		if name == "" {
			name = orEmptyStr(r["RewardName"])
		}
		pts := rowInt(r, "PointRedeem", 0)
		if d != nil {
			if v := fval(d, "POINT_REDEEM", ""); v != "" {
				pts = toIntAny(v, pts)
			}
		}
		if pts <= 0 {
			t.quar("rewards", rid, "points-not-positive", fmt.Sprintf("PointRedeem=%v", r["PointRedeem"]))
			continue
		}
		starts := parseDateOnly(r["StartDate"], t.bkk)
		if starts == "" && d != nil {
			starts = parseDateOnly(fval(d, "START_DATE", ""), t.bkk)
		}
		ends := parseDateOnly(r["EndDate"], t.bkk)
		if ends == "" && d != nil {
			ends = parseDateOnly(fval(d, "END_DATE", ""), t.bkk)
		}
		if starts == "" || ends == "" {
			t.quar("rewards", rid, "missing-dates", fmt.Sprintf("%v..%v", r["StartDate"], r["EndDate"]))
			continue
		}
		var act *bool
		if d != nil {
			act = fchecked(d, "IS_ACTIVE")
		}
		isActive := false
		if act != nil {
			isActive = *act
		} else {
			if sv, ok := r["Status"].(bool); ok {
				isActive = sv
			} else {
				s := strings.ToLower(orEmptyStr(r["Status"]))
				isActive = s == "active" || s == "1" || s == "true"
			}
		}
		desc, imgID := "", ""
		if d != nil {
			desc = fval(d, "DESCRIPTION", "")
			imgID = fval(d, "IMAGE_FILE_ID", "")
		}
		if imgID == "" {
			imgID = orEmptyStr(r["RewardImage"])
		}
		ordering := rowInt(r, "Ordering", 0)
		if d != nil {
			if v := fval(d, "ORDERING", ""); v != "" {
				ordering = toIntAny(v, ordering)
			}
		}
		rww.emit([]string{rid, name, desc, "", imgID, strconv.Itoa(pts), starts, ends, boolStr(isActive), strconv.Itoa(ordering), ""})
	}

}
func (m *Legacy) transformRedemptions(t *transformer) {
	redemptionsL := t.lists["redemptions"]
	rewardsL := t.lists["rewards"]
	// redemptions
	rdw := t.writer("redemptions.csv", []string{"id", "student_id", "reward_id", "points", "status", "reason", "created_at", "resolved_at", "resolved_by"})
	validRewards := map[int64]bool{}
	for _, r := range rewardsL {
		validRewards[int64(rowInt(r, "RewardID", 0))] = true
	}
	guidRe := regexp.MustCompile(`^[0-9a-f-]{36}$`)
	for _, r := range redemptionsL {
		rid := rowStr(r, "RedemptionID")
		guid := ""
		if uid := orEmptyStr(r["UserID"]); guidRe.MatchString(uid) {
			guid = uid
		} else {
			guid = t.stuGuidByWcode[orEmptyStr(r["StudentID"])]
		}
		if guid == "" {
			t.quar("redemptions", rid, "student-unresolved", orEmptyStr(r["StudentID"]))
			continue
		}
		if !validRewards[int64(rowInt(r, "RewardID", 0))] {
			t.quar("redemptions", rid, "reward-unresolved", rowStr(r, "RewardID"))
			continue
		}
		st, ok := redemptionStatusMap[rowInt(r, "Status", 0)]
		if !ok {
			t.quar("redemptions", rid, "unknown-status", rowStr(r, "Status"))
			continue
		}
		created := parseDt(r["RedemptionDate"], t.bkk)
		resolved := ""
		if st != "awaiting" {
			resolved = fmtDt(created)
		}
		rdw.emit([]string{rid, guid, rowStr(r, "RewardID"), rowStr(r, "RedemptionPoint"), st, orEmptyStr(r["Reason"]), fmtDt(created), resolved, ""})
	}

}
func (m *Legacy) transformEnrollments(t *transformer) {
	// enrollments (details/enrollments/*.json)
	enw := t.writer("enrollments.csv", []string{"course_id", "student_id", "enrolled_at", "enrolled_by"})
	type enrollBest struct {
		dt *time.Time
		by string
	}
	best := map[string]*enrollBest{}
	enrollFiles, gerr := gopath.Glob(gopath.Join(t.lake, "details", "enrollments", "*.json"))
	if gerr != nil {
		// Glob fails only on a bad pattern (a lake path containing "["
		// etc. can inject one). Continuing silently would drop every
		// enrollment, so log loudly and continue with no files.
		m.logger().Error("enrollment glob failed; no enrollments will be transformed", "lake", t.lake, "err", gerr)
	}
	t.enrollFiles = enrollFiles
	sort.Strings(t.enrollFiles)
	// Prefix extraction, not a full match; keep in sync with domain.ValidWCode.
	t.wcodePrefix = regexp.MustCompile(`^(W\d{6})\s*-`)
	for _, f := range t.enrollFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var rec struct {
			CourseID *int `json:"course_id"`
			Rows     []struct {
				Name      string `json:"Name"`
				AdminName string `json:"AdminName"`
				Date      string `json:"Date"`
			} `json:"rows"`
		}
		if json.Unmarshal(data, &rec) != nil {
			continue
		}
		cid := 0
		if rec.CourseID != nil {
			cid = *rec.CourseID
		} else {
			base := gopath.Base(f)
			n, _ := strconv.Atoi(strings.TrimSuffix(base, ".json"))
			cid = n
		}
		for _, row := range rec.Rows {
			m := t.wcodePrefix.FindStringSubmatch(row.Name)
			if m == nil {
				t.quar("enrollments", strconv.Itoa(cid), "wcode-parse", row.Name)
				continue
			}
			guid := t.stuGuidByWcode[m[1]]
			if guid == "" {
				t.quar("enrollments", strconv.Itoa(cid), "student-unresolved", m[1])
				continue
			}
			by := ""
			if lst := t.staffGuidByName[row.AdminName]; len(lst) == 1 {
				by = lst[0]
			} else {
				t.note("enrollment_by_unresolved")
			}
			dt := parseDt(row.Date, t.bkk)
			key := fmt.Sprintf("%d:%s", cid, guid)
			if cur, ok := best[key]; ok {
				t.note("enrollments_deduped")
				if dt != nil && (cur.dt == nil || dt.Before(*cur.dt)) {
					best[key] = &enrollBest{dt, by}
				}
			} else {
				best[key] = &enrollBest{dt, by}
			}
		}
	}
	keys := make([]string, 0, len(best))
	for k := range best {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ci, _ := strconv.Atoi(strings.SplitN(keys[i], ":", 2)[0])
		cj, _ := strconv.Atoi(strings.SplitN(keys[j], ":", 2)[0])
		if ci != cj {
			return ci < cj
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		parts := strings.SplitN(k, ":", 2)
		enw.emit([]string{parts[0], parts[1], fmtDt(best[k].dt), best[k].by})
	}

}
func (m *Legacy) loadMovementIndexes(t *transformer) error {
	// movements + sessions/rosters indexes
	var err error
	t.movements, err = loadMovements(gopath.Join(t.lake, "movements", "movements.xlsx"), t.bkk)
	if err != nil {
		return err
	}
	t.sessionsByCourse = map[int64][]map[string]any{}
	sessFiles, _ := gopath.Glob(gopath.Join(t.lake, "details", "sessions", "*.json"))
	sort.Strings(sessFiles)
	for _, f := range sessFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var rec struct {
			CourseID int              `json:"course_id"`
			Rows     []map[string]any `json:"rows"`
		}
		if json.Unmarshal(data, &rec) == nil {
			t.sessionsByCourse[int64(rec.CourseID)] = rec.Rows
		}
	}
	t.rosterBySession = map[int64]*rosterData{}
	rostFiles, _ := gopath.Glob(gopath.Join(t.lake, "details", "rosters", "*.json"))
	sort.Strings(rostFiles)
	for _, f := range rostFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var rec struct {
			CourseID int              `json:"course_id"`
			Session  map[string]any   `json:"session"`
			Rows     []map[string]any `json:"rows"`
		}
		if json.Unmarshal(data, &rec) != nil || rec.Session == nil {
			continue
		}
		sid := int64(rowInt(rec.Session, "dID", 0))
		t.rosterBySession[sid] = &rosterData{int64(rec.CourseID), rec.Session, rec.Rows}
	}

	// campaign creation dates (for name resolution tie-breaks)
	t.campCreated = map[int64]time.Time{}
	for id, c := range t.campByID {
		if d := t.det("campaigns", strconv.FormatInt(id, 10)); d != nil {
			if cd := parseDt(fval(d, "CREATE_DATE", ""), t.bkk); cd != nil {
				t.campCreated[c.ID] = *cd
			}
		}
	}
	return nil
}
func (m *Legacy) transformSyntheticCampaigns(t *transformer) {
	cw := t.out["campaigns.csv"] // emitter created by transformCampaigns; writer() replaces, never appends
	// synthetic campaigns from movement evidence (python: >=100 rows)
	type campStat struct {
		n       int
		amounts map[int]int
		minDt   *time.Time
	}
	stats := map[string]*campStat{}
	for _, mv := range t.movements {
		nm := mv.Campaign
		if nm == "" || nm == "-" {
			continue
		}
		if _, ok := t.campByName[nm]; ok {
			continue
		}
		st := stats[nm]
		if st == nil {
			st = &campStat{amounts: map[int]int{}}
			stats[nm] = st
		}
		st.n++
		st.amounts[mv.Points]++
		if mv.Dt != nil && (st.minDt == nil || mv.Dt.Before(*st.minDt)) {
			d := *mv.Dt
			st.minDt = &d
		}
	}
	nextCampID := int64(1)
	for id := range t.campByID {
		if id >= nextCampID {
			nextCampID = id + 1
		}
	}
	statNames := make([]string, 0, len(stats))
	for n := range stats {
		statNames = append(statNames, n)
	}
	sort.Strings(statNames)
	for _, nm := range statNames {
		st := stats[nm]
		if st.n < 100 {
			continue
		}
		mode, modeN := 0, -1
		amounts := make([]int, 0, len(st.amounts))
		for a := range st.amounts {
			amounts = append(amounts, a)
		}
		sort.Ints(amounts)
		for _, a := range amounts {
			if st.amounts[a] > modeN {
				mode, modeN = a, st.amounts[a]
			}
		}
		if mode <= 0 {
			mode = 1
		}
		cw.emit([]string{strconv.FormatInt(nextCampID, 10), "", nm, "normal", strconv.Itoa(mode), "", "false", fmtDt(st.minDt), "", "", ""})
		synth := &campRowData{ID: nextCampID, Name: nm, Point: mode, Type: 3}
		t.campByID[nextCampID] = synth
		t.campByName[nm] = append(t.campByName[nm], synth)
		t.notes["synthetic_campaign_rows:"+nm] += st.n
		nextCampID++
	}

}
func (m *Legacy) buildCourseLinks(t *transformer) {
	// enroll-by-student + course link campaigns
	t.enrollByStudent = map[string]map[int64]bool{}
	for _, f := range t.enrollFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var rec struct {
			CourseID *int `json:"course_id"`
			Rows     []struct {
				Name string `json:"Name"`
			} `json:"rows"`
		}
		if json.Unmarshal(data, &rec) != nil {
			continue
		}
		cid := 0
		if rec.CourseID != nil {
			cid = *rec.CourseID
		}
		for _, row := range rec.Rows {
			m := t.wcodePrefix.FindStringSubmatch(row.Name)
			if m != nil {
				if guid, ok := t.stuGuidByWcode[m[1]]; ok {
					if t.enrollByStudent[guid] == nil {
						t.enrollByStudent[guid] = map[int64]bool{}
					}
					t.enrollByStudent[guid][int64(cid)] = true
				}
			}
		}
	}
	t.courseLinkCamps = map[int64]map[int64]string{}
	for cid := range t.courseByID {
		d := t.det("courses", strconv.FormatInt(cid, 10))
		if d == nil {
			continue
		}
		js, _ := d.Raw["course_js"].(map[string]any)
		if js == nil {
			continue
		}
		for _, e := range []struct{ purpose, key string }{{"enrollment", "enroll"}, {"attendance", "Attend"}, {"other", "other"}} {
			items, _ := js[e.key].([]any)
			for _, item := range items {
				im, _ := item.(map[string]any)
				camp := toIntAny(im["id"], 0)
				if camp != 0 {
					if t.courseLinkCamps[cid] == nil {
						t.courseLinkCamps[cid] = map[int64]string{}
					}
					t.courseLinkCamps[cid][int64(camp)] = e.purpose
				}
			}
		}
	}

}
func (m *Legacy) resolveByName(t *transformer, name string, hint int, hasHint bool, whenDt *time.Time) *campRowData {

	cands := t.campByName[name]
	if len(cands) == 1 {
		return cands[0]
	}
	if len(cands) > 1 && hasHint {
		var f []*campRowData
		for _, c := range cands {
			if c.Point == hint {
				f = append(f, c)
			}
		}
		if len(f) == 1 {
			return f[0]
		}
	}
	if len(cands) > 1 && whenDt != nil && len(t.campCreated) > 0 {
		var dated []*campRowData
		for _, c := range cands {
			if _, ok := t.campCreated[c.ID]; ok {
				dated = append(dated, c)
			}
		}
		if len(dated) > 0 {
			var eligible []*campRowData
			for _, c := range dated {
				if !t.campCreated[c.ID].After(*whenDt) {
					eligible = append(eligible, c)
				}
			}
			pool := eligible
			if len(pool) == 0 {
				pool = dated
				best := pool[0]
				for _, c := range pool[1:] {
					if t.campCreated[c.ID].Before(t.campCreated[best.ID]) {
						best = c
					}
				}
				return best
			}
			best := pool[0]
			for _, c := range pool[1:] {
				if t.campCreated[c.ID].After(t.campCreated[best.ID]) {
					best = c
				}
			}
			return best
		}
	}
	return nil
}
func (m *Legacy) resolveClassSession(t *transformer, mv movement, guid string) (map[string]any, int64, bool) {

	type cand struct {
		sess map[string]any
		cid  int64
	}
	var cands []cand
	for _, c := range t.courseByName[mv.Course] {
		cid := int64(rowInt(c, "ID", 0))
		for _, srow := range t.sessionsByCourse[cid] {
			if rowStr(srow, "dName") != mv.Campaign {
				continue
			}
			if rost, ok := t.rosterBySession[int64(rowInt(srow, "dID", 0))]; ok {
				for _, x := range rost.rows {
					if rowStr(x, "StudentID") == guid {
						cands = append(cands, cand{srow, cid})
						break
					}
				}
			}
		}
	}
	if len(cands) == 1 {
		return cands[0].sess, cands[0].cid, true
	}
	return nil, 0, false
}
func (m *Legacy) resolveCourseCampaign(t *transformer, mv movement, guid string) (int64, *campRowData, bool) {

	type pair struct {
		cid int64
		c   *campRowData
	}
	var pairs []pair
	for _, c := range t.courseByName[mv.Course] {
		cid := int64(rowInt(c, "ID", 0))
		for campID := range t.courseLinkCamps[cid] {
			if crow, ok := t.campByID[campID]; ok && crow.Name == mv.Campaign {
				pairs = append(pairs, pair{cid, crow})
			}
		}
	}
	if len(pairs) == 0 {
		rc := m.resolveByName(t, mv.Campaign, mv.Points, true, mv.Dt)
		if rc == nil {
			return 0, nil, false
		}
		cs := t.courseByName[mv.Course]
		if len(cs) == 1 {
			return int64(rowInt(cs[0], "ID", 0)), rc, true
		}
		for _, c := range cs {
			cid := int64(rowInt(c, "ID", 0))
			if t.enrollByStudent[guid][cid] {
				return cid, rc, true
			}
		}
		// python counts enrolled matches; >1 stays unresolved
		var enrolled []map[string]any
		for _, c := range cs {
			if t.enrollByStudent[guid][int64(rowInt(c, "ID", 0))] {
				enrolled = append(enrolled, c)
			}
		}
		if len(enrolled) == 1 {
			return int64(rowInt(enrolled[0], "ID", 0)), rc, true
		}
		return 0, nil, false
	}
	if len(pairs) == 1 {
		return pairs[0].cid, pairs[0].c, true
	}
	var enrolled []pair
	for _, p := range pairs {
		if t.enrollByStudent[guid][p.cid] {
			enrolled = append(enrolled, p)
		}
	}
	if len(enrolled) == 1 {
		return enrolled[0].cid, enrolled[0].c, true
	}
	return 0, nil, false
}
func (m *Legacy) transformLedger(ctx context.Context, t *transformer) error {
	// ledger classification
	lw := t.writer("points_ledger.csv", []string{"student_id", "points", "origin", "campaign_id", "course_id", "session_id", "reward_id", "redemption_id", "description", "campaign_limit", "actor_id", "created_at"})
	var ledgerOut [][]string
	limit1Seen := map[string]bool{}
	for _, mv := range t.movements {
		if err := ctx.Err(); err != nil {
			return err
		}
		guid := t.stuGuidByWcode[mv.StudentID]
		if guid == "" {
			t.quar("points_ledger", mv.StudentID, "student-unresolved", mv.Campaign)
			continue
		}
		if mv.Points == 0 {
			t.quar("points_ledger", mv.StudentID, "zero-points", mv.Campaign+"|"+mv.Course)
			continue
		}
		created := fmtDt(mv.Dt)
		r := []string{guid, strconv.Itoa(mv.Points), "", "", "", "", "", "", mv.Description, "", "", created}
		setOrigin := func(o string) { r[2] = o }
		setCamp := func(id int64) { r[3] = strconv.FormatInt(id, 10) }
		setCourse := func(id int64) { r[4] = strconv.FormatInt(id, 10) }
		setSession := func(id int64) { r[5] = strconv.FormatInt(id, 10) }
		courseName := mv.Course
		if courseName == "" {
			courseName = "-"
		}
		if mv.Adjusted == "Yes" || mv.Points < 0 {
			setOrigin("adjustment")
			if courseName != "-" && courseName != "" {
				if cs := t.courseByName[courseName]; len(cs) == 1 {
					setCourse(int64(rowInt(cs[0], "ID", 0)))
				}
			}
			if mv.Campaign != "-" && mv.Campaign != "" {
				if rc := m.resolveByName(t, mv.Campaign, mv.Points, true, mv.Dt); rc != nil {
					setCamp(rc.ID)
				}
			}
			ledgerOut = append(ledgerOut, r)
			continue
		}
		if courseName != "-" && courseName != "" {
			srow, cid, ok := m.resolveClassSession(t, mv, guid)
			if ok && t.validCamp(int64(rowInt(srow, "dCampaingID", 0))) {
				setOrigin("class")
				setCourse(cid)
				setSession(int64(rowInt(srow, "dID", 0)))
				setCamp(int64(rowInt(srow, "dCampaingID", 0)))
				ledgerOut = append(ledgerOut, r)
				t.ledgerMeta = append(t.ledgerMeta, ledgerMetaEntry{guid, int64(rowInt(srow, "dID", 0)), mv.Dt})
				continue
			}
			cid2, crow, ok2 := m.resolveCourseCampaign(t, mv, guid)
			if ok2 && crow != nil {
				setOrigin("adjustment")
				setCourse(cid2)
				setCamp(crow.ID)
				t.note("class_to_adjustment_fallback")
				ledgerOut = append(ledgerOut, r)
				continue
			}
			t.quar("points_ledger", mv.StudentID, "class-unresolved", fmt.Sprintf("%s|%s|pts=%d", courseName, mv.Campaign, mv.Points))
			continue
		}
		rc := m.resolveByName(t, mv.Campaign, mv.Points, true, mv.Dt)
		if rc == nil {
			t.quar("points_ledger", mv.StudentID, "campaign-unresolved", mv.Campaign)
			continue
		}
		if rc.HasLim && rc.Limit != nil && *rc.Limit == 1 {
			k := guid + ":" + strconv.FormatInt(rc.ID, 10)
			if limit1Seen[k] {
				t.quar("points_ledger", mv.StudentID, "campaign-limit-duplicate", mv.Campaign)
				continue
			}
			limit1Seen[k] = true
		}
		setOrigin("campaign")
		setCamp(rc.ID)
		if rc.Limit != nil {
			r[9] = strconv.Itoa(*rc.Limit)
		}
		ledgerOut = append(ledgerOut, r)
	}
	// negative-balance guard
	sums := map[string]int{}
	for _, r := range ledgerOut {
		n, _ := strconv.Atoi(r[1])
		sums[r[0]] += n
	}
	drop := map[int]bool{}
	for sid, sum := range sums {
		if sum >= 0 {
			continue
		}
		type neg struct {
			idx int
			pts int
		}
		var negs []neg
		for i, r := range ledgerOut {
			if r[0] == sid && r[2] == "adjustment" {
				n, _ := strconv.Atoi(r[1])
				if n < 0 {
					negs = append(negs, neg{i, n})
				}
			}
		}
		sort.Slice(negs, func(a, b int) bool { return negs[a].pts < negs[b].pts })
		for _, ng := range negs {
			if sum >= 0 {
				break
			}
			drop[ng.idx] = true
			sum -= ng.pts
			t.note("negative_balance_adjustments_quarantined")
			t.quar("points_ledger", sid, "negative-balance-adjustment", fmt.Sprintf("pts=%d", ng.pts))
		}
	}
	for i, r := range ledgerOut {
		if !drop[i] {
			lw.emit(r)
		}
	}
	return nil
}
func (m *Legacy) transformSessions(t *transformer) {
	// sessions final
	sew := t.writer("attendance_sessions.csv", []string{"id", "course_id", "campaign_id", "seq", "name", "starts_at", "ends_at", "status"})
	t.sessionDates = map[int64][]time.Time{}
	for _, m := range t.ledgerMeta {
		if m.dt != nil {
			t.sessionDates[m.sid] = append(t.sessionDates[m.sid], *m.dt)
		}
	}
	// attendanceCourses list is only used as the session source list in
	// python via details files (kept for input parity; not read here).
	sessCourseIDs := make([]int, 0, len(t.sessionsByCourse))
	for cid := range t.sessionsByCourse {
		sessCourseIDs = append(sessCourseIDs, int(cid))
	}
	sort.Ints(sessCourseIDs)
	for _, cid := range sessCourseIDs {
		for idx, srow := range t.sessionsByCourse[int64(cid)] {
			sid := int64(rowInt(srow, "dID", 0))
			campID := int64(rowInt(srow, "dCampaingID", 0))
			if !t.validCamp(campID) {
				t.quar("attendance_sessions", strconv.FormatInt(sid, 10), "campaign-missing", fmt.Sprintf("course=%d camp=%d", cid, campID))
				continue
			}
			anyCheckin := false
			if rost, ok := t.rosterBySession[sid]; ok {
				for _, rr := range rost.rows {
					if truthy(rr["StudentCheckIn"]) {
						anyCheckin = true
						break
					}
				}
			}
			dates := t.sessionDates[sid]
			status := "scheduled"
			if orEmptyStr(srow["dStatus"]) == "Finished" || anyCheckin || len(dates) > 0 {
				status = "closed"
			}
			starts, ends := "", ""
			if len(dates) > 0 {
				mn, mx := dates[0], dates[0]
				for _, d := range dates[1:] {
					if d.Before(mn) {
						mn = d
					}
					if d.After(mx) {
						mx = d
					}
				}
				starts, ends = fmtDt(&mn), fmtDt(&mx)
			}
			sew.emit([]string{strconv.FormatInt(sid, 10), strconv.Itoa(cid), strconv.FormatInt(campID, 10),
				strconv.Itoa(seqOf(rowStr(srow, "dName"), idx+1)), rowStr(srow, "dName"), starts, ends, status})
		}
	}

}
func (m *Legacy) transformCheckins(t *transformer) {
	// checkins
	ckw := t.writer("checkins.csv", []string{"session_id", "student_id", "checked_in_at", "source", "qr_rotation", "actor_id", "note"})
	ledgerDateBySS := map[string]*time.Time{}
	for _, m := range t.ledgerMeta {
		if m.dt != nil {
			d := *m.dt
			ledgerDateBySS[fmt.Sprintf("%d:%s", m.sid, m.guid)] = &d
		}
	}
	rostSids := make([]int64, 0, len(t.rosterBySession))
	for sid := range t.rosterBySession {
		rostSids = append(rostSids, sid)
	}
	sort.Slice(rostSids, func(i, j int) bool { return rostSids[i] < rostSids[j] })
	for _, sid := range rostSids {
		rost := t.rosterBySession[sid]
		course, hasCourse := t.courseByID[rost.courseID]
		for _, rrow := range rost.rows {
			if !truthy(rrow["StudentCheckIn"]) {
				continue
			}
			guid := rowStr(rrow, "StudentID")
			if _, ok := t.stuByGuid[guid]; !ok {
				t.quar("checkins", strconv.FormatInt(sid, 10), "student-unresolved", guid)
				continue
			}
			dt := ledgerDateBySS[fmt.Sprintf("%d:%s", sid, guid)]
			if dt == nil && len(t.sessionDates[sid]) > 0 {
				mn := t.sessionDates[sid][0]
				for _, d := range t.sessionDates[sid][1:] {
					if d.Before(mn) {
						mn = d
					}
				}
				dt = &mn
			}
			if dt == nil && hasCourse {
				dt = parseDt(course["Start"], t.bkk)
			}
			ckw.emit([]string{strconv.FormatInt(sid, 10), guid, fmtDt(dt), "import", "", "", ""})
		}
	}

}
func (m *Legacy) transformExpectedBalances(t *transformer) {
	balancesL := t.lists["balances"]
	// expected balances
	ebw := t.writer("expected_balances.csv", []string{"student_id", "wcode", "old_current_point", "sum_movements"})
	movByWcode := map[string]int{}
	for _, mv := range t.movements {
		movByWcode[mv.StudentID] += mv.Points
	}
	for _, b := range balancesL {
		sid := orEmptyStr(b["UserID"])
		if sid == "" || !validUUID(sid) {
			sid = t.stuGuidByWcode[orEmptyStr(b["StudentID"])]
		}
		ebw.emit([]string{sid, orEmptyStr(b["StudentID"]), rowStr(b, "CurrentPoint"), strconv.Itoa(movByWcode[orEmptyStr(b["StudentID"])])})
	}

}
func (m *Legacy) writeDerived(t *transformer, lakeDir string) (string, error) {
	// write derived + quarantine + manifest; hash derived bytes in fixed order
	derivedDir := gopath.Join(lakeDir, "derived")
	if err := mkdirAll0700(derivedDir); err != nil {
		return "", err
	}
	order := []string{"roles.csv", "users.csv", "campaigns.csv", "students.csv", "courses.csv", "course_campaigns.csv", "enrollments.csv", "rewards.csv", "redemptions.csv", "attendance_sessions.csv", "checkins.csv", "points_ledger.csv", "expected_balances.csv"}
	h := sha256.New()
	counts := map[string]int{}
	for _, file := range order {
		e := t.out[file]
		if e == nil {
			continue
		}
		b, err := bundleCSVBytes(e.header, e.rows)
		if err != nil {
			return "", err
		}
		h.Write(b)
		counts[file] = len(e.rows)
		if err := writeFileAtomic(gopath.Join(derivedDir, file), b); err != nil {
			return "", err
		}
	}
	var qbuf bytes.Buffer
	for _, q := range t.quarantine {
		line, _ := json.Marshal(q)
		qbuf.Write(line)
		qbuf.WriteByte('\n')
	}
	if err := writeFileAtomic(gopath.Join(derivedDir, "quarantine.jsonl"), qbuf.Bytes()); err != nil {
		return "", err
	}
	qcounts := map[string]int{}
	for _, q := range t.quarantine {
		qcounts[q.Entity+":"+q.Reason]++
	}
	manifest := map[string]any{
		"generated_at":     t.now().UTC().Format(time.RFC3339),
		"counts":           counts,
		"quarantine_total": len(t.quarantine),
		"quarantine_by":    qcounts,
		"notes":            t.notes,
	}
	mb, _ := json.MarshalIndent(manifest, "", "  ")
	if err := writeFileAtomic(gopath.Join(derivedDir, "manifest.json"), mb); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func orEmptyStr(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return strAny(v)
}

func atoiOK(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil
}

func validUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// stageDerivedDir converts one derived folder into bundle-shaped rows,
// validates them with the bundle validators (invalid rows become quarantine
// notes, never staged), and stages the rest under uploadID.
func stageDerivedDir(ctx context.Context, db *store.Store, uploadID uuid.UUID, derivedDir string, phones *service.PhoneCrypto) ([]service.QuarantineNote, error) {
	var readErr error
	read := func(file string) (map[string]int, [][]string) {
		f, err := os.Open(gopath.Join(derivedDir, file))
		if err != nil {
			return nil, nil
		}
		defer f.Close()
		r := csv.NewReader(f)
		r.FieldsPerRecord = -1
		recs, err := r.ReadAll()
		if err != nil || len(recs) == 0 {
			return nil, nil
		}
		idx := map[string]int{}
		for i, c := range recs[0] {
			idx[strings.TrimSpace(c)] = i
		}
		return idx, recs[1:]
	}
	project := func(idx map[string]int, row []string, cols []string, overrides map[string]string) []string {
		out := make([]string, len(cols))
		for i, c := range cols {
			if overrides != nil {
				if v, ok := overrides[c]; ok {
					out[i] = v
					continue
				}
			}
			if j, ok := idx[c]; ok && j < len(row) {
				out[i] = row[j]
			}
		}
		return out
	}
	specByEntity := map[string]store.BundleSpec{}
	for _, sp := range store.BundleSpecs {
		specByEntity[sp.Entity] = sp
	}
	mediaOf := func(idx map[string]int, row []string) string {
		if j, ok := idx["image_file_id"]; ok && j < len(row) && row[j] != "" {
			return "/media/" + row[j]
		}
		if j, ok := idx["image_url"]; ok && j < len(row) {
			return row[j]
		}
		if j, ok := idx["avatar_url"]; ok && j < len(row) {
			return row[j]
		}
		return ""
	}
	files := map[string][][]string{}
	var notes []service.QuarantineNote
	stage := func(entity, derivedFile string, transform func(idx map[string]int, row []string, i int) []string) {
		idx, rows := read(derivedFile)
		if idx == nil {
			readErr = fmt.Errorf("missing or invalid derived file %s", derivedFile)
			return
		}
		sp := specByEntity[entity]
		var converted [][]string
		for i, row := range rows {
			converted = append(converted, transform(idx, row, i))
		}
		valid, quar := validateBundleRows(sp, converted)
		files[sp.File] = valid
		notes = append(notes, quar...)
	}
	stage("roles", "roles.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["roles"].Columns, nil)
	})
	stage("users", "users.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["users"].Columns, nil)
	})
	stage("campaigns", "campaigns.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["campaigns"].Columns, nil)
	})
	stage("students", "students.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["students"].Columns, map[string]string{
			"avatar_url": mediaOf(idx, row), "updated_at": "",
		})
	})
	stage("courses", "courses.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["courses"].Columns, map[string]string{
			"image_url": mediaOf(idx, row),
		})
	})
	stage("course_campaigns", "course_campaigns.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["course_campaigns"].Columns, nil)
	})
	stage("enrollments", "enrollments.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["enrollments"].Columns, nil)
	})
	stage("rewards", "rewards.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["rewards"].Columns, map[string]string{
			"image_url": mediaOf(idx, row), "updated_at": "",
		})
	})
	stage("sessions", "attendance_sessions.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["sessions"].Columns, map[string]string{
			"closed_at": "", "closed_by": "", "created_at": "",
		})
	})
	stage("checkins", "checkins.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["checkins"].Columns, map[string]string{
			"id": strconv.Itoa(-(i + 1)),
		})
	})
	stage("ledger", "points_ledger.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["ledger"].Columns, map[string]string{
			"id": strconv.Itoa(-(i + 1)), "redemption_id": "", "reward_id": "", "corrects_entry_id": "",
		})
	})
	stage("redemptions", "redemptions.csv", func(idx map[string]int, row []string, i int) []string {
		return project(idx, row, specByEntity["redemptions"].Columns, nil)
	})
	// reward_id/redemption_id are passthroughs when the derived row carries
	// them (it does not today); the overrides above only fire for columns the
	// derived header lacks, because project() falls back to "" for missing
	// columns anyway. Ledger rows from transform never carry them.
	if readErr != nil {
		return nil, readErr
	}
	if err := db.StageBundleRows(ctx, uploadID, files, phones, service.SanitizeRichText); err != nil {
		return nil, err
	}
	return notes, nil
}
