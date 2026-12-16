package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
	"github.com/warwick/checkin/internal/xlsx"
)

type probeRepo struct {
	adminCoursesRepo
	fakeBulkQuerier
	pts            int32
	campaignsMade  int
	coursesMade    int
	courseLimit    *int32
	courseIsActive bool
	courseClassCnt int
}

func (p *probeRepo) Audited(_ context.Context, fn func(store.Querier) (*store.AuditSpec, error)) error {
	_, e := fn(p)
	return e
}
func (p *probeRepo) Enroll(_ context.Context, _ store.Querier, _ int64, ids []uuid.UUID, _ uuid.UUID) ([]uuid.UUID, error) {
	return ids, nil
}
func (p *probeRepo) CourseCampaignLinksFor(context.Context, int64) (store.CourseCampaignLinks, error) {
	i := int64(9)
	return store.CourseCampaignLinks{EnrollmentID: &i}, nil
}
func (p *probeRepo) Start(context.Context, store.Querier, string, string, int, *uuid.UUID) (int64, error) {
	return 1, nil
}
func (p *probeRepo) Finish(context.Context, store.Querier, int64, int, int, []store.ImportFailure, string) error {
	return nil
}
func (p *probeRepo) CreateCampaign(_ context.Context, _ store.Querier, c store.CampaignInput) (int64, error) {
	p.pts = c.Points
	p.campaignsMade++
	return 7, nil
}
func (p *probeRepo) CreateCourse(_ context.Context, _ store.Querier, in store.CourseInput) (int64, error) {
	p.courseLimit = in.LimitPoints
	p.courseIsActive = in.IsActive
	p.courseClassCnt = in.ClassCount
	p.coursesMade++
	return 11, nil
}
func (p *probeRepo) Staff(context.Context) ([]store.StaffRow, error) { return nil, nil }

// probeStaffRepo is the staff aggregate's repo with only Staff served:
// ImportCourses lists staff to resolve teacher emails, nothing else.
type probeStaffRepo struct{ adminStaffRepo }

func (probeStaffRepo) Staff(context.Context) ([]store.StaffRow, error) { return nil, nil }
func (p *probeRepo) Campaigns(context.Context, string) ([]domain.Campaign, error) {
	return nil, nil
}
func TestStaffProbeRetry(t *testing.T) {
	p, _, deps, id, _ := bulkAdjustFixture(t)
	actor := domain.User{ID: uuid.New()}
	// One intentional action, submitted twice (lost response): the same
	// operation id makes the retry resume, not deduct again (S04).
	op := uuid.New()
	for i := 0; i < 2; i++ {
		r, e := p.BulkAdjustByPreset(context.Background(), 7, []string{"W240001"}, actor, op)
		if e != nil || r.Applied != 1 {
			t.Fatal(e, r)
		}
	}
	if deps.balances[id] != 90 || len(deps.appended) != 1 {
		t.Fatalf("one action retried after lost response: balance %d, entries %d", deps.balances[id], len(deps.appended))
	}
	// A new deliberate action carries a new id and deducts again.
	r, e := p.BulkAdjustByPreset(context.Background(), 7, []string{"W240001"}, actor, uuid.New())
	if e != nil || r.Applied != 1 {
		t.Fatal(e, r)
	}
	if deps.balances[id] != 80 {
		t.Fatalf("second intentional action: balance %d, want 80", deps.balances[id])
	}
}
func TestStaffProbeEnroll(t *testing.T) {
	_, students, deps, id, _ := bulkAdjustFixture(t)
	p := &probeRepo{}
	a := &Admin{Courses: &AdminCourses{repo: p, tx: p, ledger: NewLedger(fakeBulkTx{}, deps, deps, deps, deps, deps, deps, deps, nil, nil)}}
	ctx := context.Background()
	actor := domain.User{ID: uuid.New()}
	r, e := a.Enroll(ctx, 1, []uuid.UUID{id}, actor)
	if e != nil || len(r.AwardFailures) != 1 {
		t.Fatal(r, e)
	}
	data, e := xlsx.Write("Test", [][]string{{"wcode"}, {"W240001"}})
	if e != nil {
		t.Fatal(e)
	}
	out, e := NewImporter(p, students, p, a, nil).ImportEnrollments(ctx, 1, data, "test.xlsx", actor)
	if e != nil {
		t.Fatal(e)
	}
	if len(out.Failures) == 0 {
		t.Fatalf("service reports %v but workbook returns %+v", r.AwardFailures[0].Code, out)
	}
}
func TestStaffProbeOverflow(t *testing.T) {
	p := &probeRepo{}
	a := &Admin{Courses: &AdminCourses{repo: p, tx: p}}
	data, e := xlsx.Write("Test", [][]string{{"code", "name", "kind", "points"}, {"T01", "Reward Test", "normal", "4294967306"}})
	if e != nil {
		t.Fatal(e)
	}
	out, e := NewImporter(p, nil, p, a, nil).ImportCampaigns(context.Background(), data, "test.xlsx", domain.User{})
	if e != nil {
		t.Fatal(e)
	}
	if out.Succeeded != 0 {
		t.Fatalf("input 4294967306 saved as %d, result %+v", p.pts, out)
	}
}

// S06 boundary tables: domain ceilings reject int32-max limits while
// accepting the cap exactly; imports keep valid rows beside invalid
// ones, with blank bools/limits taking their documented defaults.
func TestStaffProbeNumericBoundaries(t *testing.T) {
	i32 := func(v int32) *int32 { return &v }
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

	campaignCases := []struct {
		name   string
		points int32
		limit  *int32
		field  string // "" means valid
	}{
		{"points at max, blank limit", domain.MaxAwardPoints, nil, ""},
		{"points over max", domain.MaxAwardPoints + 1, nil, "points"},
		{"points int32 max", 2147483647, nil, "points"},
		{"points zero", 0, nil, "points"},
		{"limit 1", 10, i32(1), ""},
		{"limit at cap", 10, i32(domain.MaxPointsLimit), ""},
		{"limit over cap", 10, i32(domain.MaxPointsLimit + 1), "limit_per_student"},
		{"limit int32 max", 10, i32(2147483647), "limit_per_student"},
		{"limit zero", 10, i32(0), "limit_per_student"},
	}
	for _, tc := range campaignCases {
		verr := domain.ValidateCampaign("Boundary campaign", domain.KindNormal, tc.points, tc.limit)
		got := ""
		if verr != nil {
			got = verr.Field
		}
		if got != tc.field {
			t.Errorf("ValidateCampaign %s: field=%q, want %q (verr=%v)", tc.name, got, tc.field, verr)
		}
	}
	courseCases := []struct {
		name  string
		limit *int32
		field string
	}{
		{"blank limit", nil, ""},
		{"limit 1", i32(1), ""},
		{"limit at cap", i32(domain.MaxPointsLimit), ""},
		{"limit over cap", i32(domain.MaxPointsLimit + 1), "limit_participation_points"},
		{"limit int32 max", i32(2147483647), "limit_participation_points"},
		{"limit zero", i32(0), "limit_participation_points"},
	}
	for _, tc := range courseCases {
		verr := domain.ValidateCourse("Boundary course", start, end, 0, nil, tc.limit)
		got := ""
		if verr != nil {
			got = verr.Field
		}
		if got != tc.field {
			t.Errorf("ValidateCourse %s: field=%q, want %q (verr=%v)", tc.name, got, tc.field, verr)
		}
	}

	// Campaigns import: valid rows land beside invalid ones; blank
	// limit/is_active keep defaults (unlimited, active).
	p := &probeRepo{}
	a := &Admin{Courses: &AdminCourses{repo: p, tx: p}}
	data, err := xlsx.Write("Test", [][]string{
		{"code", "name", "kind", "points", "limit_per_student", "is_active"},
		{"C01", "Valid Max Points", "normal", "1000", "", ""},
		{"C02", "Too Many Points", "normal", "1001", "", "true"},
		{"C03", "Huge Limit", "normal", "10", "2147483647", "true"},
		{"C04", "Bad Bool", "normal", "10", "", "maybe"},
		{"C05", "Valid Max Limit", "normal", "10", "100000", "false"},
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := NewImporter(p, nil, p, a, nil).ImportCampaigns(context.Background(), data, "test.xlsx", domain.User{ID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if out.Succeeded != 2 || len(out.Failures) != 3 {
		t.Fatalf("campaigns import: %+v, want succeeded=2 failures=3", out)
	}
	wantRows := []int{3, 4, 5}
	for i, row := range wantRows {
		if out.Failures[i].Row != row {
			t.Fatalf("campaign failure %d at row %d, want row %d (%+v)", i, out.Failures[i].Row, row, out.Failures)
		}
	}

	// Courses import: same shape. Blank is_active defaults true and a
	// blank limit stays blank; int32-max and cap+1 limits are refused
	// by the domain ceiling; the cap itself lands.
	p2 := &probeRepo{}
	a2 := &Admin{
		Courses:    &AdminCourses{repo: p2, tx: p2},
		AdminStaff: &AdminStaff{repo: probeStaffRepo{}},
	}
	cdata, err := xlsx.Write("Test", [][]string{
		{"name", "starts_on", "ends_on", "is_active", "limit_participation_points"},
		{"Valid Blank Course", "2026-10-01", "2026-12-20", "", ""},
		{"Bad Bool Course", "2026-10-01", "2026-12-20", "maybe", ""},
		{"Huge Limit Course", "2026-10-01", "2026-12-20", "true", "2147483647"},
		{"Over Limit Course", "2026-10-01", "2026-12-20", "true", "100001"},
		{"Max Limit Course", "2026-10-01", "2026-12-20", "false", "100000"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cout, err := NewImporter(p2, nil, p2, a2, nil).ImportCourses(context.Background(), cdata, "test.xlsx", domain.User{ID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if cout.Succeeded != 2 || len(cout.Failures) != 3 {
		t.Fatalf("courses import: %+v, want succeeded=2 failures=3", cout)
	}
	for i, row := range wantRows {
		if cout.Failures[i].Row != row {
			t.Fatalf("course failure %d at row %d, want row %d (%+v)", i, cout.Failures[i].Row, row, cout.Failures)
		}
	}
	if p2.courseLimit == nil || *p2.courseLimit != domain.MaxPointsLimit || p2.courseIsActive {
		t.Fatalf("last landed course limit/active = %v/%v, want 100000/false", p2.courseLimit, p2.courseIsActive)
	}
}

// S05 DB truthfulness: duplicate rows dedupe (first wins), Enrolled is
// distinct students enrolled after the call, and the already-paid /
// already-enrolled / no-campaign partition is returned AND persisted
// in the import audit row.
func TestStaffProbeEnrollmentImportBreakdown(t *testing.T) {
	pool := testdb.Open(t)
	fx := newParityFixture(t, pool)
	db := store.New(pool)
	ledger := testLedger(db, nil)
	admin := NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), ledger, TestPhoneCrypto())
	imp := NewImporter(db, db.Students(), db.Imports(), admin, ledger)
	ctx := context.Background()

	var wcode1 string
	if err := pool.QueryRow(ctx, `select wcode from students where id = $1`, fx.studentID).Scan(&wcode1); err != nil {
		t.Fatal(err)
	}
	// First student is already enrolled and already paid by the fixture path.
	res, err := admin.Enroll(ctx, fx.courseID, []uuid.UUID{fx.studentID}, fx.actor)
	if err != nil || res.Added != 1 || res.Awarded != 1 || res.AlreadyPaid != 0 || res.NoCampaign {
		t.Fatalf("first enroll: %+v err=%v, want added=1 awarded=1 alreadyPaid=0 noCampaign=false", res, err)
	}
	res, err = admin.Enroll(ctx, fx.courseID, []uuid.UUID{fx.studentID}, fx.actor)
	if err != nil || res.Added != 0 || res.Awarded != 0 || res.AlreadyPaid != 1 {
		t.Fatalf("re-enroll: %+v err=%v, want added=0 awarded=0 alreadyPaid=1", res, err)
	}

	wcode2 := nextWCode(t, pool)
	var student2 uuid.UUID
	ph0812 := TestPhoneCrypto().Hash("0812345678")
	pe0812, _ := TestPhoneCrypto().Encrypt("0812345678")
	if err := pool.QueryRow(ctx, `insert into students (wcode, first_name_en, last_name_en, phone_hash, phone_enc) values ($1, 'Second', 'Kid', $2, $3) returning id`, wcode2, ph0812, pe0812).Scan(&student2); err != nil {
		t.Fatal(err)
	}

	// Duplicate row for student 1 (dropped, first wins), then student 2.
	data, err := xlsx.Write("Enrollments", [][]string{{"wcode"}, {wcode1}, {wcode1}, {wcode2}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := imp.ImportEnrollments(ctx, fx.courseID, data, "enrollments.xlsx", fx.actor)
	if err != nil {
		t.Fatal(err)
	}
	if out.Total != 3 || out.Succeeded != 2 || len(out.Failures) != 0 {
		t.Fatalf("import: %+v, want total=3 succeeded=2 (distinct) failures=0", out)
	}
	if out.Enrolled != 2 || out.AlreadyEnrolled != 1 || out.Awarded != 1 || out.AlreadyPaid != 1 || out.AwardRefused != 0 || out.NoCampaign != 0 {
		t.Fatalf("breakdown: enrolled=%d alreadyEnrolled=%d awarded=%d alreadyPaid=%d refused=%d noCampaign=%d, want 2/1/1/1/0/0",
			out.Enrolled, out.AlreadyEnrolled, out.Awarded, out.AlreadyPaid, out.AwardRefused, out.NoCampaign)
	}
	if bal := ledgerBalance(t, pool, fx.studentID); bal != 25 {
		t.Fatalf("student1 balance = %d, want 25 (paid once despite duplicate rows)", bal)
	}
	if bal := ledgerBalance(t, pool, student2); bal != 25 {
		t.Fatalf("student2 balance = %d, want 25 (new enrolment award)", bal)
	}
	// Persisted breakdown in the import audit row.
	var after string
	if err := pool.QueryRow(ctx, `select after::text from audit_log where action = $1 and entity_id = $2 order by id desc limit 1`, ActImport, fmt.Sprint(out.BatchID)).Scan(&after); err != nil {
		t.Fatalf("import audit row: %v", err)
	}
	for _, frag := range []string{"already_paid", "already_enrolled", "no_campaign", "enrolled"} {
		if !strings.Contains(after, frag) {
			t.Fatalf("import audit after %s missing %q", after, frag)
		}
	}

	// No-campaign course: enrolled, but nobody can be awarded.
	var course2 int64
	if err := pool.QueryRow(ctx, `insert into courses (name, starts_on, ends_on, teacher_id) values ($1, current_date - 1, current_date + 30, $2) returning id`, "No campaign course "+uuid.NewString()[:8], fx.actor.ID).Scan(&course2); err != nil {
		t.Fatal(err)
	}
	wcode3 := nextWCode(t, pool)
	var student3 uuid.UUID
	ph0812b := TestPhoneCrypto().Hash("0812345678")
	pe0812b, _ := TestPhoneCrypto().Encrypt("0812345678")
	if err := pool.QueryRow(ctx, `insert into students (wcode, first_name_en, last_name_en, phone_hash, phone_enc) values ($1, 'Third', 'Kid', $2, $3) returning id`, wcode3, ph0812b, pe0812b).Scan(&student3); err != nil {
		t.Fatal(err)
	}
	data2, err := xlsx.Write("Enrollments", [][]string{{"wcode"}, {wcode3}, {wcode3}})
	if err != nil {
		t.Fatal(err)
	}
	out2, err := imp.ImportEnrollments(ctx, course2, data2, "enrollments.xlsx", fx.actor)
	if err != nil {
		t.Fatal(err)
	}
	if out2.Enrolled != 1 || out2.Succeeded != 1 || out2.AlreadyEnrolled != 0 || out2.Awarded != 0 || out2.AlreadyPaid != 0 || out2.NoCampaign != 1 || out2.AwardRefused != 0 {
		t.Fatalf("no-campaign import: %+v, want enrolled=1 noCampaign=1 awarded=0 alreadyPaid=0 refused=0", out2)
	}
}
