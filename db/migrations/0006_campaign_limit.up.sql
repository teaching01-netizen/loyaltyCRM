-- 0006_campaign_limit: the one-per-campaign index applied to every campaign.
--
-- 0002 made points_ledger_one_per_campaign unique on (student_id, campaign_id)
-- for every origin = 'campaign' row. That refuses a second award even when the
-- campaign allows three, so a limit above one could never award twice. The
-- design intends the index to guard a limit of one only, and the row lock in the
-- service to guard every limit above one.
--
-- A partial index cannot read campaigns.limit_per_student, so the limit is
-- recorded on the ledger row. Each campaign award then carries the limit that
-- was in force when it was written, and the index can be scoped to it.

alter table points_ledger
  add column campaign_limit integer
  check (campaign_limit is null or campaign_limit > 0);

-- No backfill. The ledger is append-only, so a row written before this migration
-- cannot be changed to carry a limit: the trigger refuses it, as it should.
-- Earlier campaign rows keep a null limit, and the partial index below ignores
-- them, which is correct because they were written under the old rule and the
-- service has never awarded from a campaign before this migration.

drop index if exists points_ledger_one_per_campaign;

create unique index points_ledger_one_per_campaign
  on points_ledger (student_id, campaign_id)
  where origin = 'campaign' and corrects_entry_id is null and campaign_limit = 1;
