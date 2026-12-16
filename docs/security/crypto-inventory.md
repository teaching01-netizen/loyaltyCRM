# Cryptographic inventory and key lifecycle (SEC-014)

Last verified against the tree: 2026-12-13 (reaudit). This inventory is the single place an auditor should look for every primitive and key in use. Deployment-dependent items say so explicitly.

## Keys and where they live

| Key | Source | Storage | Used for |
|---|---|---|---|
| QR_SECRET (32 random bytes, base64 in env) | Operator-generated (openssl rand -base64 32) | Environment only (secret manager or 0600 env file); never in source, never in build artifacts | Root secret. Directly signs QR tokens; derives the two sub-keys below |
| Phone pepper | HMAC-SHA256(QR_SECRET, checkin-phone-hash-v1) | Derived at boot, memory only | HMAC-SHA256 keyed hash of student/parent phones (verification by recomputation) |
| Phone encryption key | HMAC-SHA256(QR_SECRET, checkin-phone-enc-v1) | Derived at boot, memory only | AES-GCM encrypted phone copies (admin masking and bundle export recovery) |
| DATABASE_URL password | Operator/DBA | Environment only | PostgreSQL authentication (TLS to the database is a deployment duty) |
| OLD_SITE_PASSWORD, FULL_SYNC_TARGET_DATABASE_URL | Operator | Environment only | Legacy site login; empty target DSN disables the rebuild feature |

No other long-lived keys exist. Session tokens, CSRF tokens and temp passwords are per-use random values, not keys. Derived keys exist only in the one binary's memory: no key is shared with more entities than its purpose requires, and domain separation prevents cross-purpose reuse.

## Algorithms and parameters (as implemented)

| Use | Algorithm | Parameters | Location |
|---|---|---|---|
| Staff passwords | argon2id | m=65536 KiB, t=3, p=4, 16-byte salt, 32-byte key | internal/service/auth.go |
| QR check-in tokens | HMAC-SHA256 truncated to 16 bytes over a binary payload (session id, generation, rotation, issued-at unix seconds) | TTL from QR_TTL_SECONDS (10-120, default 60), 10s grace; current-or-previous rotation acceptance (see PRODUCT.md, SEC-009 decision) | internal/qr/qr.go |
| Staff session tokens | 256-bit crypto/rand, stored as SHA-256 hex | Idle 12h sliding, 7d absolute | auth_sessions.id |
| Student session tokens | 256-bit crypto/rand, stored as SHA-256 hex | Scan: fixed 30m never sliding. Login: 30d idle sliding, 365d absolute, max 5 concurrent devices (evict-oldest) | student_sessions.token_hash |
| CSRF tokens | Staff: 256-bit random per session. Student: SHA-256(student-csrf: + stored session hash) | Double-submit cookie, constant-time compare | internal/service |
| Student phones | HMAC-SHA256 (pepper above) for verification; AES-256-GCM for the reversible copy | Digits-only normalization before hashing | internal/service/phone_crypto.go |
| Transport | TLS 1.2+ at the terminating edge (deployment duty) | App emits HSTS max-age=31536000 includeSubDomains outside dev, plus CSP/nosniff/Referrer-Policy/Permissions-Policy on every response | internal/httpapi/middleware.go |

No home-grown ciphers and no JWTs. Staff TOTP two-factor sign-in existed briefly (migration 0022) and was removed by migration 0027 (owner decision); no TOTP code, key or column remains in the tree.

## Lifecycle (NIST SP 800-57 aligned, proportionate)

- Generation: operator runs openssl rand -base64 32 per deployment; per-installation secrets only. Dev may run with an ephemeral generated value (config warns when QR_SECRET is unset during migrate backfill) - never shared between environments.
- Storage: environment or secret-manager injection at boot; a 0600 env file on disk if a file must be used; never committed (.gitignore covers .env), never copied into the binary or SBOM. MEDIA_SCAN_CMD names an antivirus binary (for example clamdscan) for upload scanning; it is configuration, not key material.
- Use: derived sub-keys exist only in process memory. Phone ciphertexts are the only key-derived material at rest; plaintext secrets never touch the database.
- Rotation: see the runbook below. Rotate annually and immediately on suspected compromise.
- Destruction: replace the secret value and restart; old derived keys cease to exist with the process. Remove the old value from the secret store and from operator shell histories.
- Review: this inventory is reviewed at every release and whenever a primitive changes; the reviewer updates the last-verified line.

## QR_SECRET rotation runbook (read before touching it)

QR_SECRET is load-bearing for three things; rotating it without the steps below breaks student phone sign-in. Do this outside class hours: projected QR codes die instantly on cutover and in-flight scans must re-scan.

Consequences inventory:

1. QR tokens - signed with QR_SECRET directly. Cutover invalidates every outstanding code. No data migration needed.
2. Student phones - phone_hash is pepper-rooted and phone_enc is encrypted under the derived key. Recompute first: recover plaintext via the old enc copy, then write new hash+enc under the new derivations for every student (the cmd/migrate backfill idiom: stop readers, recompute in one transaction, verify counts, then cut over).
3. Student and staff sessions - token hashes are unkeyed SHA-256, so live sessions survive a rotation. No forced sign-out is required; if rotation is compromise-driven, also revoke sessions via the admin surfaces and force administrator password resets.

Sequence:

1. Generate the new secret; stage both values in the secret store.
2. In a maintenance window (no live classes): recompute (2) with old+new secrets; verify row counts and spot-check one student phone sign-in against a staging copy.
3. Point the deployment at the new QR_SECRET; restart (single-replica deployment only - see README).
4. Confirm: staff login, student login with own and parent phone, room QR issue and scan.
5. Destroy the old secret. Record the rotation (date, operator, reason) in the ops log; update this inventory.

Related: the antivirus scanner binary named by MEDIA_SCAN_CMD is external tooling (for example ClamAV clamdscan installed on the host); its signature database updates are the host operator duty, not an application key.
