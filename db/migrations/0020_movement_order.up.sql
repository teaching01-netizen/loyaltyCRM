-- Global movement pages use this order without a leading student filter.
create index points_ledger_movement_idx on points_ledger (created_at desc, id desc);
