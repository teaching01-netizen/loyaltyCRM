-- Restore the SEC-012 TOTP second-factor columns (see 0022).
alter table users add column totp_secret_enc text;
alter table users add column totp_pending_enc text;
alter table users add column totp_last_counter bigint not null default 0;
alter table auth_sessions add column mfa_pending boolean not null default false;
alter table auth_sessions add column step_up_at timestamptz;
