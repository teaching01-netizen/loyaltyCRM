alter table import_batches add column operation_id uuid, add column operation_digest bytea;
create unique index import_batches_operation on import_batches(actor_id, kind, operation_id) where operation_id is not null;
