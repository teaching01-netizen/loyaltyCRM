-- 0014_migration_sync down: drop the Migration & Sync page storage.
-- The import_batches kind check can only narrow back once no 'bundle' batch
-- row exists; guard that here rather than failing mid-drop with a mystery.

drop schema mig2 cascade;
drop table sync_state;
drop table sync_jobs;

do $$
begin
  if exists (select 1 from import_batches where kind = 'bundle') then
    raise exception 'cannot narrow import_batches kinds: bundle batches exist (delete or keep them first)';
  end if;
end $$;

alter table import_batches drop constraint import_batches_kind_check;
alter table import_batches add constraint import_batches_kind_check
  check (kind in ('students','enrollments','campaign','courses','campaign_awards'));
