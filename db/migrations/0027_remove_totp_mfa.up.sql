-- Staff two-factor sign-in removed (owner decision): drop the TOTP
-- columns added by 0022. Sessions are password-only again; privileged
-- actions rely on session + permission + CSRF.
alter table auth_sessions drop column step_up_at;
alter table auth_sessions drop column mfa_pending;
alter table users drop column totp_last_counter;
alter table users drop column totp_pending_enc;
alter table users drop column totp_secret_enc;
