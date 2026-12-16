-- SEC-012: TOTP second factor + step-up freshness. Secrets are stored
-- encrypted (AES-GCM under a key derived from the deployment secret);
-- totp_last_counter makes every accepted code single-use across the drift
-- window. mfa_pending marks a password-proved session that has not yet
-- passed the second factor; step_up_at stamps the last step-up proof.
alter table users add column totp_secret_enc text;
alter table users add column totp_pending_enc text;
alter table users add column totp_last_counter bigint not null default 0;
alter table auth_sessions add column mfa_pending boolean not null default false;
alter table auth_sessions add column step_up_at timestamptz;
