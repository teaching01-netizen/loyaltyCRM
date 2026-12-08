-- 0009_student_session_v2: a student capability now has a kind and a hash.
--
-- A scan lasts one class and never slides; a login is remembered on the device
-- and renewed on use. The token is stored as its SHA-256, so a dump of this
-- table is not a set of usable cookies.
--
-- Every existing row is a 30-minute scan capability (or one developer login), so
-- the table is truncated rather than migrated: a stored token cannot be turned
-- into its own hash without the cookie, and a session that lasts one class is
-- not worth a compatibility path.

delete from student_sessions;

alter table student_sessions rename column id to token_hash;

alter table student_sessions
  add constraint student_sessions_token_hash_shape
    check (token_hash ~ '^[0-9a-f]{64}$');

alter table student_sessions
  add column kind text not null default 'scan'
    check (kind in ('scan', 'login')),
  add column absolute_expires_at timestamptz not null default now();

alter table student_sessions alter column absolute_expires_at drop default;

comment on column student_sessions.last_seen_at is
  'Last renewal, not last request: an authentication read never writes this row.';
