package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/warwick/checkin/internal/store"
)

// fakeCourseLinksRepo is an embedded-interface stub: only the links read is
// overridden, any other call panics on the nil embedded interface.
type fakeCourseLinksRepo struct {
	adminCoursesRepo
	links store.CourseCampaignLinks
}

func (f *fakeCourseLinksRepo) CourseCampaignLinksFor(_ context.Context, _ int64) (store.CourseCampaignLinks, error) {
	return f.links, nil
}

// The wire sends other_campaign_ids as [] rather than null, so the service
// construction guarantees a non-nil slice even when the store row has none.
func TestCourseCampaignsOtherIDsNeverNil(t *testing.T) {
	att, enr := int64(1), int64(2)
	courses := &AdminCourses{repo: &fakeCourseLinksRepo{links: store.CourseCampaignLinks{
		AttendanceID: &att,
		EnrollmentID: &enr,
		OtherIDs:     nil,
	}}}

	got, err := courses.CourseCampaigns(context.Background(), 9)
	if err != nil {
		t.Fatalf("CourseCampaigns: %v", err)
	}
	if got.OtherIDs == nil {
		t.Fatal("OtherIDs is nil, want non-nil empty slice")
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal links: %v", err)
	}
	want := `{"attendance_campaign_id":1,"enrollment_campaign_id":2,"other_campaign_ids":[],"link_revision":"a:1|e:2|o:"}`
	if string(raw) != want {
		t.Fatalf("links wire:\n got %s\nwant %s", raw, want)
	}
}
