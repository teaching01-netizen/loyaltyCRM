package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Actions the services record. One string per act, so a filter list stays short
// and a report can group by it.
const (
	ActAward              = "award.points"
	ActCorrect            = "award.correct"
	ActAdjust             = "points.adjust"
	ActCheckInManual      = "checkin.manual"
	ActCheckInRemove      = "checkin.removed"
	ActAbsenceNote        = "absence.note"
	ActDeliver            = "redemption.deliver"
	ActReject             = "redemption.reject"
	ActRedeem             = "redemption.redeem"
	ActCancel             = "redemption.cancel"
	ActCourseCreate       = "course.create"
	ActCourseUpdate       = "course.update"
	ActCourseArchive      = "course.archive"
	ActCampaignCreate     = "campaign.create"
	ActCampaignUpdate     = "campaign.update"
	ActCampaignAward      = "campaign.award"
	ActStudentCreate      = "student.create"
	ActStudentUpdate      = "student.update"
	ActStudentTerminate   = "student.terminate"
	ActStudentReactivate  = "student.reactivate"
	ActStaffCreate        = "staff.create"
	ActStaffActive        = "staff.active"
	ActStaffRole          = "staff.role"
	ActRoleUpdate         = "role.update"
	ActRoleCreate         = "role.create"
	ActRoleDelete         = "role.delete"
	ActStaffPassword      = "staff.password_reset"
	ActPresetCreate       = "points.preset_create"
	ActPresetDelete       = "points.preset_delete"
	ActRewardCreate       = "reward.create"
	ActRewardUpdate       = "reward.update"
	ActImport             = "import.run"
	ActMigrationExport    = "migration.export"
	ActMigrationUpload    = "migration.upload"
	ActMigrationSync      = "migration.sync_run"
	ActMigrationSyncApply = "migration.sync_apply"
	ActMigrationFullSync  = "migration.full_sync"
)

// Audit is the read side. Writes go through note, which every mutation calls
// inside its own transaction, so an act and its record commit together.
// auditReader is the consumer interface for Audit: exactly the read methods
// it calls, copied from the store repository.
type auditReader interface {
	List(ctx context.Context, f store.ListFilter) ([]store.Entry, error)
	Actions(ctx context.Context) ([]string, error)
}

type Audit struct {
	store auditReader
}

func NewAudit(repo auditReader) *Audit {
	return &Audit{store: repo}
}

// note writes one row inside the transaction that performed the act. It is a
// helper, not a method, because every service calls it and none of them owns it.
//
// A failure here fails the act: an unaudited points award is exactly the debt
// this table exists to remove.
func note(ctx context.Context, q pgx.Tx, actor *uuid.UUID, action, entity, entityID string, before, after any) error {
	// A student's own act has no staff actor, and a caller may hand us the
	// zero uuid for one: null it here, exactly as Record does, or the
	// foreign key refuses the row and rolls the act back with it.
	if actor != nil && *actor == uuid.Nil {
		actor = nil
	}
	return store.WriteAudit(ctx, q, actor, action, entity, entityID, before, after)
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
// AuditEntryView is one audit row as the audit screen shows it. The
// service owns this shape; the store row it maps from stays in the store.
type AuditEntryView struct {
	ID        int64
	ActorID   *uuid.UUID
	ActorName string
	Action    string
	Entity    string
	EntityID  string
	Before    json.RawMessage
	After     json.RawMessage
	At        time.Time
}

func (a *Audit) List(ctx context.Context, f ListFilter) ([]AuditEntryView, error) {
	rows, err := a.store.List(ctx, store.ListFilter{
		Entity: f.Entity, EntityID: f.EntityID, ActorID: f.ActorID,
		Action: f.Action, AfterID: f.AfterID, Limit: f.Limit,
	})
	if err != nil {
		return nil, errs.Internal(err)
	}
	out := make([]AuditEntryView, 0, len(rows))
	for _, r := range rows {
		out = append(out, AuditEntryView{
			ID: r.ID, ActorID: r.ActorID, ActorName: r.ActorName, Action: r.Action,
			Entity: r.Entity, EntityID: r.EntityID, Before: r.Before, After: r.After, At: r.At,
		})
	}
	return out, nil
}

// Actions is the filter's vocabulary.
func (a *Audit) Actions(ctx context.Context) ([]string, error) {
	rows, err := a.store.Actions(ctx)
	if err != nil {
		return nil, errs.Internal(err)
	}
	return rows, nil
}
