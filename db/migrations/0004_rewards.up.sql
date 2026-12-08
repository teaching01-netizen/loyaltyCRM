-- 0004_rewards: rewards and redemptions.

create table rewards (
  id          bigserial primary key,
  name        text not null,
  description text,
  image_url   text,
  points      integer not null check (points > 0),
  starts_on   date not null,
  ends_on     date not null,
  is_active   boolean not null default true,
  ordering    integer not null default 0,
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now(),
  constraint reward_window_order check (ends_on >= starts_on)
);
create index rewards_active_order_idx on rewards (ordering, id) where is_active;

alter table points_ledger
  add constraint points_ledger_reward_fk
  foreign key (reward_id) references rewards(id);

create table redemptions (
  id          bigserial primary key,
  student_id  uuid not null references students(id),
  reward_id   bigint not null references rewards(id),
  points      integer not null check (points > 0),
  status      text not null default 'awaiting'
              check (status in ('awaiting','delivered','rejected','cancelled')),
  reason      text,
  created_at  timestamptz not null default now(),
  resolved_at timestamptz,
  resolved_by uuid references users(id),
  constraint reject_needs_reason check (
    status <> 'rejected' or (reason is not null and length(btrim(reason)) >= 3)
  )
);
create index redemptions_queue_idx on redemptions (status, created_at);
create index redemptions_student_idx on redemptions (student_id, created_at desc);

-- A redemption may only move forward. Delivered and rejected are terminal,
-- and a cancelled redemption is the student's own undo.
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

create trigger redemptions_transition
  before update on redemptions
  for each row execute function guard_redemption_transition();
