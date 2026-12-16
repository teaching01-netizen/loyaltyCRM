package service

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
	"github.com/warwick/checkin/internal/xlsx"
)

// Parity features (docs/architecture/07-source-vs-rebuild-diff.md):
// enrolment auto-award, per-class campaign limits, role lifecycle,
// adjustment presets, specify-course scoping, and spreadsheet import.
// All need a real database (via testdb.Open), like the race suite.

type parityFixture struct {
	courseID     int64
	session1     int64
	session2     int64
	studentID    uuid.UUID
	enrollCampID int64
	attendCampID int64
	actor        domain.User
}

func newParityFixture(t *testing.T, pool *pgxpool.Pool) parityFixture {
	t.Helper()
	ctx := context.Background()
	tag := uuid.NewString()[:8]

	var actorID uuid.UUID
	if err := pool.QueryRow(ctx, `
		insert into users (email, full_name, password_hash, role_id)
		select $1, 'Parity Admin', 'x', r.id from roles r where r.name = 'Administrator'
		returning id`, "parity-"+tag+"@test.local").Scan(&actorID); err != nil {
		t.Fatalf("actor: %v", err)
	}
	one := int32(1)
	_ = one
	var enrollCamp, attendCamp int64
	if err := pool.QueryRow(ctx, `
		insert into campaigns (name, kind, points, limit_per_student)
		values ($1, 'enrollment', 25, 1) returning id`, "Parity enrol "+tag).Scan(&enrollCamp); err != nil {
		t.Fatalf("enroll campaign: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		insert into campaigns (name, kind, points, limit_per_student)
		values ($1, 'attendance', 10, 1) returning id`, "Parity attend "+tag).Scan(&attendCamp); err != nil {
		t.Fatalf("attend campaign: %v", err)
	}
	var courseID int64
	if err := pool.QueryRow(ctx, `
		insert into courses (name, starts_on, ends_on, teacher_id)
		values ($1, current_date - 1, current_date + 30, $2) returning id`,
		"Parity course "+tag, actorID).Scan(&courseID); err != nil {
		t.Fatalf("course: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		insert into course_campaigns (course_id, campaign_id, purpose) values
			($1, $2, 'enrollment'), ($1, $3, 'attendance')`,
		courseID, enrollCamp, attendCamp); err != nil {
		t.Fatalf("links: %v", err)
	}
	var s1, s2 int64
	if err := pool.QueryRow(ctx, `
		insert into attendance_sessions (course_id, campaign_id, seq, name, status)
		values ($1, $2, 1, 'Parity class 1', 'live') returning id`,
		courseID, attendCamp).Scan(&s1); err != nil {
		t.Fatalf("session1: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		insert into attendance_sessions (course_id, campaign_id, seq, name, status)
		values ($1, $2, 2, 'Parity class 2', 'live') returning id`,
		courseID, attendCamp).Scan(&s2); err != nil {
		t.Fatalf("session2: %v", err)
	}
	var studentID uuid.UUID
	for attempt := 0; ; attempt++ {
		wcode := nextWCode(t, pool)
		ph0812 := TestPhoneCrypto().Hash("0812345678")
		pe0812, _ := TestPhoneCrypto().Encrypt("0812345678")
		err := pool.QueryRow(ctx, `
			insert into students (wcode, first_name_en, last_name_en, phone_hash, phone_enc)
			values ($1, 'Parity', $2, $3, $4) returning id`,
			wcode, tag, ph0812, pe0812).Scan(&studentID)
		if err == nil {
			break
		}
		if !store.IsUniqueViolation(err, "students_wcode_key") || attempt >= 5 {
			t.Fatalf("student: %v", err)
		}
	}
	return parityFixture{
		courseID: courseID, session1: s1, session2: s2, studentID: studentID,
		enrollCampID: enrollCamp, attendCampID: attendCamp,
		actor: domain.User{ID: actorID, FullName: "Parity Admin", IsActive: true, Role: domain.Role{Name: "Administrator", Permissions: domain.AllPermissions}},
	}
}

func TestEnrollAwardsEnrollmentCampaignOnce(t *testing.T) {
	pool := testdb.Open(t)
	fx := newParityFixture(t, pool)
	ledger := testLedger(store.New(pool), nil)
	admin := NewAdmin(store.New(pool), store.NewAdmin(pool), store.NewStudentSessions(pool), store.NewUsers(pool), ledger, TestPhoneCrypto())
	ctx := context.Background()

	res, err := admin.Enroll(ctx, fx.courseID, []uuid.UUID{fx.studentID}, fx.actor)
	if err != nil {
		t.Fatalf("enroll: %v", err)
	}
	if res.Added != 1 || res.Awarded != 1 || len(res.AwardFailures) != 0 {
		t.Fatalf("first enroll: got %+v, want added=1 awarded=1 failures=0", res)
	}
	if bal := ledgerBalance(t, pool, fx.studentID); bal != 25 {
		t.Fatalf("balance after enroll: got %d, want 25", bal)
	}

	res, err = admin.Enroll(ctx, fx.courseID, []uuid.UUID{fx.studentID}, fx.actor)
	if err != nil {
		t.Fatalf("re-enroll: %v", err)
	}
	if res.Added != 0 || res.Awarded != 0 {
		t.Fatalf("re-enroll: got %+v, want added=0 awarded=0 (no double pay)", res)
	}
	if bal := ledgerBalance(t, pool, fx.studentID); bal != 25 {
		t.Fatalf("balance after re-enroll: got %d, want 25", bal)
	}
	ledgerDrift(t, pool, fx.studentID)
}

// The manual door (AwardClass) is bounded by the per-class participation
// cap only (e9a339b): the campaign limit bounds the automatic scan award,
// not a teacher's manual award. So with no class cap set, repeat manual
// awards in the same class pay; once the class cap is set, the award that
// would cross it is refused LIMIT_REACHED.
func TestClassAwardManualDoorBoundedByClassCapOnly(t *testing.T) {
	pool := testdb.Open(t)
	fx := newParityFixture(t, pool)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `insert into enrollments (course_id, student_id) values ($1,$2)`,
		fx.courseID, fx.studentID); err != nil {
		t.Fatalf("seed enrolment: %v", err)
	}

	if _, err := ledger.AwardClass(ctx, fx.session1, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("award class 1: %v", err)
	}
	// Same shared campaign (limit 1) but a different class: pays.
	if _, err := ledger.AwardClass(ctx, fx.session2, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("award class 2: %v", err)
	}
	// Same class again: the manual door ignores the campaign limit, and no
	// class cap is set on this course, so it pays too.
	if _, err := ledger.AwardClass(ctx, fx.session1, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("second award in same class (manual door, no cap): %v", err)
	}
	if bal := ledgerBalance(t, pool, fx.studentID); bal != 30 {
		t.Fatalf("balance: got %d, want 30", bal)
	}

	// The class cap is the manual door's only bound: class 1 has paid 20,
	// so a cap of 20 refuses the next class-1 award but class 2 (paid 10)
	// may still reach exactly 20.
	if _, err := pool.Exec(ctx, `update courses set limit_participation_points = 20 where id = $1`, fx.courseID); err != nil {
		t.Fatalf("set class cap: %v", err)
	}
	_, err := ledger.AwardClass(ctx, fx.session1, fx.studentID, 10, fx.actor)
	if err == nil {
		t.Fatal("award past class cap: expected refusal, got success")
	}
	if code := errs.As(err).Code; code != errs.CodeLimitReached {
		t.Fatalf("award past class cap: code %q, want %q", code, errs.CodeLimitReached)
	}
	if bal := ledgerBalance(t, pool, fx.studentID); bal != 30 {
		t.Fatalf("balance after refused award: got %d, want 30", bal)
	}
	if _, err := ledger.AwardClass(ctx, fx.session2, fx.studentID, 10, fx.actor); err != nil {
		t.Fatalf("award class 2 up to cap: %v", err)
	}
	if bal := ledgerBalance(t, pool, fx.studentID); bal != 40 {
		t.Fatalf("balance: got %d, want 40", bal)
	}
	ledgerDrift(t, pool, fx.studentID)
}

func TestRoleCreateDeleteGuards(t *testing.T) {
	pool := testdb.Open(t)
	fx := newParityFixture(t, pool)
	admin := NewAdmin(store.New(pool), store.NewAdmin(pool), store.NewStudentSessions(pool), store.NewUsers(pool), nil, TestPhoneCrypto())
	ctx := context.Background()

	role, err := admin.CreateRole(ctx, "ParityRole-"+fx.actor.ID.String()[:8],
		[]domain.Permission{domain.PermHome}, fx.actor)
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	// In use: refuse.
	if _, err := pool.Exec(ctx, `
		insert into users (email, full_name, password_hash, role_id) values ($1,'Holder','x',$2)`,
		"holder-"+uuid.NewString()[:8]+"@test.local", role.ID); err != nil {
		t.Fatalf("holder: %v", err)
	}
	if err := admin.DeleteRole(ctx, role.ID, fx.actor); err == nil {
		t.Fatal("delete in-use role: expected refusal")
	}
	// Free the role, then delete works.
	if _, err := pool.Exec(ctx, `delete from users where role_id = $1`, role.ID); err != nil {
		t.Fatalf("free role: %v", err)
	}
	if err := admin.DeleteRole(ctx, role.ID, fx.actor); err != nil {
		t.Fatalf("delete free role: %v", err)
	}
}

func TestAdjustByPreset(t *testing.T) {
	pool := testdb.Open(t)
	fx := newParityFixture(t, pool)
	ledger := testLedger(store.New(pool), nil)
	points := NewPoints(store.New(pool), store.NewPoints(pool), store.NewPresets(pool), store.NewStudents(pool), timeBangkok(t), ledger)
	ctx := context.Background()

	preset, err := points.CreatePreset(ctx, "Parity helpful", 15, fx.actor)
	if err != nil {
		t.Fatalf("create preset: %v", err)
	}
	bal, err := points.AdjustByPreset(ctx, fx.studentID, preset.ID, fx.actor, uuid.Nil)
	if err != nil {
		t.Fatalf("adjust by preset: %v", err)
	}
	if bal != 15 {
		t.Fatalf("balance: got %d, want 15", bal)
	}
	if err := points.DeletePreset(ctx, preset.ID, fx.actor); err != nil {
		t.Fatalf("delete preset: %v", err)
	}
	if _, err := points.AdjustByPreset(ctx, fx.studentID, preset.ID, fx.actor, uuid.Nil); err == nil {
		t.Fatal("adjust by deleted preset: expected refusal")
	}
	ledgerDrift(t, pool, fx.studentID)
}

func timeBangkok(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	return loc
}

func TestSpecifyCampaignRequiresLinkedEnrollment(t *testing.T) {
	pool := testdb.Open(t)
	fx := newParityFixture(t, pool)
	ledger := testLedger(store.New(pool), nil)
	ctx := context.Background()

	var specifyID int64
	if err := pool.QueryRow(ctx, `
		insert into campaigns (name, kind, points, limit_per_student, is_active)
		values ('Parity specify', 'specify_course', 30, 1, true) returning id`).Scan(&specifyID); err != nil {
		t.Fatalf("specify campaign: %v", err)
	}
	// Not attached anywhere: refuse before touching the balance.
	if _, err := ledger.AwardCampaign(ctx, specifyID, fx.studentID, fx.actor); err == nil {
		t.Fatal("specify unattached: expected refusal")
	}
	if _, err := pool.Exec(ctx, `
		insert into course_campaigns (course_id, campaign_id, purpose) values ($1,$2,'other')`,
		fx.courseID, specifyID); err != nil {
		t.Fatalf("attach: %v", err)
	}
	// Attached but student not enrolled: refuse.
	if _, err := ledger.AwardCampaign(ctx, specifyID, fx.studentID, fx.actor); err == nil {
		t.Fatal("specify unenrolled: expected refusal")
	}
	if _, err := pool.Exec(ctx, `insert into enrollments (course_id, student_id) values ($1,$2)`,
		fx.courseID, fx.studentID); err != nil {
		t.Fatalf("enrol: %v", err)
	}
	if _, err := ledger.AwardCampaign(ctx, specifyID, fx.studentID, fx.actor); err != nil {
		t.Fatalf("specify enrolled: %v", err)
	}
	if bal := ledgerBalance(t, pool, fx.studentID); bal != 30 {
		t.Fatalf("balance: got %d, want 30", bal)
	}
}

func TestImportStudentsEnrollmentsAndAwards(t *testing.T) {
	pool := testdb.Open(t)
	fx := newParityFixture(t, pool)
	ledger := testLedger(store.New(pool), nil)
	admin := NewAdmin(store.New(pool), store.NewAdmin(pool), store.NewStudentSessions(pool), store.NewUsers(pool), ledger, TestPhoneCrypto())
	imp := NewImporter(store.New(pool), store.NewStudents(pool), store.NewImports(pool), admin, ledger)
	ctx := context.Background()

	wcode := nextWCode(t, pool)
	studentsSheet, err := xlsx.Write("Students", [][]string{
		{"wcode", "first_name", "last_name", "phone"},
		{wcode, "Imported", "Student", "0820000002"},
		{"BROKEN", "Bad", "Row", "0820000003"},
	})
	if err != nil {
		t.Fatalf("write students sheet: %v", err)
	}
	res, err := imp.ImportStudents(ctx, studentsSheet, "students.xlsx", fx.actor)
	if err != nil {
		t.Fatalf("import students: %v", err)
	}
	if res.Succeeded != 1 || len(res.Failures) != 1 || res.Failures[0].Row != 3 {
		t.Fatalf("import students result: %+v, want succeeded=1, one failure at row 3", res)
	}

	enrollSheet, err := xlsx.Write("Enrollments", [][]string{{"wcode"}, {wcode}})
	if err != nil {
		t.Fatalf("write enrollments sheet: %v", err)
	}
	res, err = imp.ImportEnrollments(ctx, fx.courseID, enrollSheet, "enrollments.xlsx", fx.actor)
	if err != nil {
		t.Fatalf("import enrollments: %v", err)
	}
	if res.Succeeded != 1 {
		t.Fatalf("import enrollments: got %+v, want succeeded=1", res)
	}
	// The enrolment campaign (25 pts, limit 1) rode along with the import.
	var studentID uuid.UUID
	if err := pool.QueryRow(ctx, `select id from students where wcode = $1`, wcode).Scan(&studentID); err != nil {
		t.Fatalf("find imported student: %v", err)
	}
	if bal := ledgerBalance(t, pool, studentID); bal != 25 {
		t.Fatalf("imported student balance: got %d, want 25 (enrolment award)", bal)
	}
	ledgerDrift(t, pool, studentID)
}

func TestMediaUploadValidation(t *testing.T) {
	pool := testdb.Open(t)
	fx := newParityFixture(t, pool)
	media := NewMediaService(store.NewMediaStore(pool), nil)
	ctx := context.Background()

	if _, err := media.Upload(ctx, []byte("not an image"), "x.png", fx.actor); err == nil {
		t.Fatal("non-image upload: expected refusal")
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := 0; x < 4; x++ {
		for y := 0; y < 4; y++ {
			img.Set(x, y, color.Black)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	row, err := media.Upload(ctx, buf.Bytes(), "course.png", fx.actor)
	if err != nil {
		t.Fatalf("png upload: %v", err)
	}
	if row.ContentType != "image/png" || row.ID == uuid.Nil {
		t.Fatalf("png upload row: %+v", row)
	}
	got, err := media.Get(ctx, row.ID)
	if err != nil {
		t.Fatalf("get media: %v", err)
	}
	if len(got.Data) != len(buf.Bytes()) {
		t.Fatalf("media round trip: got %d bytes, want %d", len(got.Data), len(buf.Bytes()))
	}
}
func TestImportCampaignsCoursesAndAwards(t *testing.T) {
	pool := testdb.Open(t)
	fx := newParityFixture(t, pool)
	ledger := testLedger(store.New(pool), nil)
	admin := NewAdmin(store.New(pool), store.NewAdmin(pool), store.NewStudentSessions(pool), store.NewUsers(pool), ledger, TestPhoneCrypto())
	imp := NewImporter(store.New(pool), store.NewStudents(pool), store.NewImports(pool), admin, ledger)
	ctx := context.Background()
	tag := uuid.NewString()[:6]

	code := "C9" + tag
	campaignsSheet, err := xlsx.Write("Campaigns", [][]string{
		{"code", "name", "kind", "points", "limit_per_student", "is_active"},
		{code, "Imported normal", "normal", "30", "1", "true"},
		{"BROKEN", "No points", "normal", "abc", "", "true"},
	})
	if err != nil {
		t.Fatalf("write campaigns sheet: %v", err)
	}
	res, err := imp.ImportCampaigns(ctx, campaignsSheet, "campaigns.xlsx", fx.actor)
	if err != nil {
		t.Fatalf("import campaigns: %v", err)
	}
	if res.Succeeded != 1 || len(res.Failures) != 1 {
		t.Fatalf("import campaigns: got %+v, want 1 succeeded + 1 failure", res)
	}

	coursesSheet, err := xlsx.Write("Courses", [][]string{
		{"name", "starts_on", "ends_on", "enrollment_campaign_code"},
		{"Imported course " + tag, "2026-10-01", "2026-12-20", code},
	})
	if err != nil {
		t.Fatalf("write courses sheet: %v", err)
	}
	res, err = imp.ImportCourses(ctx, coursesSheet, "courses.xlsx", fx.actor)
	if err != nil {
		t.Fatalf("import courses: %v", err)
	}
	if res.Succeeded != 1 || len(res.Failures) != 0 {
		t.Fatalf("import courses: got %+v, want 1 succeeded", res)
	}
	var linked int
	if err := pool.QueryRow(ctx, `
		select count(*)::int from course_campaigns cc
		join campaigns c on c.id = cc.campaign_id
		where c.code = $1 and cc.purpose = 'enrollment'`, code).Scan(&linked); err != nil {
		t.Fatalf("count links: %v", err)
	}
	if linked != 1 {
		t.Fatalf("enrolment links for imported campaign: got %d, want 1", linked)
	}

	// Award import: the fixture student by W-code, into the imported campaign.
	var wcode string
	if err := pool.QueryRow(ctx, `select wcode from students where id = $1`, fx.studentID).Scan(&wcode); err != nil {
		t.Fatalf("student wcode: %v", err)
	}
	var importedCampaignID int64
	if err := pool.QueryRow(ctx, `select id from campaigns where code = $1`, code).Scan(&importedCampaignID); err != nil {
		t.Fatalf("campaign id: %v", err)
	}
	awardsSheet, err := xlsx.Write("Awards", [][]string{{"wcode"}, {wcode}, {wcode}})
	if err != nil {
		t.Fatalf("write awards sheet: %v", err)
	}
	res, err = imp.ImportCampaignAwards(ctx, importedCampaignID, awardsSheet, "awards.xlsx", fx.actor)
	if err != nil {
		t.Fatalf("import awards: %v", err)
	}
	// First row pays (30), the duplicate row hits the limit of 1.
	if res.Succeeded != 1 || len(res.Failures) != 1 {
		t.Fatalf("import awards: got %+v, want 1 succeeded + 1 limit refusal", res)
	}
	if bal := ledgerBalance(t, pool, fx.studentID); bal != 30 {
		t.Fatalf("balance after award import: got %d, want 30", bal)
	}
	ledgerDrift(t, pool, fx.studentID)
}
