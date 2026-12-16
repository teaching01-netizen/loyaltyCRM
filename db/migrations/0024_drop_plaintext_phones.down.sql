-- Downgrade re-adds the plaintext columns EMPTY: hashes (0023) survive, but
-- a downgraded binary cannot sign students in by phone until an operator
-- restores phone from phone_enc. Documented downgrade semantics (0023+).
alter table students add column phone text;
alter table students add column parent_phone text;
