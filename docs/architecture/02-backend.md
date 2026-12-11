# 02 Backend

Go 1.26, chi v5, pgx v5, sqlc, golang-migrate. Read [README.md](README.md) first.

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

The rule, enforced in review and by a `go vet`-adjacent dependency check in CI: `domain` imports nothing of ours, `service` never imports `httpapi`, `store` never imports `service`, and `httpapi` never imports `store`. A handler that needs a rule calls a service method; a service that needs a query calls a store method; neither reaches past the other. Two seams keep the HTTP layer off the store concretely: the health check pings through a `dbPinger` interface defined in `httpapi` (main wires the store in), and `Auth.Authenticate` returns the stored session id so session middleware never hashes a cookie value itself.

File-size convention: one aggregate per file. Catalogue writes and staff/role administration are separate files at every layer (`admin.go` vs `admin_staff.go` in store, service and httpapi); wire DTOs and handlers split by area (`wire_courses.go`, `handlers_room.go`, ...). Split a file when it passes roughly 600 lines or gains a second aggregate.

Why bother at this size: the points ledger is the part of the system that must be correct, and it must be testable without a database, a request or a socket. `domain` being pure is what makes that possible.

## 2. Config

Parsed once at boot from the environment, validated, then immutable. A missing or malformed value fails the process in one second with a message naming the variable.

```go
type Config struct {
    Addr            string        // :8080
    DatabaseURL     string        // required
    QRSecret        []byte        // 32 bytes, required
    QRTTL           time.Duration // default 45s
    QRRotations     int           // default 5, the Warwick cycle
    Env             string        // dev | staging | prod
    StaticDir       string        // empty in release builds (embedded)
    ShutdownGrace   time.Duration // 15s
    SeedDemo        bool          // dev only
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

The 4 second undo in the room calls `POST /api/v1/awards/{id}/correct` with `points: -N`. It writes a second ledger row pointing at the first. The UI shows the pair linked by a rail, per the design. There is no `DELETE` on the ledger and the database refuses one.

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
    mu     sync.RWMutex
    rooms  map[int64]map[*subscriber]struct{}
    buffer map[int64]*ring.Buffer[Event] // last 64 events per session
}
```

- One goroutine per subscriber, writing to its own channel. A slow client is dropped after 32 buffered events rather than blocking the publisher. A teacher on a bad wifi must not stall a room.
- `Last-Event-ID` on reconnect replays from the ring buffer. Ids are monotonic per session, assigned under the room lock.
- A `ping` comment every 20 seconds keeps proxies from closing an idle stream.
- `Publish` is called after the transaction commits, never inside it.
- On shutdown, the hub closes every subscriber so `EventSource` reconnects against the new instance.

Why SSE and not WebSocket: the traffic is server to client only, `EventSource` reconnects itself with `Last-Event-ID`, it needs no handshake protocol, no ping/pong frame, no separate auth path, and it works over HTTP/2 multiplexed with the REST calls. A WebSocket would add a second transport and a second failure mode to carry one event type.

## 6. Auth

- **Passwords:** argon2id, `m=64MiB, t=3, p=4`, per-user salt, stored as a PHC string. Verify with `crypto/subtle`.
- **Sessions:** a 32 byte random id in a cookie `sid`, `HttpOnly`, `Secure` in non-dev, `SameSite=Lax`, `Path=/`, 12 hour idle timeout with a 7 day absolute cap. Server-side table, so sign-out and revocation are real.
- **CSRF:** double submit. A `csrf` cookie readable by JS, echoed in `X-CSRF-Token` on every mutation, compared with `subtle.ConstantTimeCompare`. `SameSite=Lax` already blocks most of this; the token closes the rest and costs ten lines.
- **Throttle:** per-IP and per-account token buckets on `POST /auth/login`. `golang.org/x/time/rate` in memory is enough for one instance; the design's `ErrAuthConflict` concern disappears because we no longer share a Warwick session pool.
- **Multiple sessions allowed.** A teacher on a classroom desktop and a coordinator on a laptop are different people with different accounts. Nothing in our system needs Warwick's single-session rule.
- **Student surface:** `/checkin/:token` is public. The token is the capability, short-lived and single-purpose. It identifies a session, never a student; the student is identified by a signed short-lived student session cookie issued after they confirm their W-code. A token that leaks grants one check-in attempt in a 55 second window, which is an acceptable blast radius.

## 7. QR

```go
type Token struct {
    SessionID int64
    Rotation  int
    IssuedAt  time.Time
}

func (g *Generator) Issue(sessionID int64, rotation int, now time.Time) (Token, string) // token, encoded
func (g *Generator) Verify(encoded string, now time.Time) (Token, error)
```

- HMAC-SHA256 over a canonical byte layout, truncated to 16 bytes, base64url. Short enough to be a URL, long enough that guessing is not a strategy.
- The rotation index is inside the token, so the server knows which rotation a scan belongs to and can reject a token from a rotation that has been superseded by more than one step.
- `qr.RenderSVG(content string, size int) ([]byte, error)` uses `boombuler/barcode/qr` at error correction level M, with a 4 module quiet zone, and writes SVG with `shape-rendering="crispEdges"` and a pure black on pure white fill. No rounded corners, no logo, no gradient: the design forbids all three and the scanner agrees.
- The SVG is generated per request and cached for the rotation's TTL, keyed by `(sessionID, rotation)`. It is deterministic, so the cache is safe.

## 8. Idempotency

Mutations accept an optional `Idempotency-Key` header. Middleware stores `(key, actor, body_hash) -> (status, headers, body)` for 24 hours and replays a stored response on a repeat. A key reused with a different body is a `409 IDEMPOTENCY_MISMATCH`.

This exists because the classroom case is real: a teacher taps Award, the network stalls, they tap again. Without it, the second tap either double-awards or fails confusingly. With it, the second tap is free.

## 9. Observability

- `slog` with a JSON handler in staging and prod, text in dev. Every line carries `request_id`, `route`, `actor_id`.
- Prometheus on `/metrics`, private. Four metrics that matter: `http_request_duration_seconds` by route, `sse_subscribers` by session, `points_award_total` by result, `qr_verify_failures_total` by reason.
- A `/readyz` that runs `SELECT 1` with a 500ms timeout. Not a liveness check: a slow database should pull a pod out of rotation, not restart it.
- No tracing yet. The system has two hops. Add OpenTelemetry when there is a third.

## 10. Shutdown

`SIGTERM` triggers, in order: stop accepting new connections, close every SSE subscriber so clients reconnect elsewhere, wait for in-flight requests up to 15 seconds, close the pgx pool, exit 0. A room that is open when the process stops is not lost: the QR token lives in the database and the client reconnects.

## 11. Testing

| Level | What | How |
|---|---|---|
| Domain | Points rules, QR token verification, rotation windows | Pure unit tests, no database |
| Store | Every query, against real Postgres | `testcontainers` or a local `TEST_DATABASE_URL`, migrations applied per run, each test in a rolled-back transaction |
| Service | Award, undo, check-in, redemption | Real store against a test database, fake notifier |
| Handler | Status codes, problem details, validation, the wire shape | `httptest`, and a contract test over `wire.go` |
| Wire | Every key the client reads exists on the payload it reads it from | Reflection over `wire.go`, against `web/src/shared/api/types.ts` |
| Concurrency | Two simultaneous awards for one student | Two goroutines, real database, assert exactly one succeeds |
| Load | 40 concurrent SSE subscribers, 500 check-ins | `k6` script, run manually before a term starts |

The concurrency test is not optional. The `Limit` rule is the documented correctness trap in the Warwick system, and the only way to know the row lock works is to race it.

## 12. What we deliberately do not do

- No ORM, no query builder beyond sqlc.
- No GraphQL, no gRPC, no OpenAPI-first codegen. Twenty endpoints with hand-written DTOs is smaller than the generator config.
- No queue, no Redis, no cron beyond one `pg_cron`-free scheduled command run by the platform.
- No WebSocket. See section 5.
- No reflection-based validation framework. Explicit checks in the service, with typed error codes.
- No global state, no `init()` side effects, no package-level database handle.
- No migration on boot.
