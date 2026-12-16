# Data classification and handling rules (SEC-014)

Last verified against the tree: 2026-12-13 (reaudit). Tiers define handling obligations; where a duty is the deployer's (TLS, DB grants, backup custody), the doc says so instead of asserting it exists.

## Tiers

### Tier 0 - Credential material (highest protection)

Contents: staff password hashes (argon2id); student phone HMACs and encrypted copies; session token hashes (staff and student); QR_SECRET and every derived key; legacy site password and target-database DSN (environment only).

Rules:
- Never logged, never returned by any API, never exported except: migration bundles carry password hashes and phone numbers by design (the operator-portable copy, administrator-only PermAdministrator export) - treat every bundle file as Tier 0 in transit and at rest. (Staff TOTP secrets were removed with migration 0027.)
- Database access restricted to the application runtime user and DBA break-glass; the runtime user must not hold DDL or audit-table mutation rights where the platform allows separation (deployment duty, listed in the re-audit conditions).
- Backups containing Tier 0 data must be encrypted at rest or destroyed after cutover; the re-audit leaves backup custody as a pre-production verification, not an assumption.
- Rotation and destruction follow the crypto inventory runbook.

### Tier 1 - Student PII (minors)

Contents: W-codes, names, nicknames, schools, balances; phone numbers in plaintext form only inside: PermStudent-masked admin DTOs (last four digits), migration bundle exports (administrator-only), the harvest lake during migration (operator custody, gitignored), and operator handover files.

Rules:
- Admin surfaces show phones masked (last four digits) to PermStudent consumers and nothing to other staff roles (field-level gate, cycle 1/4). Student self-service never exposes phone numbers.
- Bundle exports and the harvest lake are Tier 0 in handling terms (they carry Tier 1 plaintext phones plus Tier 0 hashes).
- Student login attempts store the presented W-code and IP only - never a phone (schema-enforced, see logging inventory).
- Retention: account records are retained while the student is enrolled; termination closes sign-in and wipes sessions but retains the record (the ledger foreign key is the audit trail). Hard deletion, where a data-subject request requires it, is an operator procedure: delete the student row (ledger rows cascade decisions are a DBA-reviewed migration, not an app button) - no self-service deletion exists today; record any such request and its handling in the ops log.

### Tier 2 - Operational records

Contents: audit_log (actor, action, before/after summaries - never secrets), staff and student login attempt tables, points ledger (append-only by trigger), redemption queue, sync job history.

Rules:
- Readable only through PermAdministrator surfaces (audit page, migration exports) or DBA access.
- Ledger rows are immutable (database trigger refuses UPDATE/DELETE; corrections are new signed rows).
- Retention is operator policy: this codebase defines no automatic purge job. Recommended floor: retain audit_log and attempt tables for at least one school year past the events, then purge by documented operator SQL in a maintenance window and log the purge itself. Until a deployer adopts a schedule, retention is INDEFINITE BY DEFAULT - do not claim otherwise in privacy notices.

### Tier 3 - Operational/public

Contents: course catalogue (names, dates, teacher names), reward catalogue text, uploaded media images (served publicly by unguessable UUID after decode-validation and antivirus scanning), sanitized rich-text descriptions.

Rules: served with sniffed content types, nosniff, and CSP; media bytes are immutable per id (replacement is a new upload).

## Cross-cutting handling rules

- Encryption: Tier 0/1 at rest as implemented (see crypto inventory: argon2id, HMAC phones, AES-GCM copies, hashed session tokens). Database-level encryption (disk/volume) is a deployment duty and is NOT VERIFIED by this audit.
- Integrity: ledger append-only trigger; audit_log has no immutability trigger (documented gap - protect via DB grants, deployment duty); bundle manifests carry hashes for transfer integrity.
- Logging of sensitive data: application logs never contain phone numbers, passwords, tokens, or request bodies; request logs record the route pattern, never the raw path (check-in capability URLs cannot leak into log stores through the app logger - edge/access logs are the deployer's separate duty). See the logging inventory.
- Privacy-enhancing choices already in code: masked phone display, uniform unauthenticated login failures (no account-state oracle), redacted student lists for non-PermStudent staff, no analytics or third-party requests from the app (the only external embeds are staff-authored YouTube/Vimeo-nocookie iframes, frame-src allowlisted in CSP).
- Exports: CSV/XLSX downloads are no-store, formula-neutralized, and permission-gated per surface; migration bundle export additionally requires PermAdministrator.

## Authorization model (field-level rules summary, V8.1.2)

Function-level rules live in the route table (`internal/httpapi/routes.go`):
every staff route declares a permission or an allowlist justification
machine-checked by `TestStaffRoutesWithoutPermissionAreAllowlisted`.
Classroom operation (rooms, QR lifecycle, awards, corrections, manual
check-in, absences, streams) requires `class_attendance` at the route and
again in the room/ledger services. Field-level rules:

- Student phones: full values are never returned by any API. PermStudent
  consumers see masked last-four digits; all other staff roles see neither
  phone field (redacted DTO); writes accept a replacement number only, and
  a replacement revokes the student's sessions in the same transaction.
- Student lists/search: accounts holding none of student/course/campaign
  permissions are refused; picker surfaces (enrolment, campaign awards)
  work on redacted rows.
- Credential material: password hashes are never in any DTO; session
  lists expose only ids/IP/user-agent/timestamps. Staff TOTP two-factor was
  removed by migration 0027; privileged mutations are gated by session +
  permission + CSRF only.
- Session-scoped self-service (own sessions, own devices, password
  changes) requires the caller's own authenticated session; device
  management additionally requires a full (non-scan) login.
