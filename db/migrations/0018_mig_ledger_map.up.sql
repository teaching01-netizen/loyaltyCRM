-- 0018_mig_ledger_map (S12): source identity for ledger rows landed by a
-- bundle apply.
--
-- A bundle ledger row carries its source id; an apply preserves that id as
-- the live points_ledger id, but nothing recorded that the live row came
-- from a bundle. Without the mapping, a later bundle row with the same
-- business tuple (student, points, origin, refs, description, created_at)
-- but a different id is indistinguishable from a re-keyed copy of the
-- bundle-applied row, so apply quarantined every tuple twin -- including
-- legitimate identical adjustments.
--
-- mig_ledger_map records (source_space, source_id) -> live ledger id for
-- every staged row that landed. The apply/diff tuple guard now blocks a
-- tuple match only when the matching live row is mapped from a DIFFERENT
-- source id (a rekey of a bundle-applied row). A tuple match against an
-- unmapped (app-created) live row applies as a new row and is mapped:
-- cross-bundle identical twins whose first copy was app-created both
-- survive. A replay of an already-mapped source id is a no-op (id conflict
-- on insert + on-conflict-do-nothing mapping insert).
--
-- Residual ambiguity (accepted, loud): two genuinely distinct but
-- tuple-identical events where the FIRST landed from a bundle cannot be
-- distinguished from a re-keyed copy of that bundle row. The later tuple
-- is quarantined as a suspected rekey for operator review (re-apply with
-- the original source id, or fix the bundle) rather than silently doubled.

create table mig_ledger_map (
  source_space text not null,
  source_id    bigint not null,
  ledger_id    bigint not null references points_ledger(id),
  primary key (source_space, source_id)
);
create index mig_ledger_map_ledger_idx on mig_ledger_map (ledger_id);
