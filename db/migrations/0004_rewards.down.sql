drop trigger if exists redemptions_transition on redemptions;
drop function if exists guard_redemption_transition();
drop table if exists redemptions;
alter table points_ledger drop constraint if exists points_ledger_reward_fk;
drop table if exists rewards;
