-- Keep the original response even if the student spends points before retry.
create table ledger_write_receipts (
  actor_id uuid not null references users(id),
  operation_id uuid not null,
  ledger_id bigint not null references points_ledger(id),
  balance integer not null check (balance >= 0),
  primary key (actor_id, operation_id)
);
