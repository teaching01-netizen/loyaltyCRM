-- 0013_import_batch_status: batches are recorded when an import starts.
-- Imports run row-by-row in the request; recording the batch only at the end
-- meant an interrupted import (client disconnect, deadline, deploy) left
-- committed rows with no evidence they were ever imported. The batch now
-- opens as 'running' before the first row and is finalized to 'completed'
-- or 'failed' (interrupted) with its counts. Legacy rows are 'completed'.

alter table import_batches
  add column status text not null default 'completed'
    check (status in ('running','completed','failed'));