-- 0017_staff_integrity down: drop receipts and lease columns.
drop table delivery_operation_targets;
drop table delivery_operations;
drop table adjustment_operation_targets;
drop table adjustment_operations;
drop index sync_jobs_lease_idx;
alter table sync_jobs
  drop column lease_expires_at,
  drop column owner_token;
