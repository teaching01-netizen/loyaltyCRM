-- 0005_imports: a record of every Excel import, with per-row failures.

create table import_batches (
  id            bigserial primary key,
  kind          text not null check (kind in ('students','enrollments','campaign')),
  filename      text not null,
  total_rows    integer not null default 0,
  succeeded     integer not null default 0,
  failed        integer not null default 0,
  failures      jsonb not null default '[]'::jsonb,
  actor_id      uuid references users(id),
  created_at    timestamptz not null default now()
);
create index import_batches_recent_idx on import_batches (created_at desc);
