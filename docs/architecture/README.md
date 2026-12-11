# Architecture

How the design in `docs/design/` becomes a running system. Frontend React + TypeScript, backend Go, database PostgreSQL.

Read [01-frontend.md](01-frontend.md), [02-backend.md](02-backend.md), [03-database.md](03-database.md), [04-api.md](04-api.md), and [08-legacy-data-migration-plan.md](08-legacy-data-migration-plan.md) for how the legacy Warwick data was migrated (executed 2026-12-11), and [09-staff-migration-sync-page.md](09-staff-migration-sync-page.md) for the staff Migration & Sync page (implemented), and [10-fast-harvest-optimization-plan.md](10-fast-harvest-optimization-plan.md) for making legacy harvest fast.

## The one decision everything hangs on

**We are rebuilding the Warwick system here. This system owns the data.**

The three Warwick documents stop being an integration target and become the requirements specification: feature inventory, business rules, field names, and the traps. [05-rebuild-parity.md](05-rebuild-parity.md) maps every Warwick surface to its replacement and its phase.

What that changed in the design docs, all now updated:

| Design doc said | Now |
|---|---|
| "The product cannot fabricate a Warwick check-in" | It can. A staff member may add a check-in with a required note and their name on the row, because we are the record. |
| "Warwick owns identity, LINE owns the student" | We own student identity. `/checkin/:token` is ours, and the QR token is the capability, so no login is needed to check in. |
| "Read-only plus a sign-in prompt on auth conflict" | Single-session enforcement was Warwick's constraint. We allow multiple sessions per account and offer a session list to revoke. |
| "Do not invent a timestamp" | `checked_in_at` is real. It is shown in the absence view and the export, not in the room. |

The one-way legacy migration is built and executed: `cmd/harvest` + `scripts/harvest_details.py` + `scripts/harvest_media.py` harvest the old site into a raw lake, `scripts/transform.py` translates it (quarantine for anything ambiguous), and `cmd/load` loads it transactionally — see [08](08-legacy-data-migration-plan.md). `cmd/seed` remains the demo-data adapter; nothing in the runtime knows where seed data came from.

## Stack, and why each piece

| Layer | Choice | Why this and not the alternative |
|---|---|---|
| Build | Vite | No SSR. This is an authenticated operations tool behind a login, so SEO and first-paint-on-cold-cache are not goals. Vite gives the fastest loop and a static bundle the Go binary can serve. |
| Routing | React Router 7, **data mode** (`createBrowserRouter`) | Framework mode brings its own server, its own loaders and its own cache, which would duplicate TanStack Query and fight the Go backend for the origin. Data mode gives nested routes, `useNavigation`, and error boundaries without a second data layer. |
| Server state | TanStack Query v5 | The whole app is server state with a live socket feeding it. Query's cache is the natural place for SSE events to land, and its optimistic mutations are exactly the award-with-undo flow. |
| Client state | Almost none | No Zustand, no Redux. The only client state is which disclosure is open and which rows are selected. `useState` and the URL. |
| Styling | Tailwind v4, CSS-first `@theme` | The design is already a token layer in `docs/design/tokens.css`. Tailwind v4's `@theme` consumes exactly that shape, so there is one source of truth and no `tailwind.config.js`. |
| Primitives | Radix UI, unstyled | Focus management, dismissal, typeahead, `aria` wiring and collision-aware positioning are the parts of a component library that are genuinely hard. Radix Themes would impose its own colours and radii, which the design forbids. |
| Motion | Motion (`motion/react`) for sheets and the scan landing; CSS for the rest | The design requires springs and interruptibility. A sheet the teacher can catch mid-flight needs a real spring, not a CSS transition. Everything else is a 140ms colour change that CSS does better and cheaper. |
| Backend | Go 1.26, chi v5, pgx v5 | Same as your `check in auto` project. chi because the middleware chain is explicit and the router is `net/http`. pgx because we want `COPY`, `LISTEN/NOTIFY` and typed scanning, not `database/sql`. |
| Queries | sqlc | Generated typed Go from SQL. No ORM. The roster query and the ledger query are the product; they should be SQL you can read and `EXPLAIN`. |
| Migrations | golang-migrate, embedded | Same as your prior project. Run as an explicit deploy step, never on boot. |
| Realtime | **SSE**, not WebSocket | The roster needs server to client only. Every client to server action is a REST mutation with a response. SSE is one-way, reconnects itself, survives proxies, works over HTTP/2, and needs no protocol upgrade, no ping/pong, no separate auth path. A WebSocket here would be a second transport earning nothing. |
| Auth | Server session cookie, `HttpOnly; Secure; SameSite=Lax`, plus a CSRF token | Single origin, no third-party clients. A JWT would add key management and revocation problems to solve a problem we do not have. |
| QR | Rendered server-side as SVG | The QR is the product, so its rendering must be deterministic and independent of whatever QR library the browser happens to bundle. `boombuler/barcode` writes QR SVG directly. |
| Deploy | One Go binary, `go:embed` of the built SPA, one Postgres | Single origin means no CORS, no preflight, and `SameSite=Lax` cookies just work. Two deployables instead of four. |

## Layout

One repository, two runtimes, one origin.

```
check-in reward/
  cmd/
    api/            main.go, wiring, graceful shutdown
    migrate/        up/down/status against $DATABASE_URL
    seed/           one-way import from a Warwick export
  internal/
    config/         env parsing, validated at boot
    domain/         entities and rules, no imports outside stdlib
    store/          pgx repositories over sqlc-generated queries
    service/        use cases: attendance, points, rewards, auth, import
    httpapi/        router, handlers, DTOs, middleware, problem+json
    realtime/       SSE hub, per-session fan-out
    auth/           argon2id, sessions, CSRF, rate limit
    qr/             token issue/verify, SVG render
  db/
    migrations/     0001_init.up.sql ...
    queries/        courses.sql, sessions.sql, points.sql ...
  web/
    src/
      app/          router, providers, shell
      routes/       one folder per route
      features/     courses, room, absences, ledger, rewards, redemptions, checkin
      shared/
        ui/         Radix-based primitives, styled to tokens
        api/        fetch client, query keys, typed endpoints
        realtime/   SSE hook
        i18n/       typed dictionaries
        lib/        format, dates, points
      styles/       theme.css (the @theme block)
  docs/             design + architecture
  sqlc.yaml
```

The rule that keeps this clean: `domain` imports nothing of ours, `service` imports `domain` and `store`, `httpapi` imports `service`. A handler never touches `store`, and a repository never knows what a request is.

## Request lifecycle

```
Browser
  |  GET /api/v1/sessions/42  (cookie)
  v
chi router -> recoverer -> requestID -> slog -> session auth -> CSRF (mutations only) -> handler
                                                                                      |
                                                                                      v
                                                                            service.Room(ctx, 42)
                                                                              |            |
                                                                       store (sqlc)   domain rules
                                                                              |
                                                                              v
                                                                           pgxpool
                                                                              |
                                                                              v
                                                                          PostgreSQL
```

A mutation carries an `Idempotency-Key` header; the middleware stores the key with a hash of the body and replays the stored response on a repeat, so a double-tapped button in a classroom is free.

A live room adds one more path:

```
Student scans QR -> POST /api/v1/checkin/{token} -> service.CheckIn -> INSERT ... ON CONFLICT DO NOTHING
                                                                          |
                                                              realtime.Hub.Publish(sessionID, Event)
                                                                          |
                                          +-------------------------------+-------------------------------+
                                          |                               |                               |
                                    SSE: teacher A                    SSE: teacher B                 SSE: projector
```

## Phases

Mapped onto the handoff order in `docs/design/04-designer-decisions.md`, with the backend work that each phase actually needs.

| Phase | Ships | Backend | Database |
|---|---|---|---|
| 1 | Shell, auth, courses list, room read-only | auth, courses, sessions, room read | migrations 0001: identity, courses, sessions |
| 2 | Live room: QR rotation, SSE, roster settle | qr, SSE hub, check-in endpoint | qr_tokens, checkins |
| 3 | Award points with undo | awards, idempotency, advisory-lock limits | points_ledger |
| 4 | Absences and corrections | absences, manual check-in | absence_notes, audit_log |
| 5 | Rewards and redemption queue | rewards, redemptions, bulk | rewards, redemptions |
| 6 | Student surface | public check-in by token, student sessions | student_sessions |
| 7 | Warwick import | seed command, adapter | import mapping |
| 8 | Bilingual, motion, a11y pass | none | none |

Phase 2 is the one to get right. Everything before it is scaffolding and everything after it is bookkeeping.

## Deployment

- One Go binary. `go:embed web/dist` in release builds, so the SPA and the API share an origin and a cookie.
- Postgres 16+ managed (Railway, Fly, Neon). `Asia/Bangkok` for display, `timestamptz` in storage.
- Migrations run as `cmd/migrate up` in the release step. Never on boot: two replicas booting at once must not race a migration.
- Health: `GET /healthz` (process alive) and `GET /readyz` (a `SELECT 1` through the pool).
- Config from env only, validated at boot so a missing `DATABASE_URL` fails in one second, not on the first request.

## What we deliberately do not build

- No GraphQL. The screens need about twenty endpoints, each shaped exactly for its screen. A schema would be ceremony over the same SQL.
- No ORM. sqlc already gives typed access; an ORM would hide the one query that matters.
- No microservices, no queue, no Redis. One process, one database, and SSE. The load is a school: tens of concurrent rooms, thousands of check-ins a day. A queue would be a distributed system in exchange for latency we do not have.
- No SSR, no server components, no edge runtime.
- No component library that ships its own visual language. Radix gives behaviour, the tokens give looks.
- No dark mode yet. `data-theme` is reserved.
