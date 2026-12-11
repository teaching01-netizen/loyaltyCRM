# clean2026 — frozen contracts (Wave 0)

Frozen before Wave 1 dispatch. Changing any of these mid-wave requires orchestrator
approval and a note in the affected task branches. Plan:
docs/superpowers/plans/2026-12-11-backend-cleanup-parallel-plan.md

## C1 Legacy seam (facade approach — no httpapi change in Wave 2)

- service/migration.go STAYS in package service and becomes a thin facade:
  type Migration struct { backend Backend }; methods delegate 1:1.
- New in service: type Backend interface with exactly these methods (signatures copied
  verbatim from today's *Migration receiver methods in service/migration.go):
  ExportBundle, StageBundle, ApplyBundle, StartSync, StartFullSync, GetSyncJob,
  ApplySync, Jobs, SyncConfigured, FullSyncConfigured.
- DTO/types MigrationConfig, BundleManifest, UploadReportView, ApplyResultView,
  JobHistoryView and helpers on MigrationConfig stay in package service
  (internal/legacy imports service for them; service never imports legacy — no cycle).
- internal/legacy exposes: func New(db *store.Store, cfg service.MigrationConfig) *Legacy
  where *Legacy implements service.Backend.
- cmd/api/main.go wiring (orchestrator G4 micro-commit after legacy-extract):
  service.NewMigrationFront(legacy.New(db, cfg)) or equivalent constructor change in
  service/migration.go; Legacy task must keep a constructor the orchestrator can wire
  without touching httpapi.
- Consequence: httpapi/admin_migration.go, wire_migration.go, server.go are NOT touched
  by legacy-extract in Wave 2 (server.go stays Wave-3 admin-split property).
  admin_migration.go stays in httpapi; it already only calls *service.Migration methods.

## C2 cmdutil (new internal/cmdutil)

- LoadConfig() (config.Config, error) — wraps config.Load; godotenv autoload stays in cmd mains.
- OpenPool(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) —
  pgxpool.New(ctx, cfg.DatabaseURL); caller closes.
- SignalContext() (context.Context, context.CancelFunc) — signal.NotifyContext
  with os.Interrupt + SIGTERM. api main keeps its existing graceful-shutdown shape but
  sources ctx from here.
- LegacyEnv() (baseURL, username, password string) — direct OLD_SITE_* env read;
  documented exception, used only by cmd/harvest.
- Per-tool flags stay per-tool. log.Fatal is banned in cmd after this wave:
  main() calls run() error and exits non-zero with one slog.Error line.

## C3 testdb (new internal/testdb)

- Open(t *testing.T) *pgxpool.Pool: t.Helper(); if TEST_DATABASE_URL == "" →
  t.Skip("TEST_DATABASE_URL not set"); else pool, t.Cleanup(pool.Close).
- Require(t *testing.T) *pgxpool.Pool: same but t.Fatalf when unset (CI mode).
- Tests that need *store.Store build it from Open's pool exactly as today.

## C4 Repo-interface convention (Wave 3, recorded now)

- Consumer-side interfaces live in package service, named for the consumer role
  (e.g. type LedgerWriter interface), one per service struct field group.
- Store keeps concrete types; constructors keep returning concretes; main wires once.
- store.Pool() unexported in Wave 3 (pool-dip). Waves 1–2 may still use Pool().
- Injected clock `now func() time.Time` pattern (already used) is the model; legacy
  code gains clock/HTTP-doer injection inside internal/legacy (Wave 2), not via service.

## Authz decision (Wave 1, authz-p0)

- POST /students/{id}/adjustments → domain.PermPoint (also covers AdjustByPreset).
- GET /students/{id}/ledger and ledger.csv → domain.PermPoint.
- Room-adjacent session routes (sessions/*, awards, correct, checkins, absences,
  GET /students list) stay "" — session-scoped staff actions, decision recorded here.
- routes_test.go gains an allowlist: every staff route with perm "" must be listed
  with a one-line reason; unlisted "" route fails the test.