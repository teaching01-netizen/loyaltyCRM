-- 0016_qr_cycle_generation: bind QR tokens to a persistent cycle generation.
--
-- Finding 09: rotations reset to 0 on reopen/restart and the old token was
-- HMAC(session, rotation, issued-at-second), so a code from the previous
-- cycle revived -- byte-identically when the reopen happened in the same
-- second. The generation lives on the session row (not derived from any
-- clock), increments atomically under the session lock on reopen and on
-- restart-with-rotation-reset, and is carried inside every issued token.
--
-- Existing and imported rows start at generation 1 (the column default;
-- imports insert without naming the column). Generation 0 is
-- never issued by a migrated session: versioned tokens carrying 0 (or the
-- pre-0016 unversioned format) are refused at resolution and at write time.
--
-- Cutover: codes already on screen are the old format and will be refused
-- after deploy; live rooms need a fresh code (rotate/reopen/restart, or
-- simply the next State refresh after upgrade, which reissues versioned).

alter table attendance_sessions
  add column qr_cycle_generation bigint not null default 1,
  add constraint session_qr_cycle_generation_positive check (qr_cycle_generation >= 1);
