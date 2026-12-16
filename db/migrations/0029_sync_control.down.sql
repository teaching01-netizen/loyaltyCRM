drop table sync_origin, sync_schedule;
alter table sync_jobs drop column schedule_revision, drop column run_mode,
  drop column staged_id, drop column applied_at, drop column applied_by,
  drop column apply_result, drop column manifest_hash;
