# 09 — Staff Migration & Sync page (export today's data · upload bundle · sync from legacy)

Status: **implemented 2026-12-11** (phases 0–6) · Written 2026-12-11

Implementation notes / deviations from the plan as written:
- Phase 0 loader core lives in `internal/store/migrationload.go` (SQL owner),
  not `service`: the store must not import `service` (HashPassword stays
  injected by the CLI). `cmd/load` is a thin shell over it.
- Staging is DB-backed `mig2.*` tables scoped by `upload_id` (survives
  restarts, concurrent uploads safe), not in-memory staging; the 1-hour TTL
  sweep runs at stage time. Staging indexes are part of 0014 — without the
  ledger index the within-bundle limit-1 diff check is O(n²) and blew the
  30s request deadline on the full lake (measured).
- `sync_jobs` also records `export` rows so job history is one list.
- Sessions have no `updated_at`, so they cannot be watermark-classified:
  they diff as changed/new and apply as upserts (dry run is the review).
  Enrollments/course-campaigns/check-ins/ledger are insert-only by nature.
- Sync-transformed ledger rows carry synthetic negative staging ids
  (derived CSVs have no ledger id); ledger identity in the sync report is
  by row tuple. Go/Python transform parity verified on the real lake:
  identical counts, quarantine and content except 3 ledger rows whose
  Excel-serial timestamps differ by 1s (rounding) and Go csv quoting of
  one leading-space field (parsed content identical).
- Verified: full-lake rehearsal load via extracted loader (28,062 ledger),
  full bundle transfer source→fresh DB (all table counts + balance sums
  equal), HTTP smoke (export/upload/jobs/sync-start, boot reconcile of a
  killed sync job), `go test ./...`, `go vet ./...`, web typecheck + 90
  vitest tests + production build.
Builds on: [08-legacy-data-migration-plan.md](08-legacy-data-migration-plan.md) (executed migration),
[`cmd/harvest`](../../cmd/harvest), [`scripts/transform.py`](../../scripts/transform.py), [`cmd/load`](../../cmd/load)

---

## 0. Context and current behavior

- Goal: staff get one internal page that (1) turns **today's data in our system**
  into a portable file/folder they can upload elsewhere (e.g. prod), (2) accepts
  such a file back through an upload with validation, and (3) has a **Sync button**
  that pulls the delta from the legacy Warwick site and shows what would change.
- Current -> desired: today, migration is CLI-only (`cmd/harvest` → lake →
  `scripts/transform.py` → `cmd/load` into a fresh DB) and one-shot. Desired: the
  same capabilities reachable by an administrator from the staff UI, with
  today's new-system activity always included and never clobbered by a sync.
- Repository evidence:
  - Staff page pattern: lazy routes `admin/staff|roles|audit|courses|campaigns|students`
    in `web/src/app/router.tsx:134-140`, rail groups in `web/src/app/shell.tsx:63-102`;
    wire contract test `internal/httpapi/wire_test.go` reflects `web/src/shared/api/types.ts`.
  - Import infrastructure to reuse: `internal/httpapi/imports.go` (multipart `readUpload`
    10 MiB cap, per-kind permission via `templatePermission`), `internal/service/imports.go`
    (`Importer` row-by-row with `detachedCtx`, batch open/finalize), `internal/store/imports.go`,
    `import_batches` table + status lifecycle (`db/migrations/0005_imports.up.sql`,
    `0013_import_batch_status.up.sql`), audit action `import.run` (`internal/service/auditlog.go:49`).
  - Export infrastructure to reuse: `internal/httpapi/csv.go` (`writeCSV`),
    `internal/httpapi/points.go` (`handleMovementCSV`, `handleRedemptionsCSV`),
    `internal/xlsx` (`xlsx.Write`), templates generated from importer definitions.
  - Permissions: fixed ten flags (`internal/domain/entities.go`); staff/audit pages are
    `PermAdministrator` (`internal/httpapi/routes.go:151-153,182-183`); config is parsed
    once in `internal/config/config.go` (`Config` struct, `BangkokLocation` already present).
  - Legacy access today: `OLD_SITE_*` env vars read by `cmd/harvest` + Python scripts
    only — the running app does not know them. Loader invariants that constrain sync
    apply: append-only ledger trigger + `points_origin_shape` + `balance >= 0`
    (`db/migrations/0002_points.up.sql`, `0006_campaign_limit.up.sql`).
- Scope / non-goals:
  - In scope: Export today's data (bundle download), Upload bundle (validate → diff →
    apply), Sync button (legacy delta harvest → diff report; apply per §5 phases).
  - Non-goals: continuous/two-way live sync; writing to the legacy site; storing
    legacy credentials anywhere but env; migrating QR rotations or audit history.

## 1. Requirements

### Functional (P0/P1)

| ID | Behavior | Acceptance criterion |
|---|---|---|
| FR-1 [P0] | Administrator opens **Migration & Sync** page (`/admin/migration`) in the Admin rail; non-admin staff cannot see or call it (403) | Route requires `PermAdministrator` server-side; UI hides item without permission (server is authority) |
| FR-2 [P0] | **Export today's data**: pick range (default: today, Asia/Bangkok), download one `.zip` bundle (`manifest.json` + per-entity CSVs + `media-index.csv`) containing every row created/changed in range in *this* system, incl. today's ledger/check-ins/redemptions/enrollments | Bundle manifest lists per-file row counts + SHA-256; re-export of same range is byte-stable; row counts match DB `WHERE created_at/updated_at IN range` |
| FR-3 [P0] | **Upload bundle**: staff uploads a bundle zip via the page; system validates manifest hashes + schema versions, shows dry-run diff (new / changed / conflict / quarantined per entity), then Apply imports it | Corrupt/mismatched zip rejected before any write; dry-run writes nothing; Apply records an `import_batches` row (kind `bundle`) + audit `migration.upload` |
| FR-4 [P0] | **Sync now**: button starts an async legacy-delta job (harvest → transform → diff vs live DB); page shows progress and final report (new/changed/conflict/quarantine counts per entity); today's new-system edits are classified as conflicts, never overwritten | Two syncs in a row: second reports 0 new; killing the server mid-job leaves job `failed` (not `running`) after restart; report matches lake manifest counts |
| FR-5 [P1] | **Apply sync** (phase 2): after reviewing the diff, administrator applies safe-entity upserts (students/courses/campaigns/enrollments/sessions/check-ins); ledger deltas remain full-reload only | Apply skips conflict rows; applied counts == report's non-conflict counts; ledger unchanged by Apply (verified by gate query) |
| FR-6 [P1] | Job history list (exports/uploads/syncs with actor, counts, status) reusing `import_batches` + new `sync_jobs` table | History survives restart; interrupted import/sync rows show `failed`, never stuck `running` |

### Non-functional (relevant, measurable)

| ID | Quality/constraint | Target or explicitly proposed threshold | Validation |
|---|---|---|---|
| NFR-1 no silent data loss | Every excluded/conflicting row lands in a visible quarantine/conflict list with entity+key+reason; Apply never overwrites a row edited in this system after the last sync watermark | G-counts in §8 pass; conflict list non-empty in fixture test |
| NFR-2 privacy | Bundle contains student PII (phones); export is `PermAdministrator`-only, audit-logged (`migration.export` with actor+range+counts), `Content-Disposition: attachment`, never cached (`Cache-Control: no-store`) | Handler test: non-admin 403; audit row written; response headers asserted |
| NFR-3 secret handling | Legacy password exists only in env (`OLD_SITE_PASSWORD`, 0600 `.env` / secret manager in prod); never returned by any API, never logged; sync egress only to `OLD_SITE_BASE_URL` from config (never user input — no SSRF surface) | Code review + grep test: config password field has `json:"-"` equivalent (unexported/not serialized); log capture in tests contains no password |
| NFR-4 operability | Sync of a one-day delta completes < 5 min on school network; page polls job status every 2 s; server restart mid-job reconciles `running` → `failed` at boot (same pattern as mig 0013) | Job timing in integration test with fixture lake; boot-reconcile unit test |
| NFR-5 compatibility | Existing import/export behavior unchanged; new import kind `bundle` added by migration 0014 (expand-only: widen check constraint, add `sync_jobs`) | Existing import tests green; migration up/down tested |

## 2. Core entities and invariants

- **Bundle** (zip): `manifest.json` {schemaVersion, generatedAt (UTC), range {from,to, tz Asia/Bangkok}, files[{name, rows, sha256}], counts, sourceInstance (app env + DB fingerprint)} + one CSV per entity in the §5 file list + `media-index.csv` (id, filename, content_type, byte_size, sha256 — binaries excluded by default; see §6).
- **SyncJob** (new table `sync_jobs`, owner = service): `id, kind (sync), status (running|completed|failed), actor_id → users, started_at, finished_at, lake_dir, report jsonb (per-entity new/changed/conflict/quarantine), error text`. Lifecycle: `running → completed|failed`; boot-time reconcile flips stale `running` → `failed` ("interrupted").
- **Watermark** (singleton row in `sync_state` or `sync_jobs` latest completed): `last_sync_at` (legacy snapshot time) + `last_manifest_hash`. Rows in *this* DB with `updated_at > watermark` are "edited here since sync" → conflict class.
- **ImportBatch** (existing): upload/apply recorded with new kind `bundle`.
- Invariants:
  - `INV-1` Apply never overwrites a conflict row (edited here after watermark) — reported, skipped.
  - `INV-2` Ledger is never mutated by Sync-Apply phase 1/2 (append-only; new-system ledger rows from bundle upload are inserted via the same origin rules as §5, in one tx per entity).
  - `INV-3` A bundle whose manifest hashes mismatch its files applies **zero** rows.
  - `INV-4` At most one sync job `running` at a time (partial unique index on `status='running'`, or advisory lock in worker start).
  - `INV-5` Export is a pure read: no writes except audit + job history.
undefined
## 3. API / interface changes

All routes mounted in the staff group (`requireSession` + CSRF, `internal/httpapi/server.go`),
each additionally gated by `permission(domain.PermAdministrator)`. Wire DTOs in
`internal/httpapi/wire_admin.go` (+ `web/src/shared/api/types.ts`, contract-tested).

| Method & path | Input | Output | Errors / notes |
|---|---|---|---|
| `POST /api/v1/migration/export` | JSON `{from?, to?}` dates (default today, Asia/Bangkok) | `application/zip` download `warwick-data-YYYYMMDD.zip` | 403 non-admin; range validated (`from<=to`, max span 366 days → 422). Audit `migration.export`. |
| `POST /api/v1/migration/upload` | multipart `file` (bundle zip, ≤ 64 MiB) | dry-run report: per-entity `{new, changed, conflict, quarantined}` + `uploadId` (in-memory staging id, 1 h TTL) | 400 corrupt zip / hash mismatch (INV-3); writes staging rows only, zero target writes |
| `POST /api/v1/migration/upload/{id}/apply` | — (CSRF header) | `{applied per entity, skipped conflicts, batchId}` | 409 if upload expired/unknown; one tx per entity; `import_batches` kind=`bundle` |
| `POST /api/v1/migration/sync` | — | `202 {jobId, status:"running"}` | 409 if a sync is already running (INV-4); 503 if `OLD_SITE_*` unset ("sync not configured") |
| `GET /api/v1/migration/sync/{jobId}` | — | job status + progress counters + final report | Poll target for the page (2 s) |
| `GET /api/v1/migration/jobs` | `?limit=` | recent export/upload/sync jobs (audit-shaped list) | Reuses `import_batches` + `sync_jobs` |

Compatibility: additive only. Existing import kinds/templates/routes unchanged.
Go service surface (new file `internal/service/migration.go`, following imports.go patterns):
`ExportBundle(ctx, range, actor) ([]byte, BundleManifest, error)`,
`StageBundle(ctx, zipBytes, actor) (UploadReport, error)`,
`ApplyBundle(ctx, uploadID, actor) (ApplyResult, error)`,
`StartSync(ctx, actor) (jobID, error)`, `SyncJob(ctx, id)`.
Store surface: `internal/store/migration.go` (bundle staging tables `mig2_*` cleaned on apply,
sync job CRUD, diff queries). Loader core reuse: extract shared insert logic from
`cmd/load` into the service in phase 1 (§5) so page-apply and CLI-load cannot drift.

## 4. Critical data flow

**Export:** page → handler (perm) → service queries each entity by
`created_at/updated_at ∈ [from,to)` (Bangkok boundaries converted to UTC) →
CSV rows via existing column lists (`internal/store/columns.go`) → zip in memory
(today-scale: KBs–low MBs; cap range prevents runaway) → audit → stream download.
Failure point: none persisted — a failed export leaves only an audit error row absence.

**Upload:** multipart (≤64 MiB, `readUpload` pattern) → unzip to memory →
verify manifest sha256 per file (INV-3) → stage into `mig2_*` tables →
diff queries classify each staged row vs live DB by natural key
(`students.wcode`, `users.email`, `campaigns.code`, numeric ids for
courses/campaigns/rewards/sessions) + watermark rule (INV-1) → report.
Apply: per-entity tx (`INSERT … ON CONFLICT (natural key) DO UPDATE` for safe
entities; ledger rows appended through `Ledger` service rules, not raw inserts,
so balance/origin-shape invariants hold) → `import_batches` finalize → audit.

**Sync:** button → `sync_jobs` row `running` → background goroutine (detached ctx,
mirroring `detachedCtx` in imports.go) → legacy client (ported from `cmd/harvest`
login + DataTables POSTs and `scripts/harvest_details.py` fetches into Go) →
lake dir under `DATA_DIR/migration-lake/<jobId>/` → transform (Go port of
`scripts/transform.py` classification, §5) → diff vs live DB → report JSON on job row →
`completed`. Crash/restart mid-job: boot reconcile marks `running` → `failed`
(interrupted), lake partial files remain for inspection, resume = skip-existing files.

## 5. Recommended design

**Simplify first (phase 1 = FR-1..FR-4, FR-6):**
1. **Page** `web/src/routes/admin-migration.tsx` (lazy route `admin/migration`,
   RailGroup "Data" in `shell.tsx` with `PermAdministrator` visibility following
   existing rail patterns): three cards — Export (range presets: Today / Yesterday /
   Last 7 days / Custom, Download bundle), Upload (file picker → dry-run report table →
   Apply button), Sync (Sync now button, progress bar from poll, report table,
   conflict list), plus Jobs history table. Reuse admin table/dialog patterns
   from `admin-staff.tsx`/`admin-audit.tsx`; Sonner toasts per `ask-sonner` guidance.
2. **Backend:** `service/migration.go` (export/stage/apply/sync orchestration),
   `service/legacysync.go` (Go legacy client + transform classification port),
   `store/migration.go` (staging, jobs, diff queries), handlers in
   `internal/httpapi/admin_migration.go`, DTOs in `wire_admin.go`.
   Extract `cmd/load` insert logic into `service` first (loader becomes a thin
   CLI over the same code path used by bundle apply — one implementation of the
   rules, two entry points).
3. **Config:** add `OldSiteBaseURL/Username/Password`, `DataDir` to `config.Config`
   (loaders in `Load()`: credentials optional — empty disables Sync with 503;
   `DataDir` default `./migration-lake`, required-writable check only when sync runs).
   `.env.example` documents keys (names only). Never serialize password (field
   unexported or `json:"-"`; no endpoint returns config).
4. **Schema (migration 0014):** widen `import_batches.kind` check to include
   `'bundle'`; new `sync_jobs` table (+ partial unique index for INV-4);
   new `sync_state` singleton (watermark); staging tables `mig2_*` created lazily
   by service DDL? No — static tables in 0014: `mig2_students, mig2_courses,
   mig2_campaigns, mig2_enrollments, mig2_sessions, mig2_checkins, mig2_ledger,
   mig2_redemptions, mig2_rewards, mig2_users` (all-text like loader staging)
   **or** reuse loader staging shape with schema prefix `mig2` to avoid clashing
   with `cmd/load`'s dropped `mig` schema (dropped in prod loads anyway).

**Phase 2 (FR-5, after phase 1 proves out):** Sync Apply for safe entities only
(upsert students/courses/campaigns/enrollments/sessions/checkins from the sync
report; conflicts skipped per INV-1). Ledger/redemptions delta stays report-only —
applying them to a live DB needs the hash-identity design in §6 and is explicitly
deferred; full-reload via `cmd/load` remains the ledger path.

**Intentionally unchanged:** existing import kinds/templates, points/redemption
exports, loader CLI behavior, legacy lake on disk (sync jobs write separate
per-job dirs), permissions model (no new flag — administrator only).

**Alternatives considered:**
- *Folder on server instead of zip download* — rejected for phase 1: prod may be
  multi-instance/containerised; a downloadable zip works everywhere and matches
  "upload through that page" (download here → upload there). Server folder remains
  only as the sync job's internal lake.
- *Live incremental ledger sync* — rejected for now (§6): no stable movement ID
  in the legacy export; hash identity over (student, campaign, course, timestamp,
  points, description) is feasible but fragile (timestamp precision, dup rows).
  Revisit only if dual-running becomes a hard requirement.
- *New permission flag* — rejected: administrator-only matches staff/audit pages;
  a new flag would need role-seed surgery for zero benefit.

## 6. Production and failure-mode deep dives

| Risk | Failure consequence | Protection / location | Verification | Residual risk |
|---|---|---|---|---|
| Sync applied over today's edits | Staff work in new system overwritten by stale legacy values | Watermark conflict rule (INV-1) in diff queries; conflicts listed, skipped on Apply | Fixture: edit student in new DB after sync snapshot → report shows conflict, Apply leaves row untouched | Clock skew: watermark uses DB `updated_at`, single source (Postgres clock) — accepted |
| Duplicate sync jobs | Two harvests interleave lake writes | Partial unique index `status='running'` (INV-4) + start-tx check | Integration: second POST while running → 409 | Worker goroutine per process; multi-instance deployment would need leader lock — documented single-instance assumption (matches login limiter) |
| Crash mid-sync / mid-apply | Partial lake or half-applied upload | Sync: per-file atomic write (tmp+rename), boot reconcile `running→failed`; Apply: one tx per entity + batch row finalized `failed` on interrupt (mig-0013 pattern) | Kill -9 during fixture sync/apply → restart → state consistent, re-run completes | Per-entity txs mean multi-entity apply is not atomic across entities — accepted, reported per entity |
| Corrupt/malicious zip upload | Schema pollution, zip bombs, path traversal | In-memory unzip with entry count/size caps, no path joins from entry names (names matched against allowlist), hash verification before staging (INV-3), 64 MiB cap | Handler tests: bad hash, traversal entry `../`, 10k-entry zip → 400, zero writes | CSV injection via fields is output-side only (exports) — spreadsheets opened by staff: existing `writeCSV` escaping rules apply |
| Legacy password leak via logs/errors | Credential compromise | Password only in config struct; client errors sanitized (no body echo); audit records actor+job, never credentials; secrets never serialized | Test captures logs during sync fixture, asserts password absent | Env var visible in process env to same-host operators — accepted (same as DATABASE_URL) |
| Legacy site changed shape / slow | Sync fails or reports garbage | Contract probes first (recordsTotal per endpoint vs report), per-endpoint failure → job `failed` with endpoint named; lake preserved for inspection | Fixture fake legacy server returning 500 on one endpoint → job failed, others' files intact | Legacy drift undetectable if shapes silently change values — mitigated by count assertions vs UI totals in report |
| Bundle from older schema version | Silent mis-map on apply | Manifest `schemaVersion` gate: only current version applies; mismatch → 400 with required version | Fixture bundle v999 → rejected | Version bumps require export+apply deployed together — noted in rollout §9 |

## 7. Ordered implementation phases

| Phase | Files / components | Specific change | Requirement / invariant | Done when |
|---|---|---|---|---|
| 0. Loader extraction | `internal/service/migration.go` (new), `cmd/load/main.go` (thin CLI over it), `cmd/load/main_test.go` | Move COPY/insert/balance logic from cmd/load into a service function operating on CSV readers + a `Querier`; cmd/load becomes flags+call. No behavior change | FR-3/FR-5 foundation; NFR-5 | Rehearsal load via CLI produces identical counts (28,062 ledger etc.); existing tests green |
| 1. Schema 0014 | `db/migrations/0014_migration_sync.*.sql`, `internal/store/migration.go` | Widen `import_batches.kind` (+`bundle`); create `sync_jobs`, `sync_state`, `mig2_*` staging (all-text, mirroring loader staging); partial unique index for running-job singleton | INV-4, FR-6 | `migrate up/down` clean on fresh + migrated DBs; store tests |
| 2. Export backend | `internal/service/migration.go` (ExportBundle), `internal/httpapi/admin_migration.go`, `wire_admin.go`, `web/src/shared/api/types.ts` | Range→per-entity CSVs (today default, Bangkok via `Config.BangkokLocation`) → zip in memory + manifest hashes; PermAdministrator; audit `migration.export` | FR-2, NFR-2 | Handler tests (403 non-admin, headers, hash-stable re-export); counts vs SQL fixture |
| 3. Upload backend | same files + `internal/xlsx` reuse for CSV parse where applicable | Zip validate (allowlist entries, caps, hashes) → stage `mig2_*` → diff classification (natural keys + watermark) → report; Apply via extracted loader core per-entity txs + `import_batches(kind=bundle)` | FR-3, INV-1/2/3 | Fixture bundle: bad-hash rejected 0 writes; good bundle applies with report==DB deltas; conflict fixture skipped |
| 4. Sync backend | `internal/service/legacysync.go`, config additions, worker goroutine + boot reconcile in `cmd/api` wiring | Go legacy client (login, DataTables POSTs, details, movements export) → per-job lake dir → transform classification port (reuse rules from `scripts/transform.py` §8 of doc 08) → diff report on job row. No live-DB writes in phase 1 | FR-4, INV-4, NFR-3/4 | Fake-legacy integration test: job completes, report counts == fixture delta; kill-mid-job → boot marks failed; second sync reports 0 new |
| 5. Page UI | `web/src/routes/admin-migration.tsx`, `web/src/app/router.tsx`, `web/src/app/shell.tsx`, `web/src/shared/api/*` | Cards: Export (range presets + download), Upload (picker → dry-run report table → Apply), Sync (button, progress poll, report, conflicts), History (jobs+batches). Sonner feedback; confirm dialog before Apply | FR-1..FR-6 | Vitest: render, 403-hidden nav for non-admin (mock me), upload→report→apply flow with mocked API; manual smoke vs local stack |
| 6. Sync Apply (phase 2) | `legacysync.go` apply path, diff queries | Upsert safe entities from latest completed sync report; conflicts skipped; ledger/redemptions report-only (full-reload guidance in UI copy) | FR-5, INV-1/2 | Fixture: apply after new-system edit → conflict preserved, others applied; ledger sum unchanged |

Dependencies: 0→3 (apply needs extracted loader), 1→2/3/4, 2+3→5 (UI needs API), 4→6.
Export (2) can ship before sync (4) if sequencing prefers.

## 8. Test matrix

| Case | Setup / stimulus | Expected outcome | Level | Coverage |
|---|---|---|---|---|
| Export permission | Teacher-role user calls export | 403, no audit export row | httpapi handler | FR-1, NFR-2 |
| Export range | Fixture DB rows across Bangkok midnight boundary | Only in-range rows; manifest hashes verify; re-export identical bytes | service + store (real DB) | FR-2 |
| Upload corrupt | Bundle with one flipped byte in a CSV | 400, zero target writes, batch not created | httpapi + service | INV-3 |
| Upload dry-run counts | Fixture bundle vs fixture DB (new/changed/conflict mix) | Report counts exact; DB unchanged after dry-run | integration (test DB) | FR-3, INV-1 |
| Apply conflict | Row edited in DB after watermark, older value in bundle | Row skipped + listed conflict; other rows applied; batch `completed` with failures list | integration | INV-1/2, FR-3 |
| Apply ledger rules | Bundle ledger rows incl. limit-1 campaign dup + zero-points row | Limit-1 dup quarantined (not inserted); zero row quarantined; balances == Σledger after | integration | INV-2, mig-0002/0006 constraints |
| Sync happy path | Fake legacy server (httptest) serving paged lists + details | Job completes; report new/changed == fixture delta; lake files present | service integration | FR-4 |
| Sync idempotence | Run sync twice against same fake | Second report: 0 new, 0 changed | service integration | FR-4 |
| Sync crash recovery | Kill worker mid-job (context cancel / process restart in test harness) | Job `failed` after boot reconcile; no partial target writes (phase 1 writes none) | integration | NFR-4 |
| Sync concurrency | POST sync twice concurrently | Second → 409; only one running job row | httpapi + DB index | INV-4 |
| Sync disabled | `OLD_SITE_*` unset → POST sync | 503 "not configured"; page button disabled with hint | handler + config | NFR-3 |
| Secret hygiene | Run sync fixture, capture logs + all JSON responses | Password substring nowhere | service test | NFR-3 |
| Regression | Existing import kinds + exports | Unchanged results (existing suite) | existing tests | NFR-5 |
| UI flow | Mocked API: export download, upload→report→apply, sync poll→report | Correct calls, CSRF header on mutations, Sonner outcomes | vitest | FR-1..FR-6 |

Traceability: FR-1→perm tests+UI; FR-2→export tests; FR-3→upload tests; FR-4→sync tests;
FR-5→apply tests (phase 2); FR-6→history assertions in upload/sync tests; INV-1..5 covered above.

## 9. Rollout and recovery

- **Deploy order:** migration 0014 (expand-only) → backend (page APIs; sync disabled until env set) → frontend. Old clients unaffected (additive routes).
- **Enable sync per environment:** set `OLD_SITE_BASE_URL/USERNAME/PASSWORD` + `DATA_DIR` only on the instance that should sync (prod twin for delta checks, or the migration workstation). Default unset = feature present but inert.
- **Data safety:** Upload/Sync-Apply never delete; worst case is wrong upserts — recovery is the pre-apply export bundle (FR-2) of the same range + audit `import_batches.failures`. Full-reload recovery remains `cmd/load` on a fresh DB (§8 of doc 08) with the pre-migration dump as last resort.
- **Telemetry:** audit actions `migration.export|upload|sync_run|sync_apply` (new constants in `auditlog.go`); job rows carry actor + counts; server logs carry job id + per-endpoint status only (no payloads, no secrets).
- **Rollback:** frontend route removal is cosmetic; backend endpoints can be disabled by unsetting `OLD_SITE_*` (sync) — export/upload remain safe to leave enabled (admin-only, read/append-only). Schema 0014 down-migration drops new tables; `import_batches` kind check revert requires no `bundle` rows (guard in down-migration note).

## 10. Open decisions and final gap review

| ID | Decision | Default recommendation (proceed unless you override) |
|---|---|---|
| OD-A | Sync Apply in v1 or report-only first? | **Report-only v1** (phases 0–5), Apply for safe entities in phase 6 after one real delta cycle is reviewed |
| OD-B | Export default range semantics | **Today Asia/Bangkok** for both created_at and updated_at (union), presets Today/Yesterday/7d/Custom |
| OD-C | Bundle size cap + media binaries | 64 MiB upload cap; media binaries **excluded** from default bundle (`media-index.csv` only) with include-media option later if prod transfer needs it (media is 727 MB of the 735 MB lake — binaries belong in dump/restore, not page uploads) |
| OD-D | Where does the sync lake live in prod? | `DATA_DIR/migration-lake/<jobId>/` on the app host filesystem; single-instance assumption documented (same caveat class as the in-memory login limiter) |
| OD-E | Should Upload accept the *legacy* lake layout (`harvest-lake/`)? | No — bundle format is the contract; legacy lake stays a CLI/workstation artifact (PII surface stays off the server) |

Gap review against the planner checklist: all writers/readers of touched state inspected
(imports, exports, ledger, config, audit, router/shell); concurrency handled via INV-4 +
per-entity txs; crash recovery via mig-0013 pattern; no invented endpoints/tables beyond
0014 (all new names declared above); no new infrastructure (no queue/cache/service split);
every P0 FR has ≥1 test row in §8. Unresolved blockers: none for phases 0–5; OD-A affects
phase 6 scope only.