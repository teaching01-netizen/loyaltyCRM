-- 0018_mig_ledger_map down: drop the ledger source mapping.
drop index mig_ledger_map_ledger_idx;
drop table mig_ledger_map;
