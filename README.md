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
| Student check-in by QR link | Working. No login: the token is the capability, the scan is idempotent |
| Student sign-in with number and phone, then their own home | Working. `POST /student/login`, `/student` lists live classes with a check-in, no code needed |
| Student surface: rewards, redeem, cancel, my bag | Working. A short student session, points spent and refunded by correction |
| Student arrival, prototyped and promoted | Working. Thai only, the number carries it, the next reward says how many classes away, and a reload restores it |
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

# 2. A staff account and a demo term
./scripts/go.sh run ./cmd/seed
#    admin@warwick.test / warwick-dev-password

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
