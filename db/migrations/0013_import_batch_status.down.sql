-- 0013_import_batch_status (down): drop the lifecycle column. Rows recorded
-- as running/failed keep their counts; only the status distinction is lost.

alter table import_batches drop column status;