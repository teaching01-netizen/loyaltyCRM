-- Losing live receipts would make retries payable again.
do $$
begin
  lock table ledger_write_receipts in access exclusive mode;
  if exists (select 1 from ledger_write_receipts) then
    raise exception 'ledger write receipts exist; retain this additive migration during application rollback';
  end if;
  drop table ledger_write_receipts;
end $$;
