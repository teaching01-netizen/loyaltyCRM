package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Points is the ledger: a student's history and the two manual origins.
type Points struct {
	points    *store.Points
	campaigns *store.Admin
	students  *store.Students
	db        *store.Store
	now       func() time.Time
	loc       *time.Location
}

// NewPoints wires the ledger service.
func NewPoints(db *store.Store, loc *time.Location) *Points {
	return &Points{
		points:   store.NewPoints(db.Pool()),
		students: store.NewStudents(db.Pool()),
		db:       db,
		now:      time.Now,
		loc:      loc,
	}
}

// Ledger is one student's month, with the month control the client renders.
type Ledger struct {
	Student domain.Student
	Month   string
	Months  []string
	Entries []domain.LedgerEntry
	Total   int32
}

// StudentLedger returns one month of movements. The month range is computed in
// Bangkok time and passed as two instants, so the boundary is identical for
// every client.
func (p *Points) StudentLedger(ctx context.Context, studentID uuid.UUID, month string) (Ledger, error) {
	student, err := p.students.ByID(ctx, studentID)
	if err != nil {
		if store.IsNotFound(err) {
			return Ledger{}, errs.NotFound("student")
		}
		return Ledger{}, errs.Internal(err)
	}

	now := p.now().In(p.loc)
	if month == "" {
		month = now.Format("2006-01")
	}

	parsed, ok := domain.ParseMonth(month)
	if !ok {
		return Ledger{}, errs.FieldValidation("month", "That month is not valid.")
	}

	from, to := domain.MonthRange(parsed.Year(), parsed.Month(), p.loc)
	entries, err := p.points.LedgerMonth(ctx, studentID, from, to)
	if err != nil {
		return Ledger{}, errs.Internal(err)
	}

	var total int32
	for _, e := range entries {
		total += e.Points
	}

	return Ledger{
		Student: student,
		Month:   month,
		Months:  domain.RecentMonths(now, 6),
		Entries: entries,
		Total:   total,
	}, nil
}

// Adjust writes a manual correction with a required reason. This is the third
// origin, and the only one a human types.
func (p *Points) Adjust(ctx context.Context, studentID uuid.UUID, pts int32, reason string, actor domain.User) (int32, error) {
	if pts == 0 {
		return 0, errs.FieldValidation("points", "Points cannot be zero.")
	}
	if pts > domain.MaxAwardPoints || pts < -domain.MaxAwardPoints {
		return 0, errs.FieldValidation("points", "That is more than a single adjustment allows.")
	}
	if len(reason) < 3 {
		return 0, errs.FieldValidation("reason", "Add a reason. It is part of the audit trail.")
	}

	var balance int32
	err := p.db.InTx(ctx, func(tx pgx.Tx) error {
		current, err := p.points.Balance(ctx, studentID)
		if err != nil {
			if store.IsNotFound(err) {
				return errs.NotFound("student")
			}
			return err
		}
		// A negative adjustment may not take a student below zero. The database
		// also refuses it; this check exists so the message is a sentence.
		if current+pts < 0 {
			return errs.FieldValidation("points",
				fmt.Sprintf("That would take the balance below zero. The student has %d.", current))
		}

		actorID := actor.ID
		if _, err := p.points.AppendEntry(ctx, tx, domain.LedgerEntry{
			StudentID:   studentID,
			Points:      pts,
			Origin:      domain.OriginAdjustment,
			Description: reason,
			ActorID:     &actorID,
		}); err != nil {
			return err
		}

		newBalance, err := p.points.AddToBalance(ctx, tx, studentID, pts)
		if err != nil {
			return err
		}
		balance = newBalance
		return nil
	})
	if err != nil {
		return 0, errs.As(err)
	}
	return balance, nil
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
