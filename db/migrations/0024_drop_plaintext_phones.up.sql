-- SEC-002: drop plaintext phone columns. Guarded: refuses while any row
-- still has plaintext that was not backfilled into hash/enc form by
-- cmd/migrate (backfillPhones runs between 0023 and 0024 in `migrate up`).
do $$
begin
  if exists (select 1 from students where phone is not null or parent_phone is not null) then
    raise exception 'plaintext phones remain: run the cmd/migrate backfill (migrate up) first' using errcode = 'check_violation';
  end if;
end $$;
alter table students drop column phone;
alter table students drop column parent_phone;
