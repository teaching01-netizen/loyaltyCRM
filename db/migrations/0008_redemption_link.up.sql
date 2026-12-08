-- 0008_redemption_link: a spend row names the redemption it paid for, and a
-- cancellation refunds it by correcting that exact row rather than by guessing
-- from student and reward.
--
-- Without this column the ledger view can only say "spent on this reward", and a
-- cancellation cannot point at the row it reverses.
--
-- History is not backfilled. The ledger is append-only, and a migration that
-- rewrites it is the one thing the trigger exists to prevent. Rows written before
-- this column fall back to matching student and reward, which is all that can be
-- said about them.

alter table points_ledger
  add column redemption_id bigint;

alter table points_ledger
  add constraint points_ledger_redemption_fk
  foreign key (redemption_id) references redemptions(id);

create index points_ledger_redemption_idx
  on points_ledger (redemption_id)
  where redemption_id is not null;
