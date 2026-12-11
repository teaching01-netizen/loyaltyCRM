-- 0012_cancelled_redemption_terminal (down): restore 0004's guard, which
-- protects only 'delivered' and 'rejected'. Downgrading reopens the
-- cancelled-overwrite race at the database level; the application-level
-- guarded update still prevents it. Existing rows are untouched either way.

create or replace function guard_redemption_transition() returns trigger language plpgsql as $$
begin
  if old.status in ('delivered','rejected') and new.status <> old.status then
    raise exception 'redemption % is already %', old.id, old.status
      using errcode = 'check_violation';
  end if;
  if new.status <> 'awaiting' and new.resolved_at is null then
    new.resolved_at := now();
  end if;
  return new;
end $$;
