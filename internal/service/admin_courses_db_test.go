package service_test

import (
	"context"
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
	admin := service.NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), nil)

	var studentID uuid.UUID
	wcode := fmt.Sprintf("W%06d", uuid.New().ID()%1000000)
	if err := pool.QueryRow(ctx, `insert into students (wcode, first_name_en, last_name_en, phone) values ($1, 'Roster', 'Kid', '0812345678') returning id`, wcode).Scan(&studentID); err != nil {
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
}
