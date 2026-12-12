package service

import (
	"context"
	"github.com/google/uuid"
	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/xlsx"
	"testing"
)

type probeRepo struct {
	adminCoursesRepo
	fakeBulkQuerier
	pts int32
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
	return 7, nil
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
