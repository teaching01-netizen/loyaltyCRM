-- 0011_parity_features (down): restore the original seed presets ONLY.
--
-- Deliberately NON-destructive, unlike a textbook down migration:
--   * adjustment_presets and media_assets (and their data) are left in
--     place. Dropping them would destroy uploaded course/reward images
--     and preset history that a later re-upgrade needs, and the previous
--     binary simply ignores tables it does not know.
--   * import_batches rows recorded under the widened kinds ('courses',
--     'campaign_awards') are kept. Re-applying the narrower check would
--     require deleting them, and the widened check is harmless to the old
--     binary, which only ever writes the original kinds.
-- Ledger rows are never touched by a migration, in either direction.

update roles set permissions = array['home','class_attendance','course','student','reward']
where name = 'Teacher';

update roles set permissions = array['home'] where name = 'Tester';