-- 0016 down: drop the cycle generation. Tokens issued at generation > 1
-- become unresolvable after a downgrade (the old format rejects them by
-- length) and rows re-added by a later up start again at generation 1;
-- rooms need fresh codes either way (fail closed, never revive).

alter table attendance_sessions
  drop constraint session_qr_cycle_generation_positive,
  drop column qr_cycle_generation;
