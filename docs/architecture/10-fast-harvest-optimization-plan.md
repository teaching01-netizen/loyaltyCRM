# 10 — Fast legacy harvest optimization (super-fast data getting for sync + full sync)

Status: **implemented (phases 1-6 + appendix R0-R4)** · Written 2026-12-11, implemented 2026-12-11.
Implemented: token-bucket limiter + bounded-parallel harvest with single-flight
re-login (§7 phase 1), length-5000 list probe with capped-page fallback (§7
phase 2), shared cache lake with changed-only details (§7 phase 3), parallel
media port (§7 phase 4), COPY media load (§7 phase 5), the full-sync
rebuild (§§A.1-A.6, migration 0015, POST /migration/full-sync, page card),
and the movements window-delta merge (§7 phase 6, replace-window).
Phase 0 spike **run against the real legacy site 2026-12-11** (results table
below): defaults confirmed at **4 workers / 20 rps** / 24 media workers /
24h TTL — the measured throughput knee; 16/30 would have run ~4x slower cold.
Kill-switch unchanged: MIGRATION_HARVEST_WORKERS=1 + MIGRATION_HARVEST_RPS=5.
Fake-server evidence covers: warm-cache zero detail HTTP,
one-row-changed one-refetch, corrupt/TTL refetch, page-cap fallback, at most
workers in-flight under -race, exactly one re-login on session expiry, 429
retry counting, media ok/miss/non-image/cache-reuse, COPY load counts, and a
real two-database full rebuild (counts, gates, temp-password login, live DB
untouched, populated-target refusal).
Builds on: [09-staff-migration-sync-page.md](09-staff-migration-sync-page.md) (implemented),
[08-legacy-data-migration-plan.md](08-legacy-data-migration-plan.md) (executed migration),
current Go harvest in `internal/service/legacysync.go` + `legacysync_transform.go`.

---

### Phase 0 spike results (2026-12-11, real legacy site, two runs)

Measured with `LEGACY_SPIKE=1 go test ./internal/service/ -run TestLegacySpikePhase0`
(gated test in `legacysync_spike_test.go`; ~210 requests per run, no data written
to the legacy site beyond its own export-generation endpoint):

| Probe | Result (both runs agree) |
|---|---|
| Login | 223-505 ms |
| Length-5000 lists | **Honored on all 9 endpoints** (recordsTotal: students 2,696; redemptions 4,296; balances 2,696; courses 702; campaigns 216; staff 86; attendanceCourses 53; rewards 44; roles 3). Students is the slow probe (3.5-5.6s server-side query); all others 25-277 ms. One request per endpoint replaces ~28 pages at length 500. |
| Detail headers | No ETag, no Last-Modified (`Cache-Control: private`). Conditional GETs are unavailable — the §5 rejection of alternative (B) stands; list-hash + TTL caching is the mechanism. |
| Movements full export | 28,541 rows, 1,262,172 bytes both runs. POST generation 2,602/2,608 ms; download 137-294 ms. All dates are dd/mm/yyyy text cells (28,541/28,541 parseable). **157 exact duplicate row tuples exist** — tuple-dedupe merging would silently drop legitimate rows. |
| Date-window export (01/01/2026-31/01/2026) | 775 rows, byte-identical downloads (39,737 B) on both runs; 0 rows before/after the window; multiset **exactly equal** (0 mismatched keys) to the full export filtered to January. Semantics: dd/mm/yyyy, inclusive whole days, StartDate at 00:00 / EndDate through 23:59:59. |

Concurrency on student detail GETs (32 distinct-path tasks per level, client limiter
opened to 1000/s so only concurrency binds; all statuses 200, **zero 429s at every
level**):

| Workers | Throughput run1 | Throughput run2 | Avg latency run2 | p95 run2 |
|---|---|---|---|---|
| 1 | 25.6/s | 17.3/s | 57 ms | 270 ms |
| 2 | — | 18.4/s | 108 ms | 541 ms |
| 4 | — | **20.5/s (peak)** | 127 ms | 1,056 ms |
| 8 | 7.7/s | 8.3/s | 604 ms | 3,423 ms |
| 16 | 5.2/s | 4.4/s | 1,787 ms | 6,662 ms |
| 32 | 4.3/s | 2.5/s | 5,422 ms | 12,348 ms |

Interpretation: the legacy ASP.NET site serializes same-session requests; past
4 workers latency explodes and throughput collapses (no 429 needed to prove
overload). **Decisions (OD-H1 closed): default workers = 4, default rps = 20**
(the knee of the measured curve; the shipped 16/30 would have been ~4x slower
cold). Media-host concurrency was not spiked (separate static host; its limiter
is the same 20/s per-host bucket). Revised cold-harvest estimate at the knee:
~4,984 detail/postDT requests at ~20/s ≈ 4-5 min + ~6s lists + ~3s movements +
media bandwidth. Warm delta is probe-bound (~5s, students probe dominates) +
window export (~0.15s) + local transform — the <30s no-change target is
plausible but was not measured end-to-end against the real site.

**Phase 6 decision: implemented** (replace-window merge, not tuple dedupe):
the cached full snapshot keeps pre-window rows, the window slice is replaced
wholesale by the windowed export, post-window rows keep cached bytes; any
unparseable date / header mismatch / empty-window-with-cached-rows doubt falls
back to the full export. Window start = min(watermark, cache snapshot) − 48h
(Bangkok), which bounds backdated-edit staleness the same way the detail TTL
bounds detail-only edits.
## 0. Context and current behavior

- Goal: make **getting data from the old Warwick site** dramatically faster — seconds for
  "did anything change?" and small deltas, low minutes for a cold full harvest — without
  losing correctness versus today's sequential harvest.
- Current -> desired: today harvest is sequential (one request at a time, fixed 120ms
  sleeps) into a brand-new lake per job, so every sync re-downloads every detail page.
  Desired: probe-first, cache-aware, bounded-parallel harvest into a **shared cache lake**,
  fetching only new/changed details/media over HTTP; everything else is local linking.
- Repository evidence (verified in code):
  - `legacyClient.delay = 120ms` (`internal/service/legacysync.go:118`); `fetchPageRaw`
    sleeps it before every attempt (`:211`); used by lists and all `postDT` calls.
  - `harvestLists` walks endpoints and pages strictly sequentially at length 500
    (`:304,320`); `postDT` fetches length 1000 from start 0 (`:271`).
  - `harvestDetails` loops entity-by-entity, row-by-row (`:575+`); `detailRecord` skips
    only if the file exists **in this job's lake** (`:522-526`) and does its own inline
    re-login on "Runtime Error" with no locking.
  - `syncLakeDir(jobKey)` = `DATA_DIR/<jobKey>` with a fresh UUID per job
    (`internal/service/migration.go:348`) — no cross-job reuse of details/media.
  - `runSyncJob` sequence + 30-minute timeout (`legacysync.go:859,892-906`):
    lists → movements → details → `transformLake` → diff. Media binaries are **not**
    harvested by the Go sync at all today (full-sync plan ports them).
  - Movements: two requests total — POST `ExportMovement` (form carries empty
    `StartDate`/`EndDate`, `:343+`) then GET the generated xlsx. One bulk transfer.
  - Media load into Postgres is one `Exec` INSERT per file (`internal/store/migrationload.go:297+`).
  - Python predecessors show the same shape with 100–120ms delays
    (`scripts/harvest_details.py:192`, `scripts/harvest_media.py:63`, sequential
    extension probing over `HOST + id + ext`).
- Capacity arithmetic (inputs verified above; legacy counts from doc 08):
  - Cacheable detail tasks: students 2,696 + staff 86 + roles 3 + rewards 44 +
    campaigns 216 + courses 702 HTML pages = **3,747**; plus `postDT` tasks
    enrolments 702 + sessions 53 + rosters 482 = **1,237**; total ≈ **4,984 requests**.
  - Delay floor today: lists+postDT ≈1,265 requests × 120ms ≈ **152s of pure sleep**,
    before any network latency. Detail HTML has no artificial delay in Go, so it is
    pure sequential latency (~5,000 × RTT).
  - At a proposed global 30 req/s limiter: 4,984 / 30 ≈ **166s floor** cold;
    at 50 req/s ≈ 100s. Concurrency 16 with an assumed 250ms RTT offers ~64 req/s,
    so the limiter (not threads) is the binding constraint — hence defaults must be
    spike-confirmed (below).
  - Lists with length 5000: every endpoint total in doc 08 is < 5,000 (max redemptions
    4,296), so **9 requests instead of ~28** if the server honors the length.
  - Media: ~2,442 referenced ids, ~727MB lake (doc 09 OD-C) → bandwidth floor
    ≈58s at 100Mbps, ≈6s at 1Gbps; warm cache ≈0.
- Scope / non-goals:
  - In scope: probe-first check, shared cache lake + changed-only detail/media fetch,
    bounded-parallel harvest with global rate limiting, larger list pages, batched
    media load, harvest statistics in job reports.
  - Non-goals: vendor DB dump/bulk API (unavailable — the only true "seconds" for a cold
    100% harvest); raising the delta/full timeouts beyond a proposed full-sync budget;
    changing transform classification rules or diff/apply semantics.

## 1. Requirements

### Functional (P0/P1)

| ID | Behavior | Acceptance criterion |
|---|---|---|
| FR-1 [P0] | **Quick check**: Sync now first probes legacy (endpoint totals + list-row hashes at large page length) against the cache manifest; if nothing changed it reports 0 delta without downloading details/media | Proposed target: <30s for a no-change check on the school network (confirm in spike); fake-server test asserts zero detail requests when hashes match |
| FR-2 [P0] | **Changed-only detail fetch (delta mode)**: details/enrolments/sessions/rosters are downloaded only for keys whose list-row hash changed, which are new, or whose cache entry is older than the TTL | Fake-server counters: warm-cache second run issues 0 detail requests; after flipping one list row, exactly that entity's detail is re-fetched |
| FR-3 [P0] | **Bounded-parallel harvest**: lists, details, postDT tasks and media downloads run through worker pools behind one global rate limiter (per host), with retry/backoff and a single-flight re-login | `-race` fake-server test: max in-flight ≤ configured workers; request counts per endpoint equal the sequential golden run; one forced session expiry causes exactly one re-login |
| FR-4 [P0] | **Shared cache lake**: details and media persist under `DATA_DIR/legacy-cache/` across jobs (atomic 0600 writes, manifest with hashes); each job links/copies hits into its job lake so `transformLake` is unchanged | Warm-cache run completes with no detail/media HTTP; corrupt cache entry (bad JSON/hash mismatch) is treated as a miss and refetched |
| FR-5 [P0] | **Full-sync correctness path**: full rebuild forces fresh detail fetches (ignores TTL) while still reusing ok media and running parallel | Fake-legacy full run produces derived counts identical to sequential golden output |
| FR-6 [P1] | Report/stage shows harvest stats: requests, cache hits, retries, elapsed per phase | `summary` line + stage text include counters; no wire breakage |

### Non-functional (relevant, measurable)

| ID | Quality/constraint | Target or explicitly proposed threshold | Validation |
|---|---|---|---|
| NFR-1 | Legacy politeness / availability | Proposed defaults (confirm by spike): details+postDT ≤30 req/s global, media ≤30 req/s on its host, workers ≤16 details / ≤24 media; exponential backoff+jitter on 429/5xx, circuit-break after repeated failures | Fake server counting in-flight + a 429-injecting handler; staging timing run against real site with operator watching |
| NFR-2 | Correctness identical to sequential | Derived CSVs from fast harvest byte-equal (parsed-equal) to sequential harvest on same fixture lake | Golden parity test (existing transform fixture + fake harvest counters) |
| NFR-3 | Bounded staleness | Detail cache TTL proposed **24h** (env-configurable): detail-only legacy edits (not reflected in any list row) surface within TTL + one sync | Test: hash-unchanged but expired entry is refetched |
| NFR-4 | Operability | Progress counters throttled (≤1 DB stage update / 2s); crash-safe: cache writes atomic, job still reconciles `running→failed` at boot; harvest stats in job summary | Kill-mid-harvest integration test; cache contains only complete entries afterwards |
| NFR-5 | Compatibility | No HTTP API/schema change except additive env config; delta sync, bundle flows, full-sync plan all consume the same harvest entry points | Existing suites green; old lake dirs remain valid inputs |

## 2. Core entities and invariants

- **Cache lake** (`DATA_DIR/legacy-cache/`, owner: harvest client): `details/<entity>/<key>.json` (same record shape as today), `media/{id}.bin` + `media/manifest.jsonl`, `cache-manifest.json` {schemaVersion, endpoints: {name: {recordsTotal, rowsHash, fetchedAt}}, details: {"<entity>/<key>": {listHash, sha256, fetchedAt}}, updatedAt}. Written atomically per entry; manifest rewritten atomically after each phase.
- **Job lake** (existing per-job dir): lists + movements snapshot for this run; details/media materialized as hardlinks (fallback: copy) from cache hits, real files on misses (written to cache first, then linked).
- **List-row hash** — SHA-256 of the canonical JSON encoding of one list row (Go `encoding/json` sorts map keys), keyed by natural key per endpoint (students `StudentGuid`, courses/campaigns/roles `ID`, staff `ADMIN_ID`, rewards `RewardID`, redemptions `RedemptionID`, balances `UserID`, attendanceCourses `ID`).
- **Harvest modes** — `delta` (cache-valid: hash match + within TTL) and `full` (force-fresh details, media ok-cache reuse). One code path, one boolean.
- Invariants:
  - `INV-H1` A cache hit is trusted only if: entry exists, file parses, stored sha256 matches file bytes, stored `listHash` equals the current list-row hash, and (delta mode) age < TTL.
  - `INV-H2` Cache writes are tmp+rename 0600; a torn/corrupt entry is a miss, never an error path that trusts partial data.
  - `INV-H3` At most one harvest job runs at a time (existing `sync_jobs` one-running index) — this is what makes a shared mutable cache safe without locks (single-instance assumption, as today).
  - `INV-H4` Transform only ever runs on a complete job lake: any task failure cancels the job before `transformLake`.
  - `INV-H5` The rate limiter is global per client (all legacy-host requests share it; media host gets its own), enforced in one place (`fetchPageRaw`/`doGet` wrappers) so no code path can bypass it.
  - `INV-H6` Session expiry causes exactly one re-login at a time (mutex + generation check); parallel workers never stampede the login form.

## 3. API / interface changes

No HTTP contract changes. Internal/config only (all proposed names, validated at boot like existing ints):

- `MIGRATION_HARVEST_WORKERS` (default 16, range 1–64; **spike-confirmed default is 4**), `MIGRATION_HARVEST_RPS` (default 30, range 1–200; **spike-confirmed: 20**), `MIGRATION_MEDIA_WORKERS` (default 24, range 1–64), `MIGRATION_CACHE_TTL_HOURS` (default 24, range 1–720) — parsed in `internal/config`, carried on `MigrationConfig`. `workers=1` + low rps reproduces today's polite behavior without a deploy (kill-switch).
- Internal: `legacyClient` gains `limiter`, `loginMu`, `workers/rps` fields; `harvestDetails(ctx, lakeDir, mode, cache, progress)`; new `legacysync_cache.go` (manifest, hashing, link/copy), `legacysync_media.go` (parallel media port); `harvestLists` page length 500→5000 with recordsTotal assertion; `LoadMediaDir` via `CopyFrom` source instead of per-row `Exec`.
- Job `stage` text and report `summary` gain counters (e.g. `details 3,747 fetched · 3,701 cache hits · 12 retries · 94s`). No DTO shape change.

## 4. Critical data flow

Cold run: `probe (9 endpoints @ len5000, totals+hashes) → movements export (2 req) → build task list from list rows (cache miss or expired or full-mode) → parallel fetch into cache (atomic) → link hits into job lake → sessions→rosters tasks → media (parallel, manifest-ok skip) → transform → diff/load`.
Warm delta run: `probe hashes match → 0 detail tasks → movements export → transform → diff` — seconds-scale, bounded by the movements export generation time (spike to measure).
Failure boundaries: any task error cancels ctx → job `failed`; cache keeps only complete entries; job lake is discarded. Crash between cache write and manifest update: entry file exists without manifest row → treated as miss next run (safe).

## 5. Recommended design

1. **Probe first (lists at length 5000).** One request per endpoint when the server honors it (assert `recordsTotal` reached; if the server silently caps page size, existing paging logic continues from the returned row count — correctness never depends on the cap). Compute per-key row hashes; diff against cache manifest → changed/new/deleted key sets per entity. Deleted keys are surfaced in the report and their cache entries evicted.
2. **Shared cache for the expensive 90%.** Details + media live in `legacy-cache/`; job lakes hardlink hits. This single change makes warm runs near-instant and is the biggest win after parallelism.
3. **Bounded parallelism with one limiter.** Worker pools (details/postDT shared pool; media separate pool+client, no cookies) behind a stdlib token-bucket limiter; `fetchPageRaw`'s current sleep is replaced by the limiter; 429/5xx → jittered backoff (proposed base 250ms, cap 8s, max 4 tries), then job failure. Re-login serialized by mutex with a generation counter (`INV-H6`).
4. **Two-phase postDT.** Enrolments (per course) and sessions (per attendance course) are independent tasks; rosters depend on session IDs, so sessions run first, then rosters — same dependency order as today, parallel within each phase.
5. **Movements stay bulk-export in P0** (correctness first: `transformLake` needs the complete file). Date-filtered export + merge with cached movements is P1, gated on a spike proving `StartDate/EndDate` semantics and a safe dedupe key.
6. **Loader-side:** `LoadMediaDir` becomes a `CopyFrom` source (files read lazily per row), removing ~2.5k round-trips from full-sync loads.

Intentionally unchanged: transform rules, diff/apply logic, lake file *shapes* (cache files are the same formats), job lifecycle/timeouts for delta sync.

Alternatives considered: (A) just raise concurrency without cache — rejected: warm runs stay minutes-long and legacy load stays maximal; (B) ETag/conditional detail GETs — rejected as primary mechanism (ASP.NET detail pages are unlikely to send validators; spike checks, but list-hash+TTL does not depend on it); (C) vendor bulk export/DB dump — still the only true "seconds" for cold full harvest, kept as a P1 enquiry, not a plan dependency.

## 6. Production and failure-mode deep dives

| Risk | Failure consequence | Protection / location | Verification | Residual risk |
|---|---|---|---|---|
| Legacy throttles/bans parallel load (429, Cloudflare, slow ASP.NET) | Job fails or school IP blocked | Global rps limiter + bounded workers (env-tunable down to sequential), backoff+jitter, circuit-break on repeated 429 | Fake server with 429 injection; staging probe at rising rps to pick defaults | Defaults are proposals until spike on staging confirms |
| Session expiry stampede | Parallel workers all re-login, session churn/corruption | `loginMu` + generation counter in client (`INV-H6`) | `-race` test: server expires session mid-run, count logins == 1 | Cookie jar concurrent use verified by race test |
| Detail-only edit invisible in list row (e.g. student nickname, course detail/image/links) | Delta sync misses the change until TTL | TTL bound (`INV-H1`, proposed 24h) + full-sync mode forces fresh details | Test: nickname-only fake change + expired entry → refetched; within TTL → documented stale | Accepted, bounded staleness stated in UI/report |
| Corrupt/partial cache entry | Stale or broken data fed to transform | Atomic writes + sha256 verify on hit (`INV-H1/H2`); corrupt → miss + refetch | Test: truncate a cached detail → refetch, identical derived output | None significant |
| Server caps page length < 5000 | Missing rows if trusted blindly | Assert `recordsTotal` reached per endpoint; page-walk fallback continues from actual returned count | Fake server capping at 100 with totals 250 → all rows harvested | None |
| Cache disk growth | Legacy details+media ≈ hundreds of MB duplicated vs job lakes | Hardlinks (same filesystem) instead of copies; eviction of deleted keys; TTL does not delete media ok entries | Disk-usage check in staging run | Operator owns `DATA_DIR` sizing (existing assumption) |
| Movements date-filter wrong (P1) | Missing/duplicate ledger rows in transform | P0 keeps full export; P1 merge only after spike + dedupe by full-row tuple hash | Spike report + parity test full-vs-merged derived CSVs | P1 deferred |

## 7. Ordered implementation phases

| Phase | Files / components | Specific change | Requirement / invariant | Done when |
|---|---|---|---|---|
| 0. Spike (measure, no behavior change) | `internal/service/legacysync_test.go` (fake servers), staging runbook notes | Measure on fake + staging: len-5000 acceptance, per-endpoint RTT at workers 1/8/16/32, 429 onset, `ExportMovement` generation time + `StartDate/EndDate` semantics, detail response headers (ETag/Last-Modified?) | NFR-1/3 defaults | Spike table recorded in this doc; default workers/rps/TTL confirmed or adjusted |
| 1. Limiter + parallel details | `internal/service/legacysync.go`, `internal/config/config.go`, `cmd/api/main.go`, `.env.example` | Token-bucket limiter replacing fixed sleep; worker pool for details + enrolments/sessions/rosters; `loginMu` single-flight re-login; throttled progress counters | FR-3, INV-H4/H5/H6 | `-race` fake test: identical derived output to sequential golden; max in-flight ≤ workers; ≤1 re-login on expiry |
| 2. Large list pages | `internal/service/legacysync.go` (`harvestLists`) | Length 500→5000 with `recordsTotal` assertion and paging fallback; parallel remaining pages when total > one page | FR-1 | Fake cap-at-100 server still harvests all rows; request count drops on ≤5000-row endpoints |
| 3. Shared cache + changed-only | `internal/service/legacysync_cache.go` (new), `legacysync.go` (`harvestDetails` modes), `migration.go` | Cache manifest + row hashing; detail cache under `DATA_DIR/legacy-cache`; link/copy into job lake; TTL + hash validity; deleted-key eviction | FR-2/4, INV-H1/H2/H3 | Warm-run test: 0 detail HTTP; one flipped row → exactly 1 refetch; corrupt entry → refetch |
| 4. Parallel media (for full sync) | `internal/service/legacysync_media.go` (new) | Port `harvest_media.py` (collect IDs from lake, probe order, sniffing, manifest shapes) with worker pool + per-host limiter; ok-manifest skip | FR-2/5 | Fake content-host test (ok/miss/non-image/resume-skip) |
| 5. Batched media load | `internal/store/migrationload.go` (`LoadMediaDir`) | `CopyFrom` source reading `{id}.bin` lazily per row; same loaded/skipped semantics | NFR-4 (load time) | Loader rehearsal: identical media counts; load noticeably faster on staging DB |
| 6. Movements delta (P1, spike-gated) | `internal/service/legacysync.go` (`harvestMovements`) | Date-windowed export merged into cached full movements (dedupe by row tuple) only if Phase 0 proves semantics | FR-6 (P1) | Parity test: merged-file derived CSVs == full-export derived CSVs |
| 7. Docs + rollout | this doc (status), `09-…md`, `02-backend.md`, `.env.example` | Record measured timings, chosen defaults, cache location/retention, kill-switch recipes | NFR-3/5 | Staging: no-change check <30s proposed target verified or re-forecast honestly |

## 8. Test matrix

| Case | Setup / stimulus | Expected outcome | Level | Coverage |
|---|---|---|---|---|
| No-change probe | Fake legacy, 2nd run vs warm manifest | 0 detail/media requests; report all-zero delta; elapsed dominated by 9 list probes | integration (fake HTTP) | FR-1/2 |
| Changed-only | Flip one student list row between runs | Exactly that student's detail refetched; others cache hits | integration | FR-2, INV-H1 |
| TTL expiry | Entry older than TTL, hash unchanged | Refetched despite hash match | unit (fake clock/manifest timestamps) | NFR-3 |
| Corrupt cache | Truncate a cached detail file | Treated as miss, refetched, derived output unchanged | unit/integration | INV-H2 |
| Parallel correctness | Fake server with latency + request counters, workers=16 | Derived files parsed-equal to sequential golden; observed max in-flight ≤16; `-race` clean | integration + race | FR-3, NFR-2 |
| Session expiry stampede | Fake server invalidates session mid-run | Exactly 1 re-login; all tasks eventually succeed | integration | INV-H6 |
| 429 backoff | Fake server returns 429 twice then 200 per-task | Job completes; retries counted in summary; limiter respected | integration | NFR-1 |
| Page cap | Fake server caps length at 100, totals=250 | All 250 rows harvested via fallback paging; totals asserted | unit | Phase 2 |
| Media fake host | png ok / all-ext 404 / html non-image / pre-seeded ok manifest | Manifest statuses match Python shapes; ok files skipped on rerun; loader inserts only png/jpeg | integration | FR-2/5 |
| LoadMediaDir COPY | Scratch DB + fixture media dir | Same loaded/skipped counts as Exec version; wall time reduced | integration (real DB) | Phase 5 |
| Regression | Existing sync/transform/loader suites + transform parity fixture | All green, derived outputs unchanged | existing tests | NFR-5 |

Traceability: FR-1→probe test; FR-2→changed-only/TTL tests; FR-3→parallel/race/429 tests; FR-4→warm/corrupt cache tests; FR-5→full-mode parity; INV-H1–H6 each covered above.

## 9. Rollout and recovery

- **Deploy order:** backend only (no schema change). New env vars unset → conservative defaults apply; cache dir is created lazily under `DATA_DIR` on first sync.
- **Enable safely:** start with shipped defaults only after Phase 0 spike on staging; watch legacy behaviour (429s, page errors) in job `stage`/logs. Kill-switch without deploy: set `MIGRATION_HARVEST_WORKERS=1`, `MIGRATION_HARVEST_RPS=5`, `MIGRATION_CACHE_TTL_HOURS=1` to return to near-sequential politeness.
- **Cache ops:** `legacy-cache/` is disposable — deleting it only costs a cold re-harvest. It contains the same PII as job lakes: same 0600/0700 protections, same storage rules.
- **Rollback:** previous binary ignores the cache dir entirely; no data migration to undo. Job lakes remain valid inputs for `cmd/load`.

## 10. Open decisions and final gap review

| ID | Decision | Default recommendation (proceed unless you override) |
|---|---|---|
| OD-H1 | Default workers/rps (details 16 @30rps? media 24?) | **Closed by spike: workers 4 @ 20rps** (measured knee; Phase 0 results above), media 24 (own host, unspiked) |
| OD-H2 | Detail cache TTL | **24h** proposed; full-sync mode ignores TTL (forces fresh) |
| OD-H3 | Movements date-filter merge | **Implemented** (replace-window merge; tuple-dedupe rejected — 157 duplicate tuples; fallback-to-full on any doubt) |
| OD-H4 | Media host override | Default = Python's verified content host; env override `MIGRATION_MEDIA_BASE_URL` |

Gap review: all P0 FRs map to phases + tests; the two hard floors are called out honestly — cold full harvest is bound by legacy RTT×request-count and media bandwidth (minutes, not seconds), while warm delta/no-change paths reach seconds via probe+cache. No blockers for implementation; the only unknowns are legacy-server tolerance numbers, which Phase 0 exists to measure before defaults are frozen.
## Appendix A — Full sync rebuild design (100% rebuild to a fresh target DB)

Status: **implemented (R0–R4).** This appendix is the rebuild half of the
feature; §§0–10 above are the fast-harvest half it reuses. Together they answer
"click one button and redo the previous migration, fast".

### A.1 Behavior

Administrator starts **Full sync (rebuild)** on the Migration & Sync page. The job
harvests 100% of legacy (lists, details, movements, media — force-fresh details per
FR-5, fast harvest per §§5/7), transforms it, and loads it into a **separate empty
target database** in one transaction using the existing loader core. The live
database is never written (except the `sync_jobs` row + audit). On completion the
target DB is a verified copy of legacy ready for manual cutover
(switch `DATABASE_URL` → restart), with the old DB retained for rollback.

### A.2 Configuration and schema (proposed, additive)

- `FULL_SYNC_TARGET_DATABASE_URL` env (config field `json:"-"`, never logged/returned);
  unset ⇒ endpoint answers 503 and the button is disabled. Target DB must exist and be
  empty; the job auto-migrates it via the extracted migration runner (§7 Phase 1).
- Migration **0015**: widen `sync_jobs.kind` check to include `'fullsync'`
  (expand-only; down-migration guarded on existing fullsync rows, same pattern as 0014).
- Report gains a `summary` line; jobs list gains `rebuild_configured` (see §3 patterns).

### A.3 Worker sequence

1. **Preflight** — parse target DSN; run migrations on target; same-DB guard
   (target `current_database()` ≠ live); fresh-target check (empty domain tables,
   seeded roles only — extracted `CheckFreshTarget`, shared with `cmd/load`).
2. **Harvest** — lists → movements → details (force-fresh, parallel) → media (parallel,
   ok-manifest reuse), into the per-job lake. Any failure ⇒ job `failed`, target untouched.
3. **Transform** — existing `transformLake` → derived CSVs + quarantine + manifest hash.
4. **Load (one tx on target)** — `StagingDDL` → `StageDerivedCSV` →
   `AssignTempPasswords` → `InsertFreshStaged` → `LoadMediaDir` → `ResetSequences` →
   gates (negative balances = 0 and Σledger = Σbalances are hard fails; balance
   variance informational) → set target `sync_state` watermark (harvest start + manifest
   hash) → write `staff-temp-passwords.txt` (0600, pre-commit; deleted on rollback) → COMMIT.
5. **Report** — loaded counts per entity, quarantine samples, media loaded/skipped,
   gate results, target DB **name only**, credentials-file path; audit
   `migration.full_sync` on the live DB. Completed never auto-switches traffic.

### A.4 Invariants

- `INV-R1` Live domain tables: zero writes from full sync (only `sync_jobs`/`audit_log`).
- `INV-R2` Target load is atomic: failure/gate-fail ⇒ rollback, target stays empty.
- `INV-R3` Target ≠ live DB, checked before migrate/load.
- `INV-R4` Credentials file exists iff the load committed.
- `INV-R5` At most one running job across delta sync/full sync (existing index).
- `INV-R6` Cutover is manual; if prod has newer edits, export that range from the old
  prod DB before switching and apply it onto the rebuilt DB after cutover.

### A.5 Phases (rebuild-specific; harvest phases are §7 Phases 0–5 above)

| Phase | Change | Done when |
|---|---|---|
| R0 | 0015 + `FULL_SYNC_TARGET_DATABASE_URL` config + `.env.example` | migrate up/down clean; config tests |
| R1 | Extract migration runner + `CheckFreshTarget`/`FullSyncGates` (shared with `cmd/load`) | CLI behavior unchanged; loader rehearsal counts identical |
| R2 | `StartFullSync`/`runFullSyncJob` worker (preflight → harvest → transform → load → gates → credentials → report) | Fake-legacy integration: fresh test DB counts == manifest, gates pass, temp-password login works; injected load failure leaves target empty |
| R3 | `POST /migration/full-sync` + wire `summary`/`rebuild_configured` | Handler tests: 403 / 409 / 503 (legacy unset, target unset, same-DB) |
| R4 | Page card "Full sync (rebuild)" with warnings + cutover guidance | Vitest flow green; typecheck + build pass |

### A.6 Rollout notes

Deploy 0015 → backend (inert while target env unset) → frontend. Enable per environment
by setting the target URL + writable `DATA_DIR` + egress to legacy/content hosts.
Prefer a legacy freeze window while the job runs. After cutover, delta sync works
against the rebuilt DB from the stored watermark; legacy ledger changes after the
snapshot still require another rebuild (delta ledger apply remains out of scope, §5).