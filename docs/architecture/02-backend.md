# 02 Backend

Go 1.26, chi v5, pgx v5, hand-written SQL (no sqlc), golang-migrate. Read [README.md](README.md) first.

## 1. Package layout and the import rule

```
cmd/api/        main: config, pool, router, shutdown
cmd/migrate/    up, down, status
cmd/seed/       Warwick export import
cmd/harvest/    legacy-site lake harvester (migration tooling, not runtime)
cmd/load/       lake -> target loader CLI shell (insert program in internal/store/migrationload.go)

internal/config/     env -> Config, validated
internal/domain/     entities and rules. imports: stdlib only
internal/store/      pgx repositories, hand-written SQL (shared column lists in columns.go)
internal/service/    use cases (auth lives here: service/auth.go). imports: domain, store
internal/httpapi/    router, handlers, DTOs, middleware. imports: service, domain (never store)
internal/realtime/   SSE hub
internal/qr/         token issue/verify, SVG render
internal/errs/       typed errors
internal/xlsx/       spreadsheet read/write for imports/exports
```

Migration & Sync (doc 09) follows the same split: `store/migration.go` +
`store/migrationdiff.go` (bundle export queries, `mig2` staging, diff
classification, per-entity upsert apply, `sync_jobs`/`sync_state`),
`service/migration.go` + `migration_bundle.go` (zip contract, stage/apply
orchestration) and `service/legacysync.go` + `legacysync_transform.go`
(legacy HTTP client, lake harvest, Go port of `scripts/transform.py`),
plus doc 10's fast harvest (`legacysync_cache.go` shared cache lake,
`legacysync_media.go` parallel media) and the full-sync rebuild worker
(`legacysync_fullsync.go`, fresh target DB, load core shared with `cmd/load`),
`httpapi/admin_migration.go` + `wire_migration.go` (PermAdministrator
routes under `/migration/*`). The loader core (`store/migrationload.go`) is
shared by `cmd/load` and the bundle paths so the insert rules cannot drift.

The rule, enforced in review: `domain` imports nothing of ours, `service` never
imports `httpapi`, `store` never imports `service`, and `httpapi` never runs
SQL or holds a `store.Querier` — a handler that needs a rule calls a service
method; a service that needs a query calls a store method. The one exception
in the tree today is narrow value references: four `httpapi` files name
`store.LoginSessionRow`, the `store.Session*` kind constants, `store.HashToken`
and `store.WithImportOperation` (plus the `store.ImportOperation` context key
the importer reads). They are data and one context key, not queries; moving
them behind `service` types is a cleanup, listed in the review follow-ups. Two
seams keep the HTTP layer off the store concretely: the health check pings
through a `dbPinger` interface defined in `httpapi` (main wires the store in),
and `Auth.Authenticate` returns the stored session id so session middleware
never hashes a cookie value itself.

File-size convention: one aggregate per file. Catalogue writes and staff/role administration are separate files at every layer (`admin.go` vs `admin_staff.go` in store, service and httpapi); wire DTOs and handlers split by area (`wire_courses.go`, `handlers_room.go`, ...). Split a file when it passes roughly 600 lines or gains a second aggregate.

Why bother at this size: the points ledger is the part of the system that must be correct, and it must be testable without a database, a request or a socket. `domain` being pure is what makes that possible.

## 2. Config

Parsed once at boot from the environment, validated, then immutable. A missing or malformed value fails the process in one second with a message naming the variable. The live struct is `internal/config/config.go`; the fields grew beyond this original sketch (check-in origin, session TTLs, Bangkok location, pool size, legacy sync credentials, harvest tuning, media scanner, full-sync target):

```go
type Config struct {
    Env             string        // dev | staging | prod
    Addr            string        // :8080
    DatabaseURL     string        // required
    QRSecret        []byte        // required outside dev (generated in dev)
    CheckInOrigin   string        // CHECKIN_PUBLIC_ORIGIN
    QRTTL           time.Duration // default 60s, ceiling 120s
    QRRotations     int           // default 5, the Warwick cycle
    TrustProxy      bool
    StaticDir       string        // empty in release builds (embedded)
    ShutdownGrace   time.Duration // 15s
    SessionIdleTTL  time.Duration // 12h
    SessionMaxTTL   time.Duration // 7d
    BangkokLocation *time.Location
    // ... legacy sync, harvest, media scan, full-sync target
}
```

Secrets are required, never defaulted. A default session key is a security bug that ships.

## 3. The HTTP layer

### Middleware chain

```
chi.NewRouter()
  middleware.RequestID
  middleware.RealIP              (only when TRUST_PROXY is set)
  middleware.Recoverer           (logs panic + stack, returns 500 problem)
  middleware.Timeout(30s)        (SSE routes excluded, they are long-lived)
  requestLogger                  (slog, method, route, status, duration, request id)
  middleware.Compress(5)
  ├── /healthz, /readyz          (no auth)
  ├── /api/v1/auth/*             (login is rate limited, everything else is not)
  ├── /api/v1/checkin/{token}    (public: the student surface)
  ├── /api/v1/sessions/{id}/stream  (auth, SSE, no timeout)
  └── /api/v1/*                  (session auth -> CSRF on mutations -> handler)
```

Order matters and is deliberate: recoverer before the logger so a panic is still logged with a request id, timeout after the logger so a timeout is recorded as a timeout and not as a hang.

### Errors

One error type, one wire format. `RFC 9457` problem details, plus a stable machine code so the client can branch without parsing prose.

```go
type Problem struct {
    Type     string            `json:"type"`     // "https://checkin.local/errors/limit-reached"
    Title    string            `json:"title"`    // "Limit reached"
    Status   int               `json:"status"`
    Code     string            `json:"code"`     // "LIMIT_REACHED"
    Detail   string            `json:"detail"`   // safe for a user to read
    Instance string            `json:"instance"` // request id
    Fields   map[string]string `json:"fields,omitempty"`
}
```

Rules:

- `Detail` is written for a person and is the string the UI shows inline. The design forbids a generic "something went wrong", so the backend must supply specific, safe copy.
- Internal errors are logged in full and returned as `INTERNAL` with a request id. A Postgres error, a stack trace or a Warwick stack trace never reaches the client.
- Validation failures return `VALIDATION` with `Fields`, which the form maps to per-field errors.

### Handlers

A handler does four things and nothing else: decode, validate, call one service method, encode. No business rule in a handler, ever.

```go
func (h *Room) AwardPoints(w http.ResponseWriter, r *http.Request) {
    sessionID, err := pathInt(r, "sessionID")
    if err != nil { respond.Problem(w, r, errs.InvalidPath(err)); return }

    var in AwardRequest
    if err := decode.Strict(r, &in); err != nil { respond.Problem(w, r, errs.InvalidBody(err)); return }

    out, err := h.svc.Award(r.Context(), sessionID, in.StudentID, in.Points, actor(r))
    if err != nil { respond.Problem(w, r, err); return }

    respond.JSON(w, http.StatusCreated, out)
}
```

`decode.Strict` disallows unknown fields and enforces a 1 MB body cap. A client sending a field we do not know about is a client built against a different contract, and silently ignoring it is how data loss happens.

## 4. Services

One per use-case cluster, constructed in the wiring code in `cmd/api` (or by
the owning constructor), never package-level singletons. Services return
domain types or typed `errs` errors, and a handler never touches the store.

### The ledger write module is the part that must be right

`internal/service/ledger.go` is the only writer of `points_ledger` rows and
cached balances. The six writers that used to re-enact lock-then-append
(class award, scan award, campaign award, correction, adjustment, redeem
spend, cancel refund) are now seven methods on one module — `AwardClass`,
`AwardScan`, `AwardCampaign`, `Correct`, `Adjust`, `Spend`, `Refund` — over
one private sequence, all inside one transaction per call:

1. **Resolve inside the transaction.** Callers pass intent only (a session
   id, a student, an amount where the amount is theirs to name).
   `CourseSessionsForAward` returns the session's course and attendance
   campaign in one query, re-read under the transaction, so no caller can
   pass the wrong pair — or a stale pre-transaction struct.
2. **Take a row lock on the balance** (`LockBalance`,
   `SELECT ... FOR UPDATE`). Every decision read after this point — counts,
   the already-corrected probe, the balance an adjustment or spend is judged
   against — happens under the lock. Balances are materialised, not summed
   on read.
3. **Judge with the pure domain rules** (`domain.EvaluateAward`,
   `EvaluateCampaignAward`, untouched) and append one signed row. Amounts a
   caller must not name (scan, campaign, spend, correction) are derived
   inside; a correction carries `corrects_entry_id`, and at most one
   correction per entry is enforced by probing under the lock.
4. **Move the balance and audit in the same transaction.** The audit row is
   written with `note(ctx, tx, ...)` before commit, so a failed audit fails
   the act and rolls everything back; a retry after failure is safe because
   nothing committed. Adjustment and staff redeem gained audit rows this
   way; student redeem/cancel no longer log-and-stand after committing.
5. **Publish after commit, through a typed seam.** `AwardClass` publishes a
   typed `CheckinEvent` via the `EventPublisher` port (the realtime Hub in
   production, a recorder in tests). The scan award publishes nothing — its
   event belongs to the check-in — and a scan refusal is a named outcome
   (`ScanResult.Outcome`: awarded, skipped, refused with the domain code,
   failed), never a silent nil: the check-in stands, the teacher can award
   by hand.

Redemption companions (creating the redemption row on spend, flipping its
status on refund) are written inside the module's transaction, so a spend
without its redemption cannot exist. Deliver/reject change no ledger row and
stay in `Rewards`; reject now flips status and audits in one transaction
too, where it previously audited on the pool before the write landed.

Race tests for every writer run real Postgres goroutines through this
interface (`ledger_test.go`, alongside `award_race_test.go`): concurrent
awards under a cap let exactly cap-many through, concurrent corrections
reverse exactly once, concurrent adjustments never take a balance below
zero, and concurrent spends/refunds leave exactly one redemption and no
negative balance. The store has one adapter (pgx) by design — those races
are Postgres semantics, and a fake would hide exactly what must be proven.

### Undo is a correction, not a delete

The 4 second undo in the room calls `POST /api/v1/awards/{id}/correct` with a `reason`. The server reads the original entry and writes its negation in full — there is no caller-named amount, so a stale client cannot ask for a partial reversal. It writes a second ledger row pointing at the first. The UI shows the pair linked by a rail, per the design. There is no `DELETE` on the ledger and the database refuses one.

### Check-in

```go
func (s *Attendance) CheckIn(ctx context.Context, token string, actor Actor) (CheckInResult, error)
```

1. Verify the token: HMAC over `{sessionID, rotationIndex, issuedAt}` with `QRSecret`, and a `ttl` check. A token is valid for its TTL plus a 10 second grace, so a scan that started just before the rotation still lands.
2. `INSERT INTO checkins (...) ON CONFLICT (session_id, student_id) DO NOTHING RETURNING id`. A duplicate scan is not an error; it returns `already: true` and the UI stays silent, which is what the design asks for.
3. Publish `checkin` on the session channel.
4. Return the roster row plus the student's new state, so the client can patch the cache without a refetch.

The conflict clause is the whole idempotency story for check-in: two taps, two devices or two events all converge on one row, and the database is what guarantees it.

## 5. Realtime: the SSE hub

```go
type Hub struct {
    mu      sync.RWMutex
    rooms   map[int64]*room // each room: last 256 events, subscribers, next id
    retired map[int64]int64 // tombstones for evicted rooms (forces resync)
}
```

- One goroutine per subscriber, writing to its own channel. A slow client is dropped after 256 buffered events rather than blocking the publisher. A teacher on a bad wifi must not stall a room.
- `Last-Event-ID` on reconnect replays from the ring buffer. Ids are monotonic per session, assigned under the room lock. A reconnect whose id cannot be honoured (restart, evicted room, ring gap) receives a synthetic `resync` event and the client refetches.
- A `: keepalive` comment every 20 seconds keeps proxies from closing an idle stream.
- `Publish` is called after the transaction commits, never inside it.
- On shutdown, the hub closes every subscriber so `EventSource` reconnects against the new instance.

Why SSE and not WebSocket: the traffic is server to client only, `EventSource` reconnects itself with `Last-Event-ID`, it needs no handshake protocol, no ping/pong frame, no separate auth path, and it works over HTTP/2 multiplexed with the REST calls. A WebSocket would add a second transport and a second failure mode to carry one event type.

## 6. Auth

- **Passwords:** argon2id, `m=64MiB, t=3, p=4`, per-user salt, stored as a PHC string. Verify with `crypto/subtle`.
- **Sessions:** a 32 byte random id in a cookie `sid`, `HttpOnly`, `Secure` in non-dev, `SameSite=Lax`, `Path=/`, 12 hour idle timeout with a 7 day absolute cap. Server-side table, so sign-out and revocation are real.
- **CSRF:** double submit. A `csrf` cookie readable by JS, echoed in `X-CSRF-Token` on every mutation, compared with `subtle.ConstantTimeCompare`. `SameSite=Lax` already blocks most of this; the token closes the rest and costs ten lines.
- **Throttle:** per-IP and per-account token buckets on `POST /auth/login`. `golang.org/x/time/rate` in memory is enough for one instance; the design's `ErrAuthConflict` concern disappears because we no longer share a Warwick session pool.
- **Multiple sessions allowed.** A teacher on a classroom desktop and a coordinator on a laptop are different people with different accounts. Nothing in our system needs Warwick's single-session rule.
- **Student surface:** `/checkin/:token` is public. The token is the capability, short-lived and single-purpose. It identifies a session, never a student; the student is identified by an opaque random student session cookie (hashed at rest) issued after they prove their W-code (or number + phone for a full login). A scan capability is fixed at 30 minutes; a login slides on use (30 days idle, 365 days absolute, at most five devices). A token that leaks grants one check-in attempt in the token's TTL plus 10s grace window, which is an acceptable blast radius.

## 7. QR

```go
type Token struct {
    SessionID  int64
    Generation int64 // qr cycle generation (migration 0016)
    Rotation   int16
    IssuedAt   time.Time
}

func (g *Generator) IssueWithGeneration(sessionID, generation int64, rotation int16, now time.Time) string
func (g *Generator) Verify(encoded string, now time.Time) (Token, error)
```

- HMAC-SHA256 over a canonical byte layout, truncated to 16 bytes, base64url. Short enough to be a URL, long enough that guessing is not a strategy.
- The rotation index and the cycle generation are inside the token: the server knows which rotation a scan belongs to, rejects a token from a rotation superseded by more than one step (current-or-previous is the accepted window, SEC-009), and refuses a token from a previous cycle even when its rotation is current again. The database records issued rotations in `qr_rotations` and the cycle generation on `attendance_sessions`.
- `qr.RenderSVG(content string, size int) (string, error)` uses `skip2/go-qrcode` at error correction level M and writes SVG with `shape-rendering="crispEdges"` and a pure black on pure white fill. No rounded corners, no logo, no gradient: the design forbids all three and the scanner agrees.
- The SVG is generated per request (deterministic, no cache).

## 8. Idempotency

There is no global `Idempotency-Key` middleware. Retry safety is built into each mutation that needs it:

- **Check-in** (scan or login) is idempotent by the `checkins (session_id, student_id)` unique constraint: a duplicate scan is `already: true`, not a second row, and the scan award runs in the same transaction as the check-in insert.
- **Awards** take the balance row lock, judge the limits under it, and write one signed ledger row. A second deliberate tap is a second award, visible in the ledger and reversible by a correction; the award sheet holds its pending state while a request is in flight.
- **Bulk actions** carry a client-generated `operation_id` and a receipt table (`adjustment_operations`, `delivery_operations`, `import_batches.operation_id`, `campaign_import_receipts`). Retrying with the same id resumes only uncommitted targets; reusing the id with a different payload is a `409 CONFLICT`.
- **Bulk deliver** re-reads its per-row receipts so a retry reports committed rows as delivered without handing them over again.

## 9. Observability

- `slog` with a JSON handler in staging and prod, text in dev. Request lines carry method, route pattern, status, duration, `request_id` and `actor` id; 5xx lines include the cause.
- A `/readyz` that pings the database. Not a liveness check: a slow database should pull a pod out of rotation, not restart it.
- A background maintenance ticker in `cmd/api` purges expired staff sessions, expired student sessions and unreferenced media uploads.
- No metrics endpoint and no tracing yet. The system has two hops. Add OpenTelemetry when there is a third.

## 10. Shutdown

`SIGTERM` triggers, in order: stop accepting new connections, close every SSE subscriber so clients reconnect elsewhere, wait for in-flight requests up to 15 seconds, close the pgx pool, exit 0. A room that is open when the process stops is not lost: the QR token lives in the database and the client reconnects.

## 11. Testing

| Level | What | How |
|---|---|---|
| Domain | Points rules, QR token verification, rotation windows | Pure unit tests, no database |
| Store | Queries and constraints, against real Postgres | Local `TEST_DATABASE_URL` (migrated to head), shared database, fixtures with unique ids; no testcontainers |
| Service | Award, undo, check-in, redemption | Real store against a test database, fake notifier |
| Handler | Status codes, problem details, validation, the wire shape | `httptest`, and a contract test over `wire.go` |
| Wire | Every key the client reads exists on the payload it reads it from | Reflection over `wire.go`, against `web/src/shared/api/types.ts` |
| Concurrency | Two simultaneous awards for one student | Two goroutines, real database, assert exactly one succeeds |
| Load | 40 concurrent SSE subscribers, 500 check-ins | `k6` script, run manually before a term starts |

The concurrency test is not optional. The `Limit` rule is the documented correctness trap in the Warwick system, and the only way to know the row lock works is to race it. Because the test database is shared and the ledger is append-only, tests that query global state must scope their assertions to the rows they created.

## 12. What we deliberately do not do

- No ORM and no query generator (no sqlc): the SQL is written out.
- No GraphQL, no gRPC, no OpenAPI-first codegen. Hand-written DTOs over the route tables in `routes.go`.
- No queue, no Redis, no cron beyond one `pg_cron`-free scheduled command run by the platform.
- No WebSocket. See section 5.
- No reflection-based validation framework. Explicit checks in the service, with typed error codes.
- No global state, no `init()` side effects, no package-level database handle.
- No migration on boot.
