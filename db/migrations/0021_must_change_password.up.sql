-- SEC-004: an initial credential (seed bootstrap, administrator-set
-- temporary password) must be replaced at first sign-in. The flag is the
-- server-side record that distinguishes an initial password from a chosen
-- one; without it there is no way to refuse the initial password forever.
alter table users add column must_change_password boolean not null default false;
