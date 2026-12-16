package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// S15: enrol and removal each commit exactly one actor audit per actual
// membership change; replays and no-ops write no history.
// S03: a stale link revision is refused, the loaded revision saves.
func TestStaffProbeRosterAuditAndLinkRevision(t *testing.T) {
	pool := testdb.Open(t)
	db := store.New(pool)
	ctx := context.Background()
	tag := strings.ReplaceAll(uuid.NewString()[:8], "-", "")

	var actorID uuid.UUID
	if err := pool.QueryRow(ctx, `insert into users (email, full_name, password_hash, role_id)
		select $1, 'Roster Actor', 'x', id from roles order by id limit 1 returning id`, "roster-"+tag+"@test.local").Scan(&actorID); err != nil {
		t.Fatalf("actor seed: %v", err)
	}
	actor := domain.User{ID: actorID}
	admin := service.NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), nil, service.TestPhoneCrypto())

	var studentID uuid.UUID
	wcode := fmt.Sprintf("W%06d", uuid.New().ID()%1000000)
	ph0812 := service.TestPhoneCrypto().Hash("0812345678")
	pe0812, _ := service.TestPhoneCrypto().Encrypt("0812345678")
	if err := pool.QueryRow(ctx, `insert into students (wcode, first_name_en, last_name_en, phone_hash, phone_enc) values ($1, 'Roster', 'Kid', $2, $3) returning id`, wcode, ph0812, pe0812).Scan(&studentID); err != nil {
		t.Fatalf("student seed: %v", err)
	}

	start := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	courseID, err := admin.CreateCourse(ctx, service.CourseDraft{
		Name: "Roster course " + tag, StartsOn: start, EndsOn: end, IsActive: true, ClassCount: 0,
	}, actor)
	if err != nil {
		t.Fatalf("create course: %v", err)
	}

	count := func(action string) int {
		var n int
		if err := pool.QueryRow(ctx, `select count(*) from audit_log where action = $1 and entity_id = $2`, action, studentID.String()).Scan(&n); err != nil {
			t.Fatalf("audit count: %v", err)
		}
		return n
	}

	res, err := admin.Enroll(ctx, courseID, []uuid.UUID{studentID}, actor)
	if err != nil || res.Added != 1 {
		t.Fatalf("enroll: %+v err=%v", res, err)
	}
	if n := count(service.ActEnrollAdd); n != 1 {
		t.Fatalf("enrollment.add audits = %d, want 1", n)
	}
	res, err = admin.Enroll(ctx, courseID, []uuid.UUID{studentID}, actor)
	if err != nil || res.Added != 0 {
		t.Fatalf("replay enroll: %+v err=%v", res, err)
	}
	if n := count(service.ActEnrollAdd); n != 1 {
		t.Fatalf("replay wrote history: audits = %d, want 1", n)
	}

	if err := admin.Unenroll(ctx, courseID, studentID, actor); err != nil {
		t.Fatalf("unenroll: %v", err)
	}
	if n := count(service.ActEnrollRemove); n != 1 {
		t.Fatalf("enrollment.remove audits = %d, want 1", n)
	}
	if err := admin.Unenroll(ctx, courseID, studentID, actor); err == nil {
		t.Fatal("second unenroll should be NotFound")
	}
	if n := count(service.ActEnrollRemove); n != 1 {
		t.Fatalf("no-op removal wrote history: audits = %d, want 1", n)
	}

	// S03 stale-save: seed a campaign, attach it, then save with a bogus
	// revision (conflict) and with the loaded revision (success).
	campID, err := admin.CreateCampaign(ctx, service.CampaignDraft{Code: "ROS" + tag, Name: "Roster camp", Kind: domain.KindAttendance, Points: 10}, actor)
	if err != nil {
		t.Fatalf("create campaign: %v", err)
	}
	links, err := admin.CourseCampaigns(ctx, courseID)
	if err != nil || links.LinkRevision == "" {
		t.Fatalf("links: %+v err=%v", links, err)
	}
	draft := service.CourseDraft{
		Name: "Roster course " + tag, StartsOn: start, EndsOn: end, IsActive: true,
		AttendanceCampaign: &campID, ExpectedLinkRevision: "a:-|e:-|o:BOGUS",
	}
	if err := admin.UpdateCourse(ctx, courseID, draft, actor); err == nil {
		t.Fatal("stale revision save must conflict")
	}
	draft.ExpectedLinkRevision = links.LinkRevision
	if err := admin.UpdateCourse(ctx, courseID, draft, actor); err != nil {
		t.Fatalf("loaded-revision save: %v", err)
	}
	after, err := admin.CourseCampaigns(ctx, courseID)
	if err != nil || after.AttendanceID == nil || *after.AttendanceID != campID {
		t.Fatalf("links after save: %+v err=%v", after, err)
	}

	// S15: audit CONTENT. The first removal's row must name the actor and
	// carry course_id/student_id/enrolled_by; a bogus actor (uuid not in
	// users) fails the audit FK and leaves the membership untouched; a
	// re-add is a distinct episode from the one removed before it.
	memberCount := func() int {
		var n int
		if err := pool.QueryRow(ctx, `select count(*) from enrollments where course_id = $1 and student_id = $2`, courseID, studentID).Scan(&n); err != nil {
			t.Fatalf("membership count: %v", err)
		}
		return n
	}
	episode := func() (time.Time, uuid.UUID) {
		var at time.Time
		var by *uuid.UUID
		if err := pool.QueryRow(ctx, `select enrolled_at, enrolled_by from enrollments where course_id = $1 and student_id = $2`, courseID, studentID).Scan(&at, &by); err != nil {
			t.Fatalf("read enrolment episode: %v", err)
		}
		if by == nil {
			t.Fatal("enrolment episode has no enrolled_by")
		}
		return at, *by
	}
	readRemove := func(desc bool) (uuid.UUID, map[string]any) {
		q := `select actor_id, after from audit_log where action = $1 and entity_id = $2 order by id asc limit 1`
		if desc {
			q = strings.Replace(q, "asc", "desc", 1)
		}
		var actorPtr *uuid.UUID
		var raw []byte
		if err := pool.QueryRow(ctx, q, service.ActEnrollRemove, studentID.String()).Scan(&actorPtr, &raw); err != nil {
			t.Fatalf("read removal audit: %v", err)
		}
		if actorPtr == nil {
			t.Fatal("removal audit has no actor_id")
		}
		var after map[string]any
		if err := json.Unmarshal(raw, &after); err != nil {
			t.Fatalf("removal audit after is not JSON object: %v (%s)", err, raw)
		}
		return *actorPtr, after
	}
	checkRemove := func(gotActor uuid.UUID, after map[string]any) {
		if gotActor != actorID {
			t.Fatalf("removal audit actor_id = %v, want %v", gotActor, actorID)
		}
		if after["course_id"] != float64(courseID) {
			t.Fatalf("removal audit after.course_id = %v, want %d (%v)", after["course_id"], courseID, after)
		}
		if after["student_id"] != studentID.String() {
			t.Fatalf("removal audit after.student_id = %v, want %s", after["student_id"], studentID)
		}
		if after["enrolled_by"] != actorID.String() {
			t.Fatalf("removal audit after.enrolled_by = %v, want %s", after["enrolled_by"], actorID)
		}
		if after["change"] != "removed" {
			t.Fatalf("removal audit after.change = %v, want removed", after["change"])
		}
		if at, ok := after["enrolled_at"].(string); !ok || at == "" {
			t.Fatalf("removal audit after.enrolled_at missing: %v", after)
		}
	}
	firstActor, firstAfter := readRemove(false)
	checkRemove(firstActor, firstAfter)

	res, err = admin.Enroll(ctx, courseID, []uuid.UUID{studentID}, actor)
	if err != nil || res.Added != 1 {
		t.Fatalf("re-enroll episode 2: %+v err=%v", res, err)
	}
	if n := count(service.ActEnrollAdd); n != 2 {
		t.Fatalf("enrollment.add audits after re-enroll = %d, want 2", n)
	}
	ep2At, ep2By := episode()
	if ep2By != actorID {
		t.Fatalf("episode 2 enrolled_by = %v, want %v", ep2By, actorID)
	}

	bogusActor := domain.User{ID: uuid.New()}
	removeBefore := count(service.ActEnrollRemove)
	if err := admin.Unenroll(ctx, courseID, studentID, bogusActor); err == nil {
		t.Fatal("unenroll with bogus actor must fail the audit FK")
	}
	if n := memberCount(); n != 1 {
		t.Fatalf("forced audit failure changed membership: count = %d, want 1", n)
	}
	if n := count(service.ActEnrollRemove); n != removeBefore {
		t.Fatalf("forced audit failure wrote a removal audit: count = %d, want %d", n, removeBefore)
	}

	if err := admin.Unenroll(ctx, courseID, studentID, actor); err != nil {
		t.Fatalf("unenroll episode 2: %v", err)
	}
	if n := count(service.ActEnrollRemove); n != 2 {
		t.Fatalf("enrollment.remove audits = %d, want 2", n)
	}
	if n := memberCount(); n != 0 {
		t.Fatalf("membership after episode-2 removal = %d, want 0", n)
	}
	latestActor, latestAfter := readRemove(true)
	checkRemove(latestActor, latestAfter)
	if atStr, _ := latestAfter["enrolled_at"].(string); atStr != "" {
		gotAt, perr := time.Parse(time.RFC3339, atStr)
		if perr != nil || !gotAt.Equal(ep2At.Truncate(time.Second)) {
			t.Fatalf("latest removal enrolled_at = %q (parse err %v), want episode 2 at %v", atStr, perr, ep2At.Truncate(time.Second))
		}
	}

	res, err = admin.Enroll(ctx, courseID, []uuid.UUID{studentID}, actor)
	if err != nil || res.Added != 1 {
		t.Fatalf("re-enroll episode 3: %+v err=%v", res, err)
	}
	if n := count(service.ActEnrollAdd); n != 3 {
		t.Fatalf("enrollment.add audits after second re-enroll = %d, want 3", n)
	}
	ep3At, _ := episode()
	if !ep3At.After(ep2At) {
		t.Fatalf("re-added episode is not distinct: episode3 enrolled_at %v, episode2 %v", ep3At, ep2At)
	}
}
