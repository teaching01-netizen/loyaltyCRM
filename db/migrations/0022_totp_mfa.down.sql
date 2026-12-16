alter table auth_sessions drop column step_up_at;
alter table auth_sessions drop column mfa_pending;
alter table users drop column totp_last_counter;
alter table users drop column totp_pending_enc;
alter table users drop column totp_secret_enc;
