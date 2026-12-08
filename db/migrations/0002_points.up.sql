-- 0002_points: the append-only ledger, the balance cache, and the guards.

create table points_ledger (
  id                bigserial primary key,
  student_id        uuid not null references students(id),
  points            integer not null,
  origin            text not null check (origin in ('class','campaign','adjustment','redemption')),
  campaign_id       bigint references campaigns(id),
  course_id         bigint references courses(id),
  session_id        bigint references attendance_sessions(id),
  reward_id         bigint,
  description       text not null,
  corrects_entry_id bigint references points_ledger(id),
  actor_id          uuid references users(id),
  created_at        timestamptz not null default now(),

  constraint points_non_zero check (points <> 0),
  constraint points_origin_shape check (
    (origin = 'class'      and session_id is not null and campaign_id is not null) or
    (origin = 'campaign'   and campaign_id is not null) or
    (origin = 'adjustment') or
    (origin = 'redemption' and reward_id is not null)
  ),
  constraint correction_not_self check (corrects_entry_id is null or corrects_entry_id <> id)
);

create index points_ledger_student_idx on points_ledger (student_id, created_at desc, id desc);
create index points_ledger_session_idx on points_ledger (session_id) where session_id is not null;
create index points_ledger_correction_idx on points_ledger (corrects_entry_id) where corrects_entry_id is not null;

-- A campaign with limit 1 can never award the same student twice. The service
-- relies on this index instead of a count-then-insert race.
create unique index points_ledger_one_per_campaign
  on points_ledger (student_id, campaign_id)
  where origin = 'campaign' and corrects_entry_id is null;

create table point_balances (
  student_id uuid primary key references students(id) on delete cascade,
  balance    integer not null default 0 check (balance >= 0),
  updated_at timestamptz not null default now()
);

-- The ledger is append-only. Corrections are new rows, never edits.
create or replace function forbid_ledger_mutation() returns trigger language plpgsql as $$
begin
  raise exception 'points_ledger is append-only; write a correction row instead'
    using errcode = 'restrict_violation';
end $$;

create trigger points_ledger_immutable
  before update or delete on points_ledger
  for each row execute function forbid_ledger_mutation();

-- Every student gets a balance row when they are created.
create or replace function seed_point_balance() returns trigger language plpgsql as $$
begin
  insert into point_balances (student_id) values (new.id) on conflict do nothing;
  return new;
end $$;

create trigger students_seed_balance
  after insert on students
  for each row execute function seed_point_balance();

insert into point_balances (student_id)
select id from students on conflict do nothing;
