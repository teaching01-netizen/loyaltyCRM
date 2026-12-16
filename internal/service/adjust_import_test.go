package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// fakeBulkPresets is the preset catalogue BulkAdjustByPreset validates
// against upfront (the same ByID path AdjustByPreset uses per student).
type fakeBulkPresets struct {
	preset    store.AdjustmentPreset
	err       error
	byIDCalls int
}

func (f *fakeBulkPresets) List(context.Context) ([]store.AdjustmentPreset, error) {
	return []store.AdjustmentPreset{f.preset}, nil
}

func (f *fakeBulkPresets) ByID(context.Context, int64) (store.AdjustmentPreset, error) {
	f.byIDCalls++
	return f.preset, f.err
}

func (f *fakeBulkPresets) Create(context.Context, store.Querier, string, int32, uuid.UUID) (store.AdjustmentPreset, error) {
	return f.preset, nil
}

func (f *fakeBulkPresets) Delete(context.Context, store.Querier, int64) error { return nil }

// fakeBulkStudents resolves W-codes the way store.Students.ByWCode does:
// a normalized code or store.ErrNoRows.
type fakeBulkStudents struct {
	byCode map[string]domain.Student
	got    []string
}

func (f *fakeBulkStudents) ByID(_ context.Context, id uuid.UUID) (domain.Student, error) {
	for _, s := range f.byCode {
		if s.ID == id {
			return s, nil
		}
	}
	return domain.Student{}, store.ErrNoRows
}

func (f *fakeBulkStudents) ByWCode(_ context.Context, wcode string) (domain.Student, error) {
	f.got = append(f.got, wcode)
	if s, ok := f.byCode[wcode]; ok {
		return s, nil
	}
	return domain.Student{}, store.ErrNoRows
}

// fakeBulkLedgerDeps backs every Ledger repository interface Adjust needs:
// the balance lock read, the append and the balance move share one map, so
// a below-zero refusal is the real Ledger.Adjust judging real (fake) state,
// not a stubbed error. The write audit lands on fakeBulkQuerier.Exec.
type fakeBulkLedgerDeps struct {
	balances  map[uuid.UUID]int32
	appended  []domain.LedgerEntry
	opHashes  map[string]string
	opTargets map[string]int64
}

func (f *fakeBulkLedgerDeps) EnsureAdjustmentOperation(_ context.Context, _ store.Querier, operationID, actorID uuid.UUID, kind, hash string) (string, error) {
	if f.opHashes == nil {
		f.opHashes = map[string]string{}
	}
	key := operationID.String() + "|" + actorID.String() + "|" + kind
	if existing, ok := f.opHashes[key]; ok {
		return existing, nil
	}
	f.opHashes[key] = hash
	return hash, nil
}

func (f *fakeBulkLedgerDeps) AdjustmentTargetLedgerID(_ context.Context, _ store.Querier, operationID, actorID, studentID uuid.UUID, kind string) (int64, bool, error) {
	id, ok := f.opTargets[operationID.String()+"|"+actorID.String()+"|"+kind+"|"+studentID.String()]
	return id, ok, nil
}

func (f *fakeBulkLedgerDeps) InsertAdjustmentTarget(_ context.Context, _ store.Querier, operationID, actorID, studentID uuid.UUID, kind string, ledgerID int64, _ int32) error {
	if f.opTargets == nil {
		f.opTargets = map[string]int64{}
	}
	f.opTargets[operationID.String()+"|"+actorID.String()+"|"+kind+"|"+studentID.String()] = ledgerID
	return nil
}

func (f *fakeBulkLedgerDeps) LockBalance(_ context.Context, _ store.Querier, studentID uuid.UUID) (int32, error) {
	return f.balances[studentID], nil
}

func (f *fakeBulkLedgerDeps) CampaignByID(context.Context, store.Querier, int64) (domain.Campaign, error) {
	return domain.Campaign{}, store.ErrNoRows
}

func (f *fakeBulkLedgerDeps) AppendEntry(_ context.Context, _ store.Querier, e domain.LedgerEntry) (int64, error) {
	f.appended = append(f.appended, e)
	return int64(len(f.appended)), nil
}

func (f *fakeBulkLedgerDeps) AddToBalance(_ context.Context, _ store.Querier, studentID uuid.UUID, delta int32) (int32, error) {
	f.balances[studentID] += delta
	return f.balances[studentID], nil
}

func (f *fakeBulkLedgerDeps) EntryByID(context.Context, store.Querier, int64) (domain.LedgerEntry, error) {
	return domain.LedgerEntry{}, store.ErrNoRows
}

func (f *fakeBulkLedgerDeps) ExistsCorrectionForEntry(context.Context, store.Querier, int64) (bool, error) {
	return false, nil
}

func (f *fakeBulkLedgerDeps) EnrollmentAwardPaid(context.Context, store.Querier, uuid.UUID, int64, int64) (bool, error) {
	return false, nil
}

func (f *fakeBulkLedgerDeps) CourseSessionsForAward(context.Context, store.Querier, int64) (domain.Session, error) {
	return domain.Session{}, store.ErrNoRows
}

func (f *fakeBulkLedgerDeps) RewardByIDTx(context.Context, store.Querier, int64) (store.Reward, error) {
	return store.Reward{}, store.ErrNoRows
}

func (f *fakeBulkLedgerDeps) RedemptionForStudent(context.Context, store.Querier, int64, uuid.UUID) (store.RedemptionRow, error) {
	return store.RedemptionRow{}, store.ErrNoRows
}

func (f *fakeBulkLedgerDeps) CreateRedemption(context.Context, store.Querier, uuid.UUID, int64, int32) (int64, error) {
	return 0, nil
}

func (f *fakeBulkLedgerDeps) ActiveRedemptionExists(context.Context, store.Querier, uuid.UUID, int64) (bool, error) {
	return false, nil
}

func (f *fakeBulkLedgerDeps) SpendEntryID(context.Context, store.Querier, int64) (int64, error) {
	return 0, nil
}

func (f *fakeBulkLedgerDeps) SetRedemptionStatus(context.Context, store.Querier, int64, domain.RedemptionStatus, string, *uuid.UUID) error {
	return nil
}

func (f *fakeBulkLedgerDeps) CampaignCourseIDs(context.Context, store.Querier, int64) ([]int64, error) {
	return nil, nil
}

func (f *fakeBulkLedgerDeps) IsEnrolledQ(context.Context, store.Querier, int64, uuid.UUID) (bool, error) {
	return false, nil
}

func (f *fakeBulkLedgerDeps) StudentBlockedQ(context.Context, store.Querier, uuid.UUID) (bool, error) {
	return false, nil
}

func (f *fakeBulkLedgerDeps) CheckIn(context.Context, store.Querier, int64, uuid.UUID, string, *int16, *uuid.UUID, *string) (int64, bool, error) {
	return 0, false, nil
}

func (f *fakeBulkLedgerDeps) ShareSession(context.Context, store.Querier, int64) (store.SessionLock, error) {
	return store.SessionLock{Status: domain.StatusLive}, nil
}

func (f *fakeBulkLedgerDeps) CurrentRotationQ(context.Context, store.Querier, int64) (int16, error) {
	return 0, nil
}

type fakeBulkTx struct{}

func (fakeBulkTx) InTx(_ context.Context, fn func(store.Querier) error) error {
	return fn(fakeBulkQuerier{})
}

type fakeBulkQuerier struct{}

func (fakeBulkQuerier) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (fakeBulkQuerier) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, nil
}

func (fakeBulkQuerier) QueryRow(context.Context, string, ...any) pgx.Row {
	return fakeBulkRow{}
}

type fakeBulkRow struct{}

func (fakeBulkRow) Scan(...any) error { return nil }

// bulkAdjustFixture wires Points over the fakes with a -10 "Late
// attendance" preset: stu1 can afford it, stu2 (balance 0) cannot, so the
// real Ledger.Adjust refuses stu2 below zero — the AdjustByPreset-error
// path — while stu1 applies.
func bulkAdjustFixture(t *testing.T) (*Points, *fakeBulkStudents, *fakeBulkLedgerDeps, uuid.UUID, uuid.UUID) {
	t.Helper()
	stu1, stu2 := uuid.New(), uuid.New()
	students := &fakeBulkStudents{byCode: map[string]domain.Student{
		"W240001": {ID: stu1, WCode: "W240001"},
		"W240002": {ID: stu2, WCode: "W240002"},
	}}
	deps := &fakeBulkLedgerDeps{balances: map[uuid.UUID]int32{stu1: 100, stu2: 0}}
	ledger := NewLedger(fakeBulkTx{}, deps, deps, deps, deps, deps, deps, deps, nil, nil)
	presets := &fakeBulkPresets{preset: store.AdjustmentPreset{ID: 7, Reason: "Late attendance", Points: -10, IsActive: true}}
	p := NewPoints(nil, &fakeMonthRepo{}, presets, students, timeBangkok(t), ledger)
	return p, students, deps, stu1, stu2
}

func TestBulkAdjustByPresetDedupeNormalizeSkipAndApply(t *testing.T) {
	p, students, deps, stu1, stu2 := bulkAdjustFixture(t)
	actor := domain.User{ID: uuid.New(), IsActive: true}

	got, err := p.BulkAdjustByPreset(context.Background(), 7,
		[]string{" w240001 ", "W240001", "w240002", "W999999", "", "  "}, actor, uuid.New())
	if err != nil {
		t.Fatalf("BulkAdjustByPreset: %v", err)
	}
	if got.Applied != 1 {
		t.Fatalf("applied: got %d, want 1", got.Applied)
	}
	wantSkipped := []BulkAdjustSkip{
		{WCode: "W240002", Reason: "That would take the balance below zero. The student has 0."},
		{WCode: "W999999", Reason: "Unknown student code"},
	}
	if len(got.Skipped) != len(wantSkipped) {
		t.Fatalf("skipped: got %+v, want %+v", got.Skipped, wantSkipped)
	}
	for i, want := range wantSkipped {
		if got.Skipped[i] != want {
			t.Fatalf("skipped[%d]: got %+v, want %+v", i, got.Skipped[i], want)
		}
	}
	// Normalization + dedupe: each unique code looked up once, in order.
	if strings.Join(students.got, ",") != "W240001,W240002,W999999" {
		t.Fatalf("ByWCode lookups: got %v, want [W240001 W240002 W999999]", students.got)
	}
	// The applied student really moved; the refused one did not append.
	if deps.balances[stu1] != 90 || deps.balances[stu2] != 0 {
		t.Fatalf("balances: got stu1=%d stu2=%d, want 90 and 0", deps.balances[stu1], deps.balances[stu2])
	}
	if len(deps.appended) != 1 || deps.appended[0].StudentID != stu1 || deps.appended[0].Points != -10 || deps.appended[0].Description != "Late attendance" {
		t.Fatalf("appended entries: got %+v, want one -10 Late attendance entry for stu1", deps.appended)
	}
}

func TestBulkAdjustByPresetMissingPresetFailsWholeCall(t *testing.T) {
	p, students, deps, _, _ := bulkAdjustFixture(t)
	// Same fixture, preset catalogue now reports the preset gone.
	p.presets = &fakeBulkPresets{err: store.ErrNoRows}
	actor := domain.User{ID: uuid.New(), IsActive: true}

	got, err := p.BulkAdjustByPreset(context.Background(), 999, []string{"W240001"}, actor, uuid.New())
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeNotFound || e.Detail != "That preset no longer exists." {
		t.Fatalf("missing preset error: got %v, want NOT_FOUND preset", err)
	}
	if got.Applied != 0 || len(got.Skipped) != 0 {
		t.Fatalf("result: got %+v, want empty", got)
	}
	if len(students.got) != 0 || len(deps.appended) != 0 {
		t.Fatalf("missing preset touched students: lookups=%v appended=%v", students.got, deps.appended)
	}
}

func TestBulkAdjustByPresetBlankCodesApplyNothing(t *testing.T) {
	p, students, _, _, _ := bulkAdjustFixture(t)
	actor := domain.User{ID: uuid.New(), IsActive: true}

	got, err := p.BulkAdjustByPreset(context.Background(), 7, []string{"", "  "}, actor, uuid.New())
	if err != nil {
		t.Fatalf("BulkAdjustByPreset: %v", err)
	}
	if got.Applied != 0 || len(got.Skipped) != 0 || len(students.got) != 0 {
		t.Fatalf("blank codes: got result=%+v lookups=%v, want nothing applied or looked up", got, students.got)
	}
}
