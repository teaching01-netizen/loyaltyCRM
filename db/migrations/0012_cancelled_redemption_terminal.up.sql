-- 0012_cancelled_redemption_terminal: a student-cancelled redemption is final.
-- Migration 0004's guard protected only 'delivered' and 'rejected', so a
-- staff deliver racing a student cancel could overwrite 'cancelled' back to
-- 'delivered' -- handing over a reward the student had already been refunded
-- for. The application now guards its status updates on status='awaiting'
-- (see store.SetRedemptionStatus); this trigger is the database-level second
-- line with the same terminal set.

create or replace function guard_redemption_transition() returns trigger language plpgsql as $$
begin
  if old.status in ('delivered','rejected','cancelled') and new.status <> old.status then
    raise exception 'redemption % is already %', old.id, old.status
      using errcode = 'check_violation';
  end if;
  if new.status <> 'awaiting' and new.resolved_at is null then
    new.resolved_at := now();
  end if;
  return new;
end $$;
