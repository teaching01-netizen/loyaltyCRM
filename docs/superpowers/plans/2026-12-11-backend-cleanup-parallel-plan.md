# Backend clean-code cleanup — parallel execution plan

Date: 2026-12-11 · Run ID: clean2026 · Classification: L (multi-surface; audit done, write-heavy cleanup)
Source audit: backend/codebase-design audit of 2026-12-11 (3 parallel read-only scouts + orchestrator verification).

## Gate G0 — baseline blocker (must resolve before any worktree)

The audit findings reference the working tree, which is heavily dirty vs HEAD 2fb2db9 —
several audited files are untracked (internal/service/legacysync_transform.go, internal/xlsx/,
migrations 0011–0015). A worktree branched from HEAD would not contain the code being cleaned.

Required pre-flight (user decision, one of):

- A (recommended): checkpoint-commit the current tree onto pa/clean2026/baseline.
  RUN_BASE_SHA = that commit. User's main checkout untouched afterwards.
- B: user commits themselves, then orchestrator branches from the result.
- C: abandon worktrees; run all tasks serially in-place (slower, still valid).

Hard rules: never stash/reset/clean the user's checkout; no `worktree add -B` / `--force`;
integration happens only in the orchestrator-owned integration worktree.

Also record at G0: go vet currently fails in the audit sandbox on module-cache downloads
(not a code verdict). Verify vet/test run on the executing machine before Wave 1;
if not, fix the environment first — every worker gate depends on it.

## Frozen contracts (Wave 0, orchestrator serial, before Wave 1 dispatch)

One short doc (docs/superpowers/plans/2026-12-11-cleanup-contracts.md) freezing:

- C1 Legacy seam: interface in service (working name Migration) with exactly the methods
  httpapi/admin_migration.go calls today (export, upload, apply, sync start/status/apply,
  full-sync, jobs list). internal/legacy implements it; legacy imports no service/httpapi.
- C2 cmdutil: cmdutil.LoadConfig() (config.Config, error), cmdutil.OpenPool(ctx, cfg),
  cmdutil.SignalContext(). Harvest's OLD_SITE_* vars get a documented loader in cmdutil,
  not config.Load.
- C3 testdb: internal/testdb: Open(t) *pgxpool.Pool (skips when TEST_DATABASE_URL unset —
  local default) and Require(t) (fails when unset — CI).
- C4 repo-interface convention (for Wave 3): consumer-side interfaces live in service;
  store types stay concrete; main wires repos once and passes them in; store.Pool()
  becomes unexported in Wave 3 (not before — Waves 1–2 still use it).

## Task graph

Max 3 concurrent writers. Every task: exclusive owned paths, go vet + targeted tests as
its gate, one focused commit per task branch. Dependencies mean "branch from the
integrated SHA that contains the dependency", recorded per task as TASK_BASE_SHA.

### Wave 1 (parallel ×3, all from RUN_BASE_SHA)

- authz-p0 — Owned: internal/httpapi/routes.go, internal/httpapi/routes_test.go.
  Acceptance: PermPoint on POST /students/{id}/adjustments + student ledger/CSV reads
  (decision: reads gated; rooms/awards stay session-only); allowlist test enumerating
  every ""-perm staff mutation (23 today) so new ungated routes fail CI.
  Validation: go test ./internal/httpapi/...
- config-env — Owned: internal/config/config.go, config_test.go, fast_harvest_test.go.
  Acceptance: APP_ENV allowlist {dev,staging,prod} (invalid rejected; unset = dev,
  documented); json:"-" on DatabaseURL/QRSecret; prod cookie/QR-secret behavior unchanged.
  Validation: go test ./internal/config/...
- testdb — Owned: NEW internal/testdb/; adopt in httpapi/{student_csrf,csrf_refresh}_test.go,
  service/{parity,award_race,student_session}_test.go, store/courses_session_test.go.
  Acceptance: zero hand-rolled TEST_DATABASE_URL+pool+skip in owned files; Require used
  where CI sets the var. Forbidden: routes_test.go (authz-p0), migration/legacy tests (Wave 2).

### Wave 2 (parallel ×3, branched from integrated Wave-1 SHA)

- cmdutil — Depends C2 + Wave-1 config. Owned: NEW internal/cmdutil/;
  cmd/{api,migrate,seed,load,reconcile,harvest}/main.go (exclusive this wave).
  Acceptance: all entrypoints via cmdutil (config, pool, signal ctx); seed prints no
  passwords; harvest/load run() returns error, no log.Fatal.
- legacy-extract — Depends C1. Owned: NEW internal/legacy/**; move/delete
  service/legacysync*.go, service/migration*.go, store/migration*.go,
  httpapi/{admin_migration,wire_migration}.go + their tests (incl. testdb adoption in the
  6 leftover DB-test files: httpapi/migration*_test.go, service/migration_*_test.go,
  service/legacysync_fullsync_test.go, store/migrationload_copy_test.go).
  Acceptance: service depends on C1 interface only; transformLake split at §7.x seams;
  one jobRunner for sync+full-sync; mediaManifestMu → instance state; spike test behind
  spike build tag. Forbidden: cmd/api/main.go, routes.go (wiring = orchestrator
  micro-commit at G4). Split fallback if it balloons: move legacysync* first, migration* second.
- errdiscipline — Owned: non-legacy service/*.go (admin, attendance*, auth, capability,
  catalog, ledger, points, rewards, student, ...), non-migration store/*.go,
  internal/errs/errs.go, internal/httpapi/{respond,server}.go (error-mapping parts).
  Acceptance: 0 non-best-effort `_ =` (best-effort via one logContinue helper);
  0 `err == ErrNoRows` (→ errors.Is / store.IsNotFound); ServiceUnavailable gets own code;
  405 sets Allow. Forbidden: all legacy/migration files (Wave-2 sibling owns).

### Wave 3 (parallel ×2, branched from integrated Wave-2 SHA)

- pool-dip — Depends C4 + Wave 2. Owned: internal/store/store.go (unexport Pool()),
  non-legacy + NON-admin service constructors, service/attendance_room.go (qr_rotations
  SQL → store), cmd/api/main.go wiring lines, service/login_limiter.go.
  Acceptance: repos constructed once in main, injected; no db.Pool() in service; pgx.Tx
  gone from service signatures except via injected tx-runner; login limiter
  reserve-all-or-none (auth.go/capability.go call sites owned here this wave).
  Forbidden: service/admin*.go, store/admin*.go, httpapi/server.go (admin-split owns).
- admin-split — Depends Wave 2. Owned: service/{admin,admin_staff}.go,
  store/{admin,admin_staff}.go, httpapi/{server,admin,admin_staff,wire_admin}.go.
  Acceptance: Admin split by aggregate (courses/campaigns/students+staff); validation →
  domain (ValidWCode single source; SQL keeps pointer comment); httpapi deps grouped per
  route-family with small consumer interfaces. Forbidden: store/store.go, cmd/.

Their file sets are disjoint by construction — re-check diffs before dispatch (G2).

### Wave 4 (single writer + orchestrator)

- observability — Depends Waves 2+3 integrated. Owned: logger injection across
  service/legacy constructors, internal/legacy/** job runner, cmd/{harvest,load} via cmdutil.
  Acceptance: slog in migration job runner (fail cause logged incl. formerly-swallowed
  updates); 0 log.Fatal / fmt.Print in cmd; service/store log via injected logger only.
  Serial because signatures change across many files.

Polish (dead vars, quar/attL naming, magic literals) is NOT a separate task: each task's
acceptance includes "leave owned files clean". collect[T] scan helper only if pool-dip
already touches those store files heavily; otherwise deferred (no gold-plating).

## Worktrees & branches

- integration: branch pa/clean2026/integration, worktree ../pa-clean2026-integration
- per task: branch pa/clean2026/<task>, worktree ../pa-clean2026-<task>
  (Wave 1 from RUN_BASE_SHA; Waves 2–4 from latest verified integration SHA)
- Verify each worktree root + branch + clean status before dispatch; all worker edits use
  absolute paths inside their own worktree. If the runtime cannot bind a worker to its
  worktree, downgrade to serial (Gate G2 fallback) — never parallel-write unisolated.

## Worker contract (every task)

TASK <id> · GOAL · TASK_BASE_SHA · WORKTREE_ABS · BRANCH pa/clean2026/<id>
OWNED_PATHS / READ_ONLY_PATHS / FORBIDDEN_PATHS / FROZEN_INTERFACES (C1–C4 as applicable)
ACCEPTANCE: task row above. TEST_COMMANDS: go vet ./... ; go test ./<pkg>/...
RULES: verify worktree/branch/clean first · edit only owned paths (absolute) ·
no merge/push/agent-spawning · commit only owned changes, focused message ·
ambiguous-or-blocked ⇒ STOP, report BLOCKED.
RETURN: status=SUBMITTED|BLOCKED|FAILED, head_sha, changed_paths, test results+exit codes, risks.

## Gates

- G3 per task: diff vs TASK_BASE_SHA = owned paths only; tests actually run (DB-gated:
  run with TEST_DATABASE_URL — a skip is SKIPPED, never PASS); orchestrator re-runs key checks.
- G4 per integration: merge one task at a time into pa/clean2026/integration, vet+test
  after each. cmd/api/main.go legacy wiring = orchestrator micro-commit right after
  legacy-extract integrates. Regression ⇒ stop merging, fix centrally or rework owner (max 2).
- G5 final: go vet ./...; go test -race ./... (with TEST_DATABASE_URL); migration up/down
  smoke 0011–0015 on scratch DB; route-contract test green; ledger reconciliation = 0 rows.

## Risks

- Baseline commit (G0) is the single point of failure — wrong base invalidates every branch.
- legacy-extract is largest; split fallback defined in Wave 2.
- DB verification may be unavailable in some environments — gates report SKIPPED;
  Wave 1 testdb makes that visible instead of silent.
- pool-dip / admin-split parallel only due to disjoint file sets; re-verify at G2.