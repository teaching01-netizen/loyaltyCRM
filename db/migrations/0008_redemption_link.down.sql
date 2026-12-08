drop index if exists points_ledger_redemption_idx;
alter table points_ledger drop constraint if exists points_ledger_redemption_fk;
alter table points_ledger drop column if exists redemption_id;
