-- 0007_student_sessions: a student proves who they are once, then browses the
-- catalogue and spends points without re-entering their number on every call.
--
-- A student session is a capability for one student, not a staff login: it cannot
-- read a class roster, award points or reach any staff route.

create table student_sessions (
  id           text primary key,
  student_id   uuid not null references students(id) on delete cascade,
  created_at   timestamptz not null default now(),
  last_seen_at timestamptz not null default now(),
  expires_at   timestamptz not null,
  ip           inet,
  user_agent   text
);
create index student_sessions_student_idx on student_sessions (student_id);
create index student_sessions_expiry_idx on student_sessions (expires_at);
