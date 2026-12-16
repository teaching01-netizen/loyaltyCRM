# Logging inventory (SEC-014)

Last verified against the tree: 2026-12-13 (reaudit). Every log-producing layer in the application, its fields, destination, and review duty. Where custody depends on deployment (shipping, retention enforcement, access grants), the doc states the deployer obligation instead of asserting it exists.

## 1. Application request log (slog, stdout)

Producer: HTTP middleware request logger (internal/httpapi/middleware.go), one structured line per request.
Fields: method, route (chi route PATTERN, never the raw path - check-in capability tokens in URLs cannot leak through this logger), status, bytes, ms, request_id, actor (staff user id when authenticated), cause (wrapped error text on 5xx and panics; panic lines also log the route pattern only). Levels: progress INFO, client errors WARN, server errors/panics ERROR.
Never logged: request/response bodies, passwords, phone numbers, session or CSRF tokens, QR tokens.
Destination: process stdout. Shipping to a separate collector is a DEPLOYMENT duty and remains NOT VERIFIED until the deployer proves it (see re-audit conditions): run under a supervisor/collector that forwards stdout off-host, with alerting on ERROR lines and on repeated 401/403 auth failures.
Retention/access: collector-side (deployer policy). Recommended minimum: 90 days online, 1 year archived, access restricted to operators. The application itself retains nothing.

Secondary slog lines (same destination): boot/config errors (secret values are never formatted into these messages), seed output (generated passwords are printed once to stderr for the operator, never to slog fields), workers (sync/harvest jobs), and best-effort failure notices via logContinue (session touching, attempt recording) which never fail the request.

## 2. Audit log (audit_log table)

Producer: audited write transactions across services (store.Audited pattern: the act and its record commit together or not at all; a nil spec commits unaudited for the few paths that never audited, e.g. login completion).
Fields: actor id, action, entity type/id, before/after JSON summaries. Before/after payloads are summaries chosen per action and never contain passwords, hashes, tokens, or phone numbers (phone changes record only a boolean flag).
Actions in use (internal/service/auditlog.go): award.points, award.correct, points.adjust, checkin.manual, checkin.removed, absence.note, redemption.deliver, redemption.reject, redemption.redeem, redemption.cancel, enrollment.add, enrollment.remove, course.create, course.update, course.archive, campaign.create, campaign.update, campaign.award, student.create, student.update, student.terminate, student.reactivate, staff.create, staff.active, staff.role, role.update, role.create, role.delete, staff.password_reset, staff.password_change, staff.session_terminate, points.preset_create, points.preset_delete, reward.create, reward.update, import.run, migration.export, migration.upload, migration.sync_run, migration.sync_apply, migration.full_sync
Review surface: PermAdministrator audit page (/admin/audit) with actor/action/entity filters; JSON export via the same gated API.
Integrity note: audit_log has no immutability trigger (documented gap from the original audit). Protection is by database grants: the runtime user must not hold UPDATE/DELETE on audit_log (deployment duty, NOT VERIFIED until grants are reviewed). Any in-app purge must itself be recorded in the ops log.
Retention: operator policy (see data classification Tier 2): recommended floor one school year past the event, then documented manual purge.

## 3. Staff login attempts (login_attempts table)

Producer: service.Auth.SignIn - every password attempt that reaches credential checking (success and failure, including unknown accounts via the dummy-verify path). Rate-limited attempts (limiter refusal before credential check) are NOT recorded, by design, to keep the table meaningful under attack.
Fields: email as presented (lower-cased), source IP, succeeded, timestamp. Never passwords.
Use: throttling support and weekly operator review for credential-stuffing patterns (query by IP/email concentration).

## 4. Student login/identify attempts (student_login_attempts table)

Producer: service.Capability on both student doors - IssueLogin (door=login) and the scan/identify proof (door=identify). Records successes and failures that pass the rate limiter; malformed-credential attempts after the limiter are recorded as failures. Rate-limited attempts are excluded by design (same rationale as staff).
Fields: wcode as presented (truncated to 32 chars), source IP, door (login|identify), succeeded, timestamp. The schema has no phone or password column by construction.
Use: detect wcode enumeration and phone-guessing patterns; review weekly alongside staff attempts.

## 5. What is NOT logged (by construction)

Passwords (any door), phone numbers (any door), session/CSRF tokens, QR token values, request/response bodies, migration bundle contents. Edge/proxy access logs are outside the application: token-bearing check-in URLs must be excluded from edge/analytics logging by the deployer (pre-production verification, re-audit condition).

## Review duties (operator)

- Weekly: skim audit page for staff.session_terminate, staff.password_reset, migration actions; query both attempt tables for failure concentrations by IP and identifier.
- On incident: preserve stdout logs + audit_log snapshot before rotating credentials or purging anything; the audit trail is the attribution record for every privileged act.
- Shipping verification (pre-production, NOT VERIFIED until done): prove a test security event (failed login burst) traverses stdout -> collector -> alert path end to end.
