create table sync_schedule (
  singleton boolean primary key default true check(singleton),
  mode text not null default 'off' check(mode in ('off','preview','safe','reconcile')),
  minutes integer not null default 60 check(minutes between 5 and 10080),
  revision bigint not null default 0,
  next_run timestamptz,
  actor uuid references users(id),
  last_run timestamptz,
  last_job bigint references sync_jobs(id),
  last_error text not null default ''
);
insert into sync_schedule default values;
alter table sync_jobs
  add column schedule_revision bigint,
  add column run_mode text not null default 'manual',
  add column staged_id uuid unique,
  add column applied_at timestamptz,
  add column applied_by uuid references users(id),
  add column apply_result jsonb,
  add column manifest_hash text;
create table sync_origin (
  entity text not null, source_id text not null,
  source_hash text not null, local_hash text not null,
  primary key(entity,source_id)
);
