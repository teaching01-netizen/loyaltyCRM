-- 0015_fullsync_kind: widen sync_jobs to carry full-sync rebuild jobs
-- (docs/architecture/10-fast-harvest-optimization-plan.md appendix A).
-- Expand-only: existing kinds/statuses untouched; the one-running partial
-- index is status-based, so a fullsync job is mutually exclusive with a
-- delta sync automatically (INV-R5).

alter table sync_jobs drop constraint sync_jobs_kind_check;
alter table sync_jobs add constraint sync_jobs_kind_check
  check (kind in ('sync','export','fullsync'));