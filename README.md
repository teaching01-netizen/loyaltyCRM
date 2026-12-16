# Check-in

A rebuild of the Warwick attendance and rewards system: staff check students into
classes with a rotating QR code, award class points, and fulfil reward
redemptions.

Design: [docs/design/](docs/design/README.md). Architecture:
[docs/architecture/](docs/architecture/README.md).

## What works today

| Surface | State |
|---|---|
| Staff sign-in, sessions, permissions | Working. argon2id, server session table, CSRF on mutations, login throttle |
| Courses list, cycle state, search | Working. `Open room` goes straight to the live or next class |
| Room: persistent QR, rotation, roster | Working. Server-rendered SVG, 5 rotations, explicit restart, live stream over SSE |
| Award points with limit and undo by correction | Working. Row lock, append-only ledger, `LIMIT_REACHED` as a sentence in the row |
| Absences, manual check-in with a note | Working. The correction the Warwick admin never offered |
| Student check-in by QR link | Scan with a phone camera, enter six digits or paste a W-code, then confirm. Repeat scans do not award points twice. |
| Student sign-in | Student number and registered phone unlock classes, account history and the reward bag (30-day idle, 365-day cap, five devices max; phones hashed/encrypted at rest; attempts logged). |
| Warwick Points | Classroom sessions can browse rewards. Redemption and cancellation require full sign-in. |
| Student arrival | Attendance confirmation, points earned and optional sign-in. Rescanning in the same page keeps an unfinished number. |
| Ledger, adjustments, reconciliation query | Working |
| Rewards, redemption queue, bulk deliver, reject | Working. Partial failure reported per row |
| Admin: courses, campaigns, students, staff, rewards, enrolments | Working. Search-first lists with real write paths |
| Audit log, written per act, readable at `/admin/audit` | Working. Awards, corrections, check-ins, terminations, role changes and role edits |
| Campaign awards, a Give points sheet on the campaign row | Working. The amount is the campaign's, never the request's, and an attendance campaign says `From a class` |
| Role editing, ten permission checkboxes at `/admin/roles` | Working. An unknown flag and an administrator dropping its own role permission are refused |
| Your own sessions at `/account`, list and revoke | Working. End asks first and names the browser |
| Ledger CSV export | Working. One CSV writer over `encoding/csv`, so a comma or a quote in a description stays in its column |
| Excel import and templates | Working. Students, enrolments, campaigns, courses and campaign-award lists import from `.xlsx` with per-row failures and downloadable templates; every import is recorded as a batch |
| Global points movement, balances, adjustment presets | Working. `/points` searches all movements (CSV export), lists balances, and maintains named adjustment presets applied from the student ledger |
| Image upload, role create/delete, staff password reset | Working. Course/reward images upload (PNG/JPEG, served by the binary); roles can be created and deleted with guards; an administrator can reset a staff password (sessions revoked in the same transaction) |


## Classroom QR links

The room encodes a full check-in URL on every rotation. By default it uses the request host with HTTPS in staging and production. If a proxy rewrites the host or staff use a separate domain, set `CHECKIN_PUBLIC_ORIGIN` to the student-facing HTTPS origin (scheme and host, no path). Route both `/checkin/*` and `/api/*` to the app on that origin. A phone cannot use the projector computer's localhost address.

Before opening a live class, scan a test room from a fresh mobile browser. Confirm the right class appears and a test student can check in once. Test a new rotation and verify the roster still has one entry.

## Prerequisites

Go 1.26, Node 22 or newer, PostgreSQL 16 or newer. `scripts/go.sh` keeps Go's
module and build caches in `$TMPDIR`, because the default `GOPATH` is outside the
folder this project runs in.

## Run it

```sh
# 1. A database and the schema
createdb checkin
export DATABASE_URL="postgres://$(whoami)@localhost:5432/checkin?sslmode=disable"
./scripts/go.sh run ./cmd/migrate up

# 2. A staff account and a demo term (dev only gets the demo term)
#    Put a stable QR_SECRET in .env first (openssl rand -base64 32): the seed
#    hashes demo student phones with it, and the api must share the value or
#    demo student logins will not verify.
./scripts/go.sh run ./cmd/seed
#    There is no default password: the seed generates one per account and
#    prints it once (admin@warwick.test, teacher@warwick.test), flagged
#    must-change, so each account chooses its own at first sign-in. To pick
#    dev passwords instead, set SEED_ADMIN_PASSWORD / SEED_TEACHER_PASSWORD.
#    Outside dev the seed refuses to run without an explicit generation:
#      APP_ENV=prod ./scripts/go.sh run ./cmd/seed -generate-password
#    That creates only the bootstrap administrator (no demo data) with a
#    generated must-change password, printed once.

# 3. The app
cd web && npm install && npm run build && cd ..
QR_SECRET="$(openssl rand -base64 32)" \
./scripts/go.sh run ./cmd/api
# http://localhost:8080
```

`web/vite.config.ts` builds into `webui/dist`, which the Go binary embeds, so one
process serves the app and the API on one origin. That is what removes CORS and
makes the session cookie a cookie. For front-end work with reload, run
`npm run dev` in `web/`: it proxies `/api` to the Go server on 8080.

## Check it

```sh
./scripts/go.sh vet ./...
TEST_DATABASE_URL="postgres://$(whoami)@localhost:5432/checkin_test?sslmode=disable" \
  ./scripts/go.sh test -race ./...
cd web && npm run typecheck && npm run build
```

CI (`.github/workflows/ci.yml`) runs the same gates on every push: vet, Go
tests against PostgreSQL, `govulncheck`, `npm audit`, web typecheck/build/
tests, and SBOM generation.

## Running in production

The binary itself serves plain HTTP. **A TLS-terminating edge (reverse proxy
or load balancer) is mandatory in staging/production**: terminate HTTPS
there, forward to the binary, and set `CHECKIN_PUBLIC_ORIGIN` to the public
HTTPS origin for projected QR codes. The non-dev security headers depend on
it — HSTS and the `__Host-` session cookies are only honoured by browsers
over HTTPS, so exposing the binary directly on HTTP quietly disables both.
All subdomains of the public origin must also be HTTPS (the HSTS header
sets `includeSubDomains`).

Follow the [Railway release and recovery runbook](docs/runbooks/railway.md).
Use one application replica and one private Railway PostgreSQL service in
Singapore. Deploy a clean commit only. Docker builds Node 22 assets before
Go embeds them. Leave `STATIC_DIR` and `ADDR` unset so the API serves the
embedded app on Railway's `PORT`. Enable `TRUST_PROXY` only behind an edge
that replaces `X-Real-IP`. Forwarded chains are ignored.

Use `migrate up` in pre-deploy and gate on `/readyz`. Preserve the same
vaulted `QR_SECRET` for migration, bootstrap, API, rollback and restore.
Changing it breaks student logins and phone decryption. Run
`seed -generate-password` privately once after readiness. Keep all legacy
credentials unset. QR defaults are 60 seconds and five rotations.

The image includes ClamAV. Follow the runbook's signature refresh schedule
and test a real upload before opening classrooms. A scanner executable on
PATH alone does not establish protection. Scanner errors must block storage.

## Staff sign-in

Staff sign-in is email + password (argon2id, 64 MiB) over a server-side
session (12 hour idle, 7 day absolute), with CSRF on every mutation and a
dimensioned per-IP/per-account login throttle. `users.must_change_password`
restricts an initial credential to changing the password.

Two-factor sign-in (TOTP) was added in migration 0022 and removed by
migration 0027 (owner decision, 2026-12): sessions are password-only again,
and privileged actions rely on session + permission + CSRF. The earlier
break-glass SQL no longer applies because its columns are gone; an
administrator uses the Staff screens (role, active, password reset and
session termination, each audited) instead.

## Automatic Warwick sync

Apply migration 0029 before starting the API. In **Migration & Sync**, test the legacy connection and save a schedule. It starts off. The API checks for due runs every 30 seconds and coalesces missed intervals. The administrator who saves the schedule must retain administrator access. Closing the dashboard has no effect on the worker.

- **Preview changes only** compares legacy records with the current database.
- **Refresh all details and preview** also refreshes cached details and the full movements export.
- **Automatically apply safe changes** merges eligible records after each scheduled preview. Choose **Off** and save to prevent future runs and pending automatic applies. A transaction already committing may finish.

**Apply sync** uses the saved preview for a regular sync or a new full rebuild. Previews expire 24 hours after starting and are superseded by a newer completed job of the same kind or a newer applied job. For older jobs use **Sync now** to generate a new preview. Full rebuilds still need an empty target.

The merge can add students, courses, campaigns, course links, enrollments, sessions and check-ins. Existing students, courses and campaigns can receive updates after a matching baseline has been recorded and while their local values remain unchanged. Review discrepancies separately. The merge does not switch databases, delete records, transfer media files, change staff access, or import rewards, redemptions or points history.

### Apply everything from a full rebuild

Open the latest completed rebuild in job history and choose **Review full import**. The app checks the configured target against the original manifest, including the audit entry for older jobs. Review the snapshot date, quarantines, balance differences and proposed additions. Confirm **Apply everything** only if the rebuilt ledger is the intended source for missing points history.

This separate, manual action imports missing business records, media, staff accounts, roles, rewards, redemptions and ledger entries in one transaction. New accounts are disabled. Review each role, reset the password, and activate the account in Staff. Existing accounts retain their access. Matching records are preserved. An identity conflict, inconsistent balance or partially overlapping ledger blocks the import. Resolve the discrepancy before trying again. Reopening a completed import retrieves its receipt.

## Migration tooling custody (SEC-011)

The legacy load/full-sync tooling works with credential material. Custody rules:

- `harvest-lake/` (the working lake) and any backup SQL dump are **never
  committed** (gitignored) and must stay access-restricted: lake directory
  `0700`, files `0600`. Backup dumps containing password hashes and student
  phones must be encrypted at rest or deleted after cutover — never left
  world-readable in a synced folder.
- `staff-temp-passwords.txt` files (0600, in the lake's derived folder) are
  the one-time handover channel for load-created accounts, which are forced
  to change password at first sign-in. **Delete each file (shred/rm) as soon
  as its passwords have been handed to their owners**; never copy them into
  tickets, email, or chat. Full-sync rebuilds delete their copy automatically
  when the job fails and reports its path on success — delete it then too.
- Tool binaries and logs (`mig10api*`, `*.log`) are gitignored; keep it that
  way (`git check-ignore` proves it). `.env` stays 0600 and uncommitted.

Security documentation set: [cryptographic inventory](docs/security/crypto-inventory.md) /
[data classification](docs/security/data-classification.md) /
[logging inventory](docs/security/logging-inventory.md) — keys and rotation,
PII tiers and handling, and what is logged where. Re-audit posture and
remaining deployment verifications live in `security-audit/reaudit-2026-12-13/`.

## Supply chain

The Go toolchain is pinned in `go.mod` to a patched release; `govulncheck
./...` and `cd web && npm audit` must both report zero vulnerabilities
before a release. Remediation time frames (risk-based, V15.1.1): critical
called vulnerabilities and compromised-secret rotations within **7 days**
of disclosure; high within **30 days**; moderate within **90 days** (or the
next release, whichever is sooner); toolchain patch releases are taken at
the next release window and immediately when a called critical lands in
the standard library. The SBOM is regenerated per release so the inventory
and the deployed artifact never drift. Regenerate the release SBOMs with one command:

```sh
./scripts/sbom.sh   # writes sbom/go.cdx.json and sbom/web.cdx.json
```

## The shape

```
cmd/api        the one binary: HTTP, SSE, embedded app
cmd/migrate    up, down, version. Run in the release step, never on boot
cmd/seed       a staff account and a demo term, idempotent
cmd/reconcile  report, and with -fix rebuild, balances that disagree with the ledger
internal/domain     entities and the points rules. Imports nothing of ours
internal/store      the SQL, over pgx
internal/service    use cases
internal/httpapi    routing, middleware, problem+json
internal/realtime   the SSE hub
internal/qr         token issue and verify, SVG render
db/migrations       numbered up and down pairs, embedded
web                 React, TypeScript, Vite, Tailwind v4, Radix, TanStack Query
webui               the built app, embedded
docs                design and architecture
```

Two rules hold this together. `domain` imports nothing of ours, which is what makes
the points rules testable without a database. No component reads a colour or a
size that is not in `web/src/styles/theme.css`, which is
`docs/design/tokens.css` in Tailwind's language.

## The decisions worth knowing

1. **This system owns the data.** The Warwick documents are the requirements
   specification, not an integration target. That is why a staff member may add a
   check-in with a note, which the Warwick admin never allowed.
2. **The ledger is append-only.** Corrections are new signed rows. A trigger
   refuses `UPDATE` and `DELETE`, and a reconciliation query must return zero rows.
3. **A campaign is a rule, not a screen.** It appears only as a property of a
   class, because that is the only true model: attendance rules are per class.
4. **SSE, not WebSocket.** The room is server to client only, and EventSource
   reconnects itself and honours `Last-Event-ID`. The live hub and the login
   throttles are in-process state: run **one replica** per deployment (a
   second replica needs an external fan-out/rate-limit store). A reconnect
   that cannot be replayed receives a `resync` event and refetches instead
   of missing events silently.
5. **The QR is rendered server-side.** It is the product, so its rendering must be
   deterministic: pure black on pure white, four module quiet zone, no rounding.
6. **Rollback preserves data.** Migrations run in the release step, never on
   boot. Downgrading past 0011 deliberately leaves `media_assets`,
   `adjustment_presets` and wider-kind import batches in place (the previous
   binary ignores them) — only role presets revert. No migration, up or down,
   ever touches ledger rows.
