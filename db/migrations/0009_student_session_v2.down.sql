-- 0009_student_session_v2 down: back to one opaque text id and one expiry.
-- Tokens were hashed on the way up, so the restored rows cannot be signed in
-- with again; a session is cheap, a compatibility shim is not.

comment on column student_sessions.last_seen_at is null;

alter table student_sessions drop constraint student_sessions_token_hash_shape;
alter table student_sessions drop column absolute_expires_at;
alter table student_sessions drop column kind;
alter table student_sessions rename column token_hash to id;
