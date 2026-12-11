-- 0015 down: narrow sync_jobs kinds back. Guarded: fullsync job rows must
-- go first, rather than failing mid-drop with a mystery (the 0014 pattern).

do $$
begin
  if exists (select 1 from sync_jobs where kind = 'fullsync') then
    raise exception 'cannot narrow sync_jobs kinds: fullsync jobs exist (delete or keep them first)';
  end if;
end $$;

alter table sync_jobs drop constraint sync_jobs_kind_check;
alter table sync_jobs add constraint sync_jobs_kind_check
  check (kind in ('sync','export'));