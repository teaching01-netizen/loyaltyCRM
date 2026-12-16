package legacy

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

func (m *Legacy) Schedule(ctx context.Context) (service.Schedule, error) {
	var s service.Schedule
	err := m.db.QueryRow(ctx, `select mode,minutes,revision,next_run,last_run,last_job,case when exists(select 1 from sync_jobs where id=last_job and status='failed') then 'Scheduled sync failed. Review the job for details.' else last_error end,
 (select max(applied_at) from sync_jobs),
 (select max(finished_at) from sync_jobs where status='completed' and kind in ('sync','fullsync')),
 (select id from sync_jobs where status='running' and kind in ('sync','fullsync'))
 from sync_schedule`).Scan(&s.Mode, &s.Minutes, &s.Revision, &s.Next, &s.Last, &s.LastJob, &s.LastError, &s.Applied, &s.Success, &s.Running)
	return s, err
}

func (m *Legacy) SaveSchedule(ctx context.Context, in service.ScheduleInput, actor uuid.UUID) error {
	switch in.Mode {
	case "off":
	case "safe", "preview", "reconcile":
		if !m.SyncConfigured() {
			return errs.Conflict("Configure the legacy connection first.")
		}
	default:
		return errs.FieldValidation("mode", "Choose a supported sync mode.")
	}
	if in.Minutes < 5 || in.Minutes > 10080 {
		return errs.FieldValidation("minutes", "Use 5 to 10080 minutes.")
	}
	return m.db.InTx(ctx, func(q store.Querier) error {
		tag, err := q.Exec(ctx, `update sync_schedule set mode=$1, minutes=$2, actor=$3, revision=revision+1,
 next_run=case when $1='off' then null else now()+make_interval(mins=>$2) end,last_error=''
 where revision=$4`, in.Mode, in.Minutes, actor, in.Revision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errs.Conflict("Settings changed. Reload before saving.")
		}
		return noteAudit(ctx, q, &actor, "migration.schedule", "migration", "schedule", nil, in)
	})
}

func (m *Legacy) TestConnection(ctx context.Context) error {
	if !m.SyncConfigured() {
		return errs.Conflict("Legacy connection is not configured.")
	}
	c, err := m.newClient()
	if err != nil || c.login(ctx) != nil || c.resolveSessionUserID(ctx) != nil {
		return errs.ServiceUnavailable("Could not verify legacy sign-in. Check the server settings.")
	}
	return nil
}

func (m *Legacy) RunScheduler(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if m.SyncConfigured() {
			tick, cancel := context.WithTimeout(ctx, 15*time.Second)
			if err := m.tick(tick); err != nil {
				m.logger().Warn("sync scheduler could not claim run", "err", err)
			}
			cancel()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Claim the timer and the existing single-worker slot in one transaction.
// A missed interval is coalesced, never replayed as a burst on restart.
func (m *Legacy) tick(ctx context.Context) error {
	if _, err := m.db.FailStaleRunningSyncJobs(ctx); err != nil {
		return err
	}
	var id int64
	var mode string
	owner := uuid.NewString()
	dir := m.syncLakeDir(uuid.NewString())
	err := m.db.InTx(ctx, func(q store.Querier) error {
		var actor uuid.UUID
		var revision int64
		err := q.QueryRow(ctx, `select mode,actor,revision from sync_schedule where mode<>'off' and next_run<=now() for update skip locked`).Scan(&mode, &actor, &revision)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		if !authorized(ctx, q, actor) {
			_, err = q.Exec(ctx, `update sync_schedule set mode='off',revision=revision+1,next_run=null,last_error='Administrator access changed. Schedule paused.'`)
			if err != nil {
				return err
			}
			return noteAudit(ctx, q, &actor, "migration.paused", "migration", "schedule", nil, nil)
		}
		err = q.QueryRow(ctx, `insert into sync_jobs(kind,status,actor_id,lake_dir,owner_token,lease_expires_at,run_mode,schedule_revision)
 values('sync','running',$1,$2,$3,now()+$4::interval,$5,$6) on conflict do nothing returning id`, actor, dir, owner, store.SyncJobLeaseTTL.String(), mode, revision).Scan(&id)
		if err == pgx.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err = q.Exec(ctx, `update sync_schedule set next_run=now()+make_interval(mins=>minutes),last_run=now(),last_job=$1,last_error=''`, id); err != nil {
			return err
		}
		return noteAudit(ctx, q, &actor, "migration.scheduled", "migration", fmt.Sprint(id), nil, map[string]string{"mode": mode})
	})
	if err == nil && id != 0 {
		go m.runSyncJob(id, owner, dir, m.now().UTC(), mode)
	}
	return err
}

func authorized(ctx context.Context, q store.Querier, actor uuid.UUID) bool {
	var ok bool
	return q.QueryRow(ctx, `select u.is_active and not u.must_change_password and 'administrator'=any(r.permissions)
 from users u join roles r on r.id=u.role_id where u.id=$1 for share of u,r`, actor).Scan(&ok) == nil && ok
}

func (m *Legacy) CancelSync(ctx context.Context, id int64, actor uuid.UUID) error {
	return m.db.InTx(ctx, func(q store.Querier) error {
		tag, err := q.Exec(ctx, `update sync_jobs set status='failed',stage='cancelled',error='Cancelled by administrator',finished_at=now(),
 owner_token='',lease_expires_at=null where id=$1 and status='running' and kind='sync'`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errs.Conflict("Only a running regular sync can be cancelled.")
		}
		return noteAudit(ctx, q, &actor, "migration.cancel", "migration", fmt.Sprint(id), nil, nil)
	})
}

func (m *Legacy) publishPreview(ctx context.Context, id int64, owner string, upload uuid.UUID, hash string, report service.SyncReportView) (uuid.UUID, error) {
	var actor uuid.UUID
	var kind string
	err := m.db.InTx(ctx, func(q store.Querier) error {
		err := q.QueryRow(ctx, `update sync_jobs set staged_id=$3,manifest_hash=$4,report=$5,status='completed',stage='completed',finished_at=now()
 where id=$1 and owner_token=$2 and lease_expires_at>clock_timestamp() and status='running' returning actor_id,kind`, id, owner, upload, hash, report).Scan(&actor, &kind)
		if err == pgx.ErrNoRows {
			return store.ErrSyncJobFenced
		}
		if err != nil {
			return err
		}
		action := service.ActMigrationSync
		if kind == "fullsync" {
			action = service.ActMigrationFullSync
		}
		return noteAudit(ctx, q, &actor, action, "migration", fmt.Sprint(id), nil, map[string]string{"manifest_hash": hash})
	})
	return actor, err
}

func (m *Legacy) applyPreview(ctx context.Context, id int64, actor uuid.UUID, auto bool) (service.ApplyResultView, error) {
	result := service.ApplyResultView{Failures: []string{}}
	err := m.db.InTx(ctx, func(q store.Querier) error {
		if auto {
			var enabled bool
			if err := q.QueryRow(ctx, `select mode='safe' and actor=$2 and last_job=$1 and revision=(select schedule_revision from sync_jobs where id=$1) from sync_schedule for update`, id, actor).Scan(&enabled); err != nil {
				return err
			}
			if !enabled {
				return errs.Conflict("Automatic sync settings changed.")
			}
		}
		if !authorized(ctx, q, actor) {
			return errs.Conflict("Active administrator access is required.")
		}
		if _, err := q.Exec(ctx, "lock table sync_jobs in share row exclusive mode"); err != nil {
			return err
		}
		var upload uuid.UUID
		var started time.Time
		var hash string
		var previous []byte
		err := q.QueryRow(ctx, `select staged_id,started_at,manifest_hash,apply_result from sync_jobs j where id=$1
 and kind in ('sync','fullsync') and status='completed' and staged_id is not null
 and (applied_at is not null or (started_at>now()-interval '24 hours'
 and not exists(select 1 from sync_jobs where status='running' or (id>j.id and (applied_at is not null or (kind=j.kind and status='completed'))))))`, id).Scan(&upload, &started, &hash, &previous)
		if err == pgx.ErrNoRows {
			return errs.Conflict("This preview is unavailable, expired or superseded. Review the latest completed sync.")
		}
		if err != nil {
			return err
		}
		if len(previous) > 0 {
			return json.Unmarshal(previous, &result)
		}
		if _, err = q.Exec(ctx, "lock table campaigns,students,courses,course_campaigns,enrollments,attendance_sessions,checkins in share row exclusive mode"); err != nil {
			return err
		}
		rows, err := store.ApplySyncTx(ctx, q, upload)
		if err != nil {
			return err
		}
		for _, r := range rows {
			result.Entities = append(result.Entities, service.ApplyEntityView{Entity: r.Entity, Applied: r.Applied})
		}
		if err = store.SetWatermarkTx(ctx, q, started, hash); err != nil {
			return err
		}
		if _, err = q.Exec(ctx, `update sync_jobs set applied_at=now(),applied_by=$2,apply_result=$3 where id=$1`, id, actor, result); err != nil {
			return err
		}
		return noteAudit(ctx, q, &actor, service.ActMigrationSyncApply, "migration", fmt.Sprint(id), nil, map[string]any{"automatic": auto, "result": result})
	})
	return result, err
}
