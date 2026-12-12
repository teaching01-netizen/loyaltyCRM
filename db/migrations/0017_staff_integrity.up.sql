-- 0017_staff_integrity: durable operation receipts (S04/S13) and sync-job
-- leases (S19). Additive only: existing rows and behaviour are untouched.
-- A deliberate bulk action carries a client-generated operation id; the
-- receipt, hashed request and per-target outcomes commit in the same
-- transaction as each target's ledger/delivery effect, so a lost response
-- can be retried with the same id and resumes only uncommitted targets.
-- The same id with a different payload is a conflict, never a second effect.

create table adjustment_operations (
  operation_id  uuid not null,
  actor_id      uuid not null references users(id),
  kind          text not null check (kind in ('preset_adjust')),
  request_hash  text not null,
  created_at    timestamptz not null default now(),
  primary key (operation_id, actor_id, kind)
);

create table adjustment_operation_targets (
  operation_id uuid not null,
  actor_id     uuid not null,
  kind         text not null,
  student_id   uuid not null references students(id),
  ledger_id    bigint references points_ledger(id),
  points       integer not null,
  outcome      text not null check (outcome in ('applied','skipped')),
  created_at   timestamptz not null default now(),
  primary key (operation_id, actor_id, kind, student_id),
  foreign key (operation_id, actor_id, kind)
    references adjustment_operations (operation_id, actor_id, kind) on delete cascade
);

create table delivery_operations (
  operation_id uuid not null,
  actor_id     uuid not null references users(id),
  kind         text not null check (kind in ('bulk_deliver')),
  request_hash text not null,
  created_at   timestamptz not null default now(),
  primary key (operation_id, actor_id, kind)
);

create table delivery_operation_targets (
  operation_id uuid not null,
  actor_id     uuid not null,
  kind         text not null,
  redemption_id bigint not null references redemptions(id),
  outcome      text not null check (outcome in ('delivered','refused','unresolved')),
  created_at   timestamptz not null default now(),
  primary key (operation_id, actor_id, kind, redemption_id),
  foreign key (operation_id, actor_id, kind)
    references delivery_operations (operation_id, actor_id, kind) on delete cascade
);

-- Sync-job ownership (S19): a running job carries an owner token and a
-- DB-time lease. Startup fails only expired leases; every progress and
-- finalization write is fenced on the token, so a replaced owner cannot
-- publish late results.
alter table sync_jobs
  add column owner_token text not null default '',
  add column lease_expires_at timestamptz;
create index sync_jobs_lease_idx on sync_jobs (lease_expires_at)
  where status = 'running';
