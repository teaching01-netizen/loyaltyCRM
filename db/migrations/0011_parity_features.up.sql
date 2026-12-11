-- 0011_parity_features: live-source parity that needs storage.
-- Roles take the live Warwick presets, adjustments gain a preset catalogue,
-- and uploaded course/reward images get a home inside the one binary's
-- database (no second storage service to operate).

update roles set permissions = array['home','class_attendance','course','campaign','point']
where name = 'Teacher';

update roles set permissions = '{}' where name = 'Tester';

create table if not exists adjustment_presets (
  id         bigserial primary key,
  reason     text not null check (length(btrim(reason)) >= 3),
  points     integer not null check (points <> 0),
  is_active  boolean not null default true,
  created_by uuid references users(id),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);

create table if not exists media_assets (
  id           uuid primary key default gen_random_uuid(),
  data         bytea not null,
  content_type text not null check (content_type in ('image/png', 'image/jpeg')),
  filename     text not null default '',
  byte_size    integer not null check (byte_size > 0 and byte_size <= 5000000),
  uploaded_by  uuid references users(id),
  created_at   timestamptz not null default now()
);

-- Imports cover courses and campaign-award recipient lists too (the source
-- system imports both); widen the batch kind check to say so.
alter table import_batches drop constraint import_batches_kind_check;
alter table import_batches add constraint import_batches_kind_check
  check (kind in ('students','enrollments','campaign','courses','campaign_awards'));