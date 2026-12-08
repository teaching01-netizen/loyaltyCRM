-- 0001_init: identity, students, courses, campaigns, sessions, enrollments.
-- Points, check-ins and redemptions arrive in later migrations so each phase
-- can ship without touching the previous one.

create extension if not exists pgcrypto;
create extension if not exists pg_trgm;
create extension if not exists citext;

-- ---------------------------------------------------------------------------
-- Identity
-- ---------------------------------------------------------------------------

create table roles (
  id          bigserial primary key,
  name        text not null unique,
  permissions text[] not null default '{}',
  created_at  timestamptz not null default now(),
  updated_at  timestamptz not null default now()
);

insert into roles (name, permissions) values
  ('Administrator', array[
    'home','class_attendance','course','campaign','student',
    'reward','redemption','point','role_permission','administrator'
  ]),
  ('Teacher', array['home','class_attendance','course','student','reward']),
  ('Tester',  array['home']);

create table users (
  id            uuid primary key default gen_random_uuid(),
  email         citext not null unique,
  full_name     text not null,
  password_hash text not null,
  role_id       bigint not null references roles(id),
  is_active     boolean not null default true,
  created_at    timestamptz not null default now(),
  created_by    uuid references users(id),
  updated_at    timestamptz not null default now(),
  updated_by    uuid references users(id)
);

create table auth_sessions (
  id           text primary key,
  user_id      uuid not null references users(id) on delete cascade,
  csrf_token   text not null,
  created_at   timestamptz not null default now(),
  last_seen_at timestamptz not null default now(),
  expires_at   timestamptz not null,
  ip           inet,
  user_agent   text
);
create index auth_sessions_user_idx on auth_sessions (user_id);
create index auth_sessions_expiry_idx on auth_sessions (expires_at);

create table login_attempts (
  id        bigserial primary key,
  email     citext,
  ip        inet not null,
  succeeded boolean not null,
  at        timestamptz not null default now()
);
create index login_attempts_ip_idx on login_attempts (ip, at desc);

-- ---------------------------------------------------------------------------
-- Students
-- ---------------------------------------------------------------------------

create table students (
  id            uuid primary key default gen_random_uuid(),
  wcode         text not null unique check (wcode ~ '^W[0-9]{6}$'),
  first_name_en text not null,
  last_name_en  text not null,
  nickname      text,
  full_name     text generated always as (first_name_en || ' ' || last_name_en) stored,
  school        text,
  phone         text check (phone is null or phone ~ '^[0-9]{10}$'),
  parent_phone  text check (parent_phone is null or parent_phone ~ '^[0-9]{10}$'),
  avatar_url    text,
  is_active     boolean not null default true,
  terminated_at timestamptz,
  expires_at    timestamptz,
  created_at    timestamptz not null default now(),
  updated_at    timestamptz not null default now()
);
create index students_full_name_trgm on students using gin (full_name gin_trgm_ops);
create index students_nickname_trgm on students using gin (nickname gin_trgm_ops);
create index students_wcode_prefix on students (wcode text_pattern_ops);

-- ---------------------------------------------------------------------------
-- Campaigns: point rules. A course's attendance campaign is its class key.
-- ---------------------------------------------------------------------------

create table campaigns (
  id                bigserial primary key,
  code              text unique,
  name              text not null,
  kind              text not null check (kind in ('attendance','enrollment','normal','specify_course')),
  points            integer not null check (points > 0),
  limit_per_student integer check (limit_per_student is null or limit_per_student > 0),
  is_active         boolean not null default true,
  created_at        timestamptz not null default now(),
  updated_at        timestamptz not null default now()
);
create index campaigns_kind_idx on campaigns (kind) where is_active;

-- ---------------------------------------------------------------------------
-- Courses, enrolment, class sessions
-- ---------------------------------------------------------------------------

create table courses (
  id                         bigserial primary key,
  name                       text not null,
  detail                     text,
  image_url                  text,
  teacher_id                 uuid references users(id),
  starts_on                  date not null,
  ends_on                    date not null,
  is_active                  boolean not null default true,
  limit_participation_points integer check (limit_participation_points is null or limit_participation_points > 0),
  created_at                 timestamptz not null default now(),
  created_by                 uuid references users(id),
  updated_at                 timestamptz not null default now(),
  updated_by                 uuid references users(id),
  constraint course_cycle_order check (ends_on >= starts_on)
);
create index courses_cycle_idx on courses (starts_on, ends_on);
create index courses_name_trgm on courses using gin (name gin_trgm_ops);

create table course_campaigns (
  course_id   bigint not null references courses(id) on delete cascade,
  campaign_id bigint not null references campaigns(id),
  purpose     text not null check (purpose in ('enrollment','attendance','other')),
  primary key (course_id, campaign_id, purpose)
);

create table enrollments (
  course_id   bigint not null references courses(id) on delete cascade,
  student_id  uuid not null references students(id),
  enrolled_at timestamptz not null default now(),
  enrolled_by uuid references users(id),
  primary key (course_id, student_id)
);
create index enrollments_student_idx on enrollments (student_id);

create table attendance_sessions (
  id          bigserial primary key,
  course_id   bigint not null references courses(id) on delete cascade,
  campaign_id bigint not null references campaigns(id),
  seq         smallint not null,
  name        text not null,
  starts_at   timestamptz,
  ends_at     timestamptz,
  status      text not null default 'scheduled'
              check (status in ('scheduled','live','closed','cancelled')),
  closed_at   timestamptz,
  closed_by   uuid references users(id),
  created_at  timestamptz not null default now(),
  constraint session_seq_positive check (seq > 0),
  constraint session_unique_seq unique (course_id, seq)
);
create index attendance_sessions_course_status_idx on attendance_sessions (course_id, status);

-- ---------------------------------------------------------------------------
-- Audit: intent, written by the service, not CDC.
-- ---------------------------------------------------------------------------

create table audit_log (
  id         bigserial primary key,
  actor_id   uuid references users(id),
  action     text not null,
  entity     text not null,
  entity_id  text not null,
  before     jsonb,
  after      jsonb,
  request_id text,
  at         timestamptz not null default now()
);
create index audit_log_entity_idx on audit_log (entity, entity_id, at desc);
create index audit_log_actor_idx on audit_log (actor_id, at desc);
