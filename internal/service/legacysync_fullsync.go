package service

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	gopath "path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Full-sync rebuild (doc 10 appendix A): harvest 100% of legacy fast,
// transform, and load into a SEPARATE EMPTY target database in one
// transaction. The live database is never written except sync_jobs +
// audit (INV-R1); cutover is manual (INV-R6).

func tempStaffPassword() (string, error) {
	const alphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789!#"
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i, v := range b {
		b[i] = alphabet[int(v)%len(alphabet)]
	}
	return string(b), nil
}

// FullSyncConfigured is on Migration (migration.go); this file owns the
// rebuild worker.

func openTargetPool(ctx context.Context, dsn string) (*pgxpool.Pool, string, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, "", err
	}
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, "", err
	}
	var name string
	if err := pool.QueryRow(ctx, "select current_database()").Scan(&name); err != nil {
		pool.Close()
		return nil, "", err
	}
	return pool, name, nil
}

// StartFullSync opens a fullsync job after synchronous preflight: legacy
// configured, target configured, target != live (503s until then).
func (m *Migration) StartFullSync(ctx context.Context, actorID uuid.UUID) (int64, error) {
	if !m.SyncConfigured() {
		return 0, errs.ServiceUnavailable("Legacy sync is not configured on this server (OLD_SITE_* env is unset).")
	}
	if !m.FullSyncConfigured() {
		return 0, errs.ServiceUnavailable("Full sync is not configured on this server (FULL_SYNC_TARGET_DATABASE_URL is unset).")
	}
	// Same-database guard (INV-R3) before any job row exists.
	liveName, err := m.db.CurrentDatabaseName(ctx)
	if err != nil {
		return 0, errs.Internal(err)
	}
	pool, targetName, err := openTargetPool(ctx, m.cfg.FullSyncTargetDatabaseURL)
	if err != nil {
		return 0, errs.ServiceUnavailable("The full-sync target database is unreachable.")
	}
	pool.Close()
	if targetName == liveName {
		return 0, errs.ServiceUnavailable("The full-sync target database must be a different database from the live one.")
	}
	lakeDir := m.syncLakeDir(uuid.NewString())
	jobID, err := m.db.CreateSyncJob(ctx, "fullsync", &actorID, lakeDir)
	if err != nil {
		if err == storeErrSyncRunning {
			return 0, errs.Conflict("A sync is already running.")
		}
		return 0, errs.Internal(err)
	}
	started := time.Now().UTC()
	go m.runFullSyncJob(jobID, lakeDir, started)
	return jobID, nil
}

func (m *Migration) runFullSyncJob(jobID int64, lakeDir string, started time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()
	credsPath := gopath.Join(lakeDir, "derived", "staff-temp-passwords.txt")
	committed := false
	fail := func(stage string, err error) {
		if !committed {
			_ = os.Remove(credsPath) // INV-R4: file exists iff committed
		}
		_ = m.db.UpdateSyncJob(ctx, jobID, "failed", stage, nil, truncateStr(err.Error(), 500), true)
	}
	defer func() {
		if r := recover(); r != nil {
			fail("failed", fmt.Errorf("full sync panicked: %v", r))
		}
	}()
	var progMu sync.Mutex
	var lastProg time.Time
	progress := func(stage string) {
		progMu.Lock()
		defer progMu.Unlock()
		now := time.Now()
		if now.Sub(lastProg) < 2*time.Second && lastProg != (time.Time{}) {
			return
		}
		lastProg = now
		_ = m.db.UpdateSyncJob(ctx, jobID, "running", stage, nil, "", false)
	}

	// 1. Preflight: migrate the target, same-DB guard, fresh-target check.
	progress("preflight: migrating target database")
	if err := store.RunMigrationsUp(ctx, m.cfg.FullSyncTargetDatabaseURL); err != nil {
		fail("preflight", fmt.Errorf("migrate target: %w", err))
		return
	}
	pool, targetName, err := openTargetPool(ctx, m.cfg.FullSyncTargetDatabaseURL)
	if err != nil {
		fail("preflight", fmt.Errorf("open target: %w", err))
		return
	}
	defer pool.Close()
	liveName, err := m.db.CurrentDatabaseName(ctx)
	if err != nil {
		fail("preflight", err)
		return
	}
	if targetName == liveName {
		fail("preflight", fmt.Errorf("target database is the live database (%s)", targetName))
		return
	}
	if err := store.CheckFreshTarget(ctx, pool); err != nil {
		fail("preflight", err)
		return
	}
	// 2. Harvest: lists -> movements -> details (force-fresh) -> media.
	client, err := newLegacyClient(m.cfg)
	if err != nil {
		fail("starting", err)
		return
	}
	if err := mkdirAll0700(lakeDir); err != nil {
		fail("starting", err)
		return
	}
	progress("logging in")
	if err := client.login(ctx); err != nil {
		fail("logging in", err)
		return
	}
	if err := client.resolveSessionUserID(ctx); err != nil {
		fail("resolving session", err)
		return
	}
	cache, err := loadLegacyCache(m.legacyCacheDir())
	if err != nil {
		fail("starting", err)
		return
	}
	progress("harvesting lists")
	if err := client.harvestListsCached(ctx, lakeDir, progress, cache); err != nil {
		fail("harvesting lists", err)
		return
	}
	_ = cache.save()
	progress("harvesting movements")
	if _, err := client.harvestMovementsCached(ctx, lakeDir, cache, time.Time{}, time.Time{}, true); err != nil {
		fail("harvesting movements", err)
		return
	}
	progress("harvesting details")
	if err := client.harvestDetailsMode(ctx, lakeDir, progress, cache, "full"); err != nil {
		fail("harvesting details", err)
		return
	}
	progress("harvesting media")
	if err := client.harvestMedia(ctx, lakeDir, m.legacyCacheDir(), progress); err != nil {
		fail("harvesting media", err)
		return
	}

	// 3. Transform.
	progress("transforming")
	manifestHash, err := transformLake(ctx, lakeDir, m.cfg.Bangkok)
	if err != nil {
		fail("transforming", err)
		return
	}
	derivedDir := gopath.Join(lakeDir, "derived")

	// 4. Load into the target in ONE transaction.
	progress("loading into target database")
	tx, err := pool.Begin(ctx)
	if err != nil {
		fail("loading", err)
		return
	}
	defer tx.Rollback(ctx) // no-op after commit
	rollback := func(stage string, err error) {
		_ = tx.Rollback(ctx)
		fail(stage, err)
	}
	if _, err := tx.Exec(ctx, store.StagingDDL); err != nil {
		rollback("loading", fmt.Errorf("staging DDL: %w", err))
		return
	}
	if _, err := store.StageDerivedCSV(ctx, tx, derivedDir); err != nil {
		rollback("loading", err)
		return
	}
	creds, err := store.AssignTempPasswords(ctx, tx, tempStaffPassword, HashPassword)
	if err != nil {
		rollback("loading", err)
		return
	}
	loaded, err := store.InsertFreshStaged(ctx, tx)
	if err != nil {
		rollback("loading", err)
		return
	}
	mediaLoaded, mediaSkipped, err := store.LoadMediaDir(ctx, tx, gopath.Join(lakeDir, "media"))
	if err != nil {
		rollback("loading", err)
		return
	}
	if err := store.ResetSequences(ctx, tx); err != nil {
		rollback("loading", err)
		return
	}
	gates, hardFail, err := store.CheckFullSyncGates(ctx, tx)
	if err != nil {
		rollback("gates", err)
		return
	}
	if hardFail {
		rollback("gates", fmt.Errorf("gate failed: negative=%d ledger_match=%v", gates.NegativeBalances, gates.LedgerBalanceMatch))
		return
	}
	if err := store.SetWatermarkTx(ctx, tx, started, manifestHash); err != nil {
		rollback("loading", err)
		return
	}
	if _, err := tx.Exec(ctx, "DROP SCHEMA mig CASCADE"); err != nil {
		rollback("loading", err)
		return
	}
	// Credentials file pre-commit (INV-R4): deleted by fail() on rollback.
	var sb strings.Builder
	sb.WriteString("# Legacy migration: temporary staff passwords (rotate on first use). Generated " + time.Now().UTC().Format(time.RFC3339) + "\n")
	for _, c := range creds {
		fmt.Fprintf(&sb, "%s\t%s\t%s\n", c.Email, c.Password, c.ID)
	}
	if err := os.WriteFile(credsPath, []byte(sb.String()), 0o600); err != nil {
		rollback("loading", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		_ = os.Remove(credsPath)
		fail("loading", err)
		return
	}
	committed = true

	// 5. Report.
	entities := make([]EntityDiffView, 0, len(store.FreshInserts()))
	for _, st := range store.FreshInserts() {
		entities = append(entities, EntityDiffView{Entity: st.Name, Total: loaded[st.Name]})
	}
	quarantine := readQuarantineSamples(gopath.Join(derivedDir, "quarantine.jsonl"), 50)
	hv := client.stats.view(time.Since(started))
	summary := fmt.Sprintf("rebuilt into %s: %d staff credentials · media %d loaded / %d skipped · gates negative=%d ledger_match=%v variance_vs_old=%d · %s · credentials %s",
		targetName, len(creds), mediaLoaded, mediaSkipped, gates.NegativeBalances, gates.LedgerBalanceMatch, gates.BalanceVarianceVsOld, client.stats.summary(), credsPath)
	report := SyncReportView{Entities: entities, Quarantine: quarantine, Summary: summary, Harvest: &hv}
	if err := m.db.UpdateSyncJob(ctx, jobID, "completed", "completed", report, "", true); err != nil {
		fail("reporting", err)
		return
	}
	if job, jerr := m.db.GetSyncJob(ctx, jobID); jerr == nil && job.ActorID != nil {
		_ = m.db.InTx(ctx, func(tx pgx.Tx) error {
			return note(ctx, tx, job.ActorID, ActMigrationFullSync, "migration", fmt.Sprint(jobID), nil,
				map[string]any{"target_database": targetName, "manifest_hash": manifestHash, "credentials": len(creds)})
		})
	}
}

func readQuarantineSamples(path string, limit int) []QuarantineView {
	data, err := readFileBytes(path)
	if err != nil {
		return nil
	}
	var out []QuarantineView
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" || len(out) >= limit {
			continue
		}
		var q quarantineEntry
		if json.Unmarshal([]byte(line), &q) != nil {
			continue
		}
		out = append(out, QuarantineView{Entity: q.Entity, Key: q.Key, Reason: q.Reason})
	}
	return out
}
