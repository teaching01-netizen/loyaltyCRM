# 02 Backend

Go 1.26, chi v5, pgx v5, sqlc, golang-migrate. Read [README.md](README.md) first.

## 1. Package layout and the import rule

```
cmd/api/        main: config, pool, router, shutdown
cmd/migrate/    up, down, status
cmd/seed/       Warwick export import

internal/config/     env -> Config, validated
internal/domain/     entities and rules. imports: stdlib only
internal/store/      pgx repositories over sqlc queries
internal/service/    use cases. imports: domain, store
internal/httpapi/    router, handlers, DTOs, middleware
internal/realtime/   SSE hub
internal/auth/       argon2id, sessions, CSRF, throttle
internal/qr/         token issue/verify, SVG render
```

The rule, enforced in review and by a `go vet`-adjacent dependency check in CI: `domain` imports nothing of ours, `service` never imports `httpapi`, `store` never imports `service`. A handler that needs a rule calls a service method; a service that needs a query calls a store method; neither reaches past the other.

Why bother at this size: the points ledger is the part of the system that must be correct, and it must be testable without a database, a request or a socket. `domain` being pure is what makes that possible.

## 2. Config

Parsed once at boot from the environment, validated, then immutable. A missing or malformed value fails the process in one second with a message naming the variable.

```go
type Config struct {
    Addr            string        // :8080
    DatabaseURL     string        // required
    SessionKey      []byte        // 32 bytes, required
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

One per use-case cluster. Each takes a `context`, a store interface, and returns domain types or typed errors.

```go
type Points struct {
    store    PointsStore   // interface, implemented by store.Points
    clock    Clock
    notifier Notifier      // SSE hub, interface so tests can use a fake
}
```

Constructed in `main`, never a package-level singleton, never a global. The notifier is an interface with one method, which is what makes an award testable without a socket.

### The points service is the part that must be right

Five rules, in this order, all inside one transaction:

1. **Resolve the session to its campaign.** A session row has `course_id` and `campaign_id` (the attendance campaign, Warwick's `dCampaingID`). The award is keyed to the campaign, not the session row. `store.SessionForAward` returns both in one query so a caller cannot pass the wrong one.
2. **Take a row lock on the balance.** `SELECT ... FROM point_balances WHERE student_id = $1 FOR UPDATE`. Balances are materialised, not summed on read.
3. **Check the limit inside the lock.** The limit is per recipient per campaign (`campaigns.limit_per_student`) and optionally per class (`courses.limit_participation_points`). Both checks read committed state under the lock, so two teachers awarding the same student simultaneously cannot both succeed.
4. **Append, never update.** One `INSERT` into `points_ledger` with a signed `points` value and an `origin` of `class`, `campaign` or `adjustment`. A correction is a new row with `corrects_entry_id` set. The ledger is append-only; the database enforces it (see [03-database.md](03-database.md)).
5. **Update the balance in the same transaction**, with `UPDATE ... SET balance = balance + $1`. Then commit, then publish the SSE event. Publishing inside the transaction would emit an event for a write that might roll back.

```go
func (s *Points) Award(ctx context.Context, sessionID int64, studentID uuid.UUID, pts int32, actor Actor) (Award, error) {
    if pts <= 0 || pts > 1000 {
        return Award{}, errs.Invalid("POINTS_OUT_OF_RANGE", "Points must be between 1 and 1000.")
    }
    return s.store.InTx(ctx, func(tx pgx.Tx) (Award, error) {
        s2, err := s.store.SessionForAward(ctx, tx, sessionID)   // course_id + campaign_id
        if err != nil { return Award{}, err }
        if err := s.store.LockBalance(ctx, tx, studentID); err != nil { return Award{}, err }
        if err := s.store.AssertAwardAllowed(ctx, tx, s2, studentID, pts); err != nil { return Award{}, err }
        a, err := s.store.AppendLedger(ctx, tx, LedgerEntry{ /* origin: class, points: +pts */ })
        if err != nil { return Award{}, err }
        if err := s.store.AddToBalance(ctx, tx, studentID, pts); err != nil { return Award{}, err }
        return a, nil
    })
}
```

`AssertAwardAllowed` returns a typed `LIMIT_REACHED` or `ALREADY_AWARDED`, and those two codes are what the UI shows inline in the row. The service does not format user copy; it returns a code and a safe sentence.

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
