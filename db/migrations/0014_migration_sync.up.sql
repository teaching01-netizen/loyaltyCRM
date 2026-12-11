-- 0014_migration_sync: staff Migration & Sync page storage
-- (docs/architecture/09-staff-migration-sync-page.md).
--
-- Expand-only: existing import kinds/routes are untouched. New state:
--   sync_jobs   one row per legacy sync run (and per bundle export, so the
--               page history has one list); at most one 'running' at a time.
--   sync_state  singleton watermark: rows in this DB edited after
--               last_sync_at are conflicts a sync must never overwrite.
--   mig2 schema all-text staging for uploaded bundles, scoped by upload_id
--               (the loader's mig schema shape, plus the ledger id a bundle
--               needs to apply idempotently into a live database).

alter table import_batches drop constraint import_batches_kind_check;
alter table import_batches add constraint import_batches_kind_check
  check (kind in ('students','enrollments','campaign','courses','campaign_awards','bundle'));

create table sync_jobs (
  id          bigserial primary key,
  kind        text not null check (kind in ('sync','export')),
  status      text not null default 'running'
              check (status in ('running','completed','failed')),
  stage       text not null default '',
  actor_id    uuid references users(id),
  started_at  timestamptz not null default now(),
  finished_at timestamptz,
  lake_dir    text not null default '',
  report      jsonb,
  error       text not null default ''
);
create index sync_jobs_recent_idx on sync_jobs (started_at desc);
-- INV-4: a second concurrent sync loses on this index, not on a race.
create unique index sync_jobs_one_running
  on sync_jobs (status) where status = 'running';

create table sync_state (
  id                integer primary key check (id = 1),
  last_sync_at      timestamptz,
  last_manifest_hash text not null default '',
  updated_at        timestamptz not null default now()
);
insert into sync_state (id) values (1);

-- ---------------------------------------------------------------------------
-- mig2 staging: every column text (CSV in, casts at apply), every row tagged
-- with the upload that staged it so concurrent uploads never collide and an
-- abandoned upload ages out by staged_at.
-- ---------------------------------------------------------------------------

create schema mig2;

create table mig2.stg_roles (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  id text, name text, permissions text, created_at text, updated_at text
);
create table mig2.stg_users (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  id text, email text, full_name text, password_hash text, role_id text,
  is_active text, created_at text, created_by text, updated_at text, updated_by text
);
create table mig2.stg_campaigns (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  id text, code text, name text, kind text, points text, limit_per_student text,
  is_active text, created_at text, updated_at text
);
create table mig2.stg_students (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  id text, wcode text, first_name_en text, last_name_en text, nickname text,
  school text, phone text, parent_phone text, avatar_url text, is_active text,
  terminated_at text, expires_at text, created_at text, updated_at text
);
create table mig2.stg_courses (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  id text, name text, detail text, image_url text, teacher_id text,
  starts_on text, ends_on text, is_active text, limit_participation_points text,
  created_at text, created_by text, updated_at text, updated_by text
);
create table mig2.stg_course_campaigns (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  course_id text, campaign_id text, purpose text
);
create table mig2.stg_enrollments (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  course_id text, student_id text, enrolled_at text, enrolled_by text
);
create table mig2.stg_rewards (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  id text, name text, description text, image_url text, points text,
  starts_on text, ends_on text, is_active text, ordering text,
  created_at text, updated_at text
);
create table mig2.stg_sessions (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  id text, course_id text, campaign_id text, seq text, name text,
  starts_at text, ends_at text, status text, closed_at text, closed_by text,
  created_at text
);
create table mig2.stg_checkins (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  id text, session_id text, student_id text, checked_in_at text, source text,
  qr_rotation text, actor_id text, note text
);
create table mig2.stg_ledger (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  id text, student_id text, points text, origin text, campaign_id text,
  course_id text, session_id text, reward_id text, redemption_id text,
  description text, campaign_limit text, corrects_entry_id text, actor_id text,
  created_at text
);
create table mig2.stg_redemptions (
  upload_id uuid not null, staged_at timestamptz not null default now(),
  id text, student_id text, reward_id text, points text, status text,
  reason text, created_at text, resolved_at text, resolved_by text
);

-- Diff queries probe staging by natural key (and the ledger duplicate check
-- probes same-upload rows), so each staging table gets the indexes its diff
-- needs. Measured on the full migrated lake: without the ledger index the
-- within-bundle limit-1 check is O(n^2) over 28k staged rows and blows the
-- 30s request deadline.
create index mig2_roles_key_idx on mig2.stg_roles (upload_id, name);
create index mig2_users_key_idx on mig2.stg_users (upload_id, email);
create index mig2_users_id_idx on mig2.stg_users (upload_id, id);
create index mig2_campaigns_key_idx on mig2.stg_campaigns (upload_id, code);
create index mig2_campaigns_id_idx on mig2.stg_campaigns (upload_id, id);
create index mig2_students_key_idx on mig2.stg_students (upload_id, wcode);
create index mig2_students_id_idx on mig2.stg_students (upload_id, id);
create index mig2_courses_id_idx on mig2.stg_courses (upload_id, id);
create index mig2_cc_key_idx on mig2.stg_course_campaigns (upload_id, course_id, campaign_id, purpose);
create index mig2_enroll_key_idx on mig2.stg_enrollments (upload_id, course_id, student_id);
create index mig2_rewards_id_idx on mig2.stg_rewards (upload_id, id);
create index mig2_sessions_key_idx on mig2.stg_sessions (upload_id, course_id, seq);
create index mig2_checkins_key_idx on mig2.stg_checkins (upload_id, session_id, student_id);
create index mig2_ledger_key_idx on mig2.stg_ledger (upload_id, student_id, campaign_id, campaign_limit, origin);
create index mig2_ledger_id_idx on mig2.stg_ledger (upload_id, id);
create index mig2_redemptions_id_idx on mig2.stg_redemptions (upload_id, id);
