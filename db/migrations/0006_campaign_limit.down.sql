drop index if exists points_ledger_one_per_campaign;

create unique index points_ledger_one_per_campaign
  on points_ledger (student_id, campaign_id)
  where origin = 'campaign' and corrects_entry_id is null;

alter table points_ledger drop column if exists campaign_limit;
