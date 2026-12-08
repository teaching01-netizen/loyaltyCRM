package service

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Actions the services record. One string per act, so a filter list stays short
// and a report can group by it.
const (
	ActAward             = "award.points"
	ActCorrect           = "award.correct"
	ActCheckInManual     = "checkin.manual"
	ActCheckInRemove     = "checkin.removed"
	ActAbsenceNote       = "absence.note"
	ActDeliver           = "redemption.deliver"
	ActReject            = "redemption.reject"
	ActRedeem            = "redemption.redeem"
	ActCancel            = "redemption.cancel"
	ActCourseCreate      = "course.create"
	ActCourseUpdate      = "course.update"
	ActCourseArchive     = "course.archive"
	ActCampaignCreate    = "campaign.create"
	ActCampaignUpdate    = "campaign.update"
	ActCampaignAward     = "campaign.award"
	ActStudentCreate     = "student.create"
	ActStudentUpdate     = "student.update"
	ActStudentTerminate  = "student.terminate"
	ActStudentReactivate = "student.reactivate"
	ActStaffCreate       = "staff.create"
	ActStaffActive       = "staff.active"
	ActStaffRole         = "staff.role"
	ActRoleUpdate        = "role.update"
	ActRewardCreate      = "reward.create"
	ActRewardUpdate      = "reward.update"
	ActImport            = "import.run"
)

// Audit is the read side. Writes go through note, which every mutation calls
// inside its own transaction, so an act and its record commit together.
type Audit struct {
	store *store.Audit
	db    *store.Store
}

func NewAudit(db *store.Store) *Audit {
	return &Audit{store: store.NewAudit(db.Pool()), db: db}
}

// note writes one row inside the transaction that performed the act. It is a
// helper, not a method, because every service calls it and none of them owns it.
//
// A failure here fails the act: an unaudited points award is exactly the debt
// this table exists to remove.
func note(ctx context.Context, q pgx.Tx, actor *uuid.UUID, action, entity, entityID string, before, after any) error {
	return store.NewAudit(nil).Write(ctx, q, actor, action, entity, entityID, before, after)
}

// Record writes one row on the pool, for an act that is not in a transaction.
func (a *Audit) Record(ctx context.Context, actor domain.User, action, entity, entityID string, before, after any) error {
	// A student's own act has no staff actor: a zero uuid would violate the
	// foreign key, so the row is written with null.
	var id *uuid.UUID
	if actor.ID != uuid.Nil {
		id = &actor.ID
	}
	if err := a.store.Write(ctx, a.db.Pool(), id, action, entity, entityID, before, after); err != nil {
		return errs.Internal(err)
	}
	return nil
}

// ListFilter is the screen's filter, mirrored from the store.
type ListFilter struct {
	Entity   string
	EntityID string
	ActorID  *uuid.UUID
	Action   string
	AfterID  *int64
	Limit    int
}

// List returns the log newest first.
func (a *Audit) List(ctx context.Context, f ListFilter) ([]store.Entry, error) {
	rows, err := a.store.List(ctx, store.ListFilter{
		Entity: f.Entity, EntityID: f.EntityID, ActorID: f.ActorID,
		Action: f.Action, AfterID: f.AfterID, Limit: f.Limit,
	})
	if err != nil {
		return nil, errs.Internal(err)
	}
	return rows, nil
}

// Actions is the filter's vocabulary.
func (a *Audit) Actions(ctx context.Context) ([]string, error) {
	rows, err := a.store.Actions(ctx)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return rows, nil
}
