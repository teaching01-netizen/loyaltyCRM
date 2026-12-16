package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Points is the ledger: a student's history and the two manual origins.
// Consumer interfaces for Points: exactly the repository methods it calls.
type pointsPoints interface {
	Movement(ctx context.Context, f store.MovementFilter) ([]store.MovementRow, error)
	Balances(ctx context.Context, q string, limit int, page *domain.Page) ([]domain.Student, error)
	LedgerMonth(ctx context.Context, studentID uuid.UUID, from, to time.Time) ([]domain.LedgerEntry, error)
	BalanceDrift(ctx context.Context) (int, error)
}

type pointsPresets interface {
	List(ctx context.Context) ([]store.AdjustmentPreset, error)
	ByID(ctx context.Context, id int64) (store.AdjustmentPreset, error)
	Create(ctx context.Context, q store.Querier, reason string, points int32, actorID uuid.UUID) (store.AdjustmentPreset, error)
	Delete(ctx context.Context, q store.Querier, id int64) error
}

type pointsStudents interface {
	ByID(ctx context.Context, id uuid.UUID) (domain.Student, error)
	ByWCode(ctx context.Context, wcode string) (domain.Student, error)
}

// pointsAuditer is the Points module's transaction seam: audited
// transactions plus pool reads outside one. *store.Store satisfies it.
type pointsAuditer interface {
	store.Querier
	Audited(ctx context.Context, fn func(q store.Querier) (*store.AuditSpec, error)) error
}

type Points struct {
	points   pointsPoints
	presets  pointsPresets
	students pointsStudents
	db       pointsAuditer
	ledger   *Ledger
	now      func() time.Time
	loc      *time.Location
}

// NewPoints wires the ledger service over injected repositories.
func NewPoints(tx pointsAuditer, points pointsPoints, presets pointsPresets, students pointsStudents, loc *time.Location, ledger *Ledger) *Points {
	return &Points{
		points:   points,
		presets:  presets,
		students: students,
		db:       tx,
		ledger:   ledger,
		now:      time.Now,
		loc:      loc,
	}
}

// MovementFilter is the global movement screen's validated filter.
type MovementFilter struct {
	Page         *domain.Page
	StudentQuery string
	CampaignID   *int64
	CourseID     *int64
	From         *time.Time
	To           *time.Time
	Adjusted     *bool
	AfterID      *int64
	Limit        int
}

// Movement returns ledger entries across all students, newest first.
// MovementView is one ledger entry as the movement screen shows it. The
// service owns this shape; the store row it maps from stays in the store.
type MovementView struct {
	domain.LedgerEntry
	WCode    string
	FullName string
	Adjusted bool
}

func (p *Points) Movement(ctx context.Context, f MovementFilter) ([]MovementView, error) {
	if f.CampaignID != nil && *f.CampaignID <= 0 {
		return nil, errs.FieldValidation("campaign_id", "That campaign id is not valid.")
	}
	if f.CourseID != nil && *f.CourseID <= 0 {
		return nil, errs.FieldValidation("course_id", "That course id is not valid.")
	}
	if f.From != nil && f.To != nil && !f.To.After(*f.From) {
		return nil, errs.FieldValidation("to", "The end of the range is before its start.")
	}
	rows, err := p.points.Movement(ctx, store.MovementFilter{
		Page:         f.Page,
		StudentQuery: strings.TrimSpace(f.StudentQuery),
		CampaignID:   f.CampaignID,
		CourseID:     f.CourseID,
		From:         f.From,
		To:           f.To,
		Adjusted:     f.Adjusted,
		AfterID:      f.AfterID,
		Limit:        f.Limit,
	})
	if err != nil {
		if errors.Is(err, store.ErrInvalidCursor) {
			return nil, errs.FieldValidation("after", "That page cursor is no longer valid. Restart from the first page.")
		}
		return nil, errs.Internal(err)
	}
	out := make([]MovementView, 0, len(rows))
	for _, r := range rows {
		out = append(out, MovementView{
			LedgerEntry: r.LedgerEntry,
			WCode:       r.WCode,
			FullName:    r.FullName,
			Adjusted:    r.Adjusted,
		})
	}
	return out, nil
}

// CampaignRecipients returns one campaign's ledger awards, newest first,
// across every origin. It is Movement narrowed to a single campaign: the
// same store query, cursor (AfterID is the last entry id already seen) and
// limit handling (the store defaults and caps it), so the recipients list
// and the global movement screen can never disagree about a row.
func (p *Points) CampaignRecipients(ctx context.Context, campaignID int64, afterID *int64, limit int, query string, page *domain.Page) ([]MovementView, error) {
	if campaignID <= 0 {
		return nil, errs.FieldValidation("campaign_id", "That campaign id is not valid.")
	}
	return p.Movement(ctx, MovementFilter{StudentQuery: query, Page: page, CampaignID: &campaignID, AfterID: afterID, Limit: limit})
}

// Balances returns students with their current balance for the balances list.
func (p *Points) Balances(ctx context.Context, query string, limit int, page *domain.Page) ([]domain.Student, error) {
	rows, err := p.points.Balances(ctx, strings.TrimSpace(query), limit, page)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return rows, nil
}

// PresetView is one adjustment preset as the points screen shows it.
type PresetView struct {
	ID        int64
	Reason    string
	Points    int32
	IsActive  bool
	CreatedAt time.Time
}

func presetView(r store.AdjustmentPreset) PresetView {
	return PresetView{
		ID: r.ID, Reason: r.Reason, Points: r.Points, IsActive: r.IsActive, CreatedAt: r.CreatedAt,
	}
}

// Presets lists the adjustment preset catalogue.
func (p *Points) Presets(ctx context.Context) ([]PresetView, error) {
	rows, err := p.presets.List(ctx)
	if err != nil {
		return nil, errs.Internal(err)
	}
	out := make([]PresetView, 0, len(rows))
	for _, r := range rows {
		out = append(out, presetView(r))
	}
	return out, nil
}

// CreatePreset adds a named reason + signed points staff can apply in one tap.
func (p *Points) CreatePreset(ctx context.Context, reason string, points int32, actor domain.User) (PresetView, error) {
	reason = strings.TrimSpace(reason)
	if len(reason) < 3 {
		return PresetView{}, errs.FieldValidation("reason", "Add a reason. It becomes the ledger description.")
	}
	if points == 0 || points > domain.MaxAwardPoints || points < -domain.MaxAwardPoints {
		return PresetView{}, errs.FieldValidation("points", "A preset is a non-zero amount within one adjustment.")
	}
	var row store.AdjustmentPreset
	err := p.db.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		var err error
		row, err = p.presets.Create(ctx, tx, reason, points, actor.ID)
		if err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActPresetCreate, Entity: "adjustment_preset", EntityID: strconv.FormatInt(row.ID, 10), Before: nil, After: map[string]any{"reason": reason, "points": points}}, nil
	})
	if err != nil {
		return PresetView{}, errs.Internal(err)
	}
	return presetView(row), nil
}

// DeletePreset removes a preset and writes its audit row in one transaction.
// Entries already written from it stay.
func (p *Points) DeletePreset(ctx context.Context, id int64, actor domain.User) error {
	err := p.db.Audited(ctx, func(tx store.Querier) (*store.AuditSpec, error) {
		if err := p.presets.Delete(ctx, tx, id); err != nil {
			return nil, err
		}
		return &store.AuditSpec{Actor: &actor.ID, Action: ActPresetDelete, Entity: "adjustment_preset", EntityID: strconv.FormatInt(id, 10), Before: map[string]any{"deleted": true}, After: nil}, nil
	})
	if err != nil {
		if store.IsNotFound(err) {
			return errs.NotFound("preset")
		}
		return errs.Internal(err)
	}
	return nil
}

// AdjustByPreset applies a preset to one student through the same ledger
// write as a free-form adjustment: the row carries the preset's reason and
// amount, audited like any other correction.
func (p *Points) AdjustByPreset(ctx context.Context, studentID uuid.UUID, presetID int64, actor domain.User, operationID uuid.UUID) (int32, error) {
	preset, err := p.presets.ByID(ctx, presetID)
	if err != nil {
		if store.IsNotFound(err) {
			return 0, errs.NotFound("preset")
		}
		return 0, errs.Internal(err)
	}
	res, err := p.ledger.AdjustWithOperation(ctx, studentID, preset.Points, preset.Reason, actor, operationID)
	if err != nil {
		return 0, err
	}
	return res.Balance, nil
}

// LedgerView is one student's month, with the month control the client renders.
type LedgerView struct {
	Student domain.Student
	Month   string
	Months  []string
	Entries []domain.LedgerEntry
	Total   int32
}

// MonthEntries is one student's ledger entries for a calendar month, with
// the month window resolved in the ledger's location. Points owns the
// window: callers pass a month string and never compute instants.
type MonthEntries struct {
	Entries []domain.LedgerEntry
	Month   string
	Months  []string
}

// EntriesForMonth returns one student's entries for month (YYYY-MM, empty
// meaning the current month in the ledger's location). The range is
// computed in that location and passed to the store as two instants, so
// the boundary is identical for every client, whatever the host's zone.
func (p *Points) EntriesForMonth(ctx context.Context, studentID uuid.UUID, month string) (MonthEntries, error) {
	now := p.now().In(p.loc)
	if month == "" {
		month = now.Format("2006-01")
	}

	parsed, ok := domain.ParseMonth(month)
	if !ok {
		return MonthEntries{}, errs.FieldValidation("month", "That month is not valid.")
	}

	from, to := domain.MonthRange(parsed.Year(), parsed.Month(), p.loc)
	entries, err := p.points.LedgerMonth(ctx, studentID, from, to)
	if err != nil {
		return MonthEntries{}, errs.Internal(err)
	}

	return MonthEntries{
		Entries: entries,
		Month:   month,
		Months:  domain.RecentMonths(now, 6),
	}, nil
}

// StudentLedger returns one month of movements. The month range is computed in
// Bangkok time and passed as two instants, so the boundary is identical for
// every client.
func (p *Points) StudentLedger(ctx context.Context, studentID uuid.UUID, month string) (LedgerView, error) {
	student, err := p.students.ByID(ctx, studentID)
	if err != nil {
		if store.IsNotFound(err) {
			return LedgerView{}, errs.NotFound("student")
		}
		return LedgerView{}, errs.Internal(err)
	}

	me, err := p.EntriesForMonth(ctx, studentID, month)
	if err != nil {
		return LedgerView{}, err
	}

	var total int32
	for _, e := range me.Entries {
		total += e.Points
	}

	return LedgerView{
		Student: student,
		Month:   me.Month,
		Months:  me.Months,
		Entries: me.Entries,
		Total:   total,
	}, nil
}

// Reconcile reports how many balance rows disagree with the ledger. It must be
// zero; a non-zero count is a data-integrity incident, not a display bug.
func (p *Points) Reconcile(ctx context.Context) (int, error) {
	n, err := p.points.BalanceDrift(ctx)
	if err != nil {
		return 0, errs.Internal(err)
	}
	return n, nil
}
