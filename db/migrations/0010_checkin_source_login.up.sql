-- 0010_checkin_source_login: the two doors record different evidence.
--
-- A scan is recorded as 'qr'. A check-in made from a signed-in student's class
-- list is 'login': it proves the account, not that the phone was in the room.
-- Keeping them apart is what makes that distinction auditable later.

alter table checkins drop constraint checkins_source_check;
alter table checkins add constraint checkins_source_check
  check (source in ('qr', 'manual', 'import', 'login'));
