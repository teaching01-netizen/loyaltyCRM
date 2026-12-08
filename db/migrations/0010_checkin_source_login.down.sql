-- 0010_checkin_source_login down: fold login rows back into qr so the older
-- constraint can be restored without losing a check-in.

update checkins set source = 'qr' where source = 'login';

alter table checkins drop constraint checkins_source_check;
alter table checkins add constraint checkins_source_check
  check (source in ('qr', 'manual', 'import'));
