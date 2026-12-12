package legacy

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	gopath "path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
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
func (m *Legacy) StartFullSync(ctx context.Context, actorID uuid.UUID) (int64, error) {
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
	jobID, owner, err := m.db.CreateSyncJobOwned(ctx, "fullsync", &actorID, lakeDir)
	if err != nil {
		if err == storeErrSyncRunning {
			return 0, errs.Conflict("A sync is already running.")
		}
		return 0, errs.Internal(err)
	}
	started := m.now().UTC()
	go m.runFullSyncJob(jobID, owner, lakeDir, started)
	return jobID, nil
}

func (m *Legacy) runFullSyncJob(jobID int64, owner, lakeDir string, started time.Time) {
	credsPath := gopath.Join(lakeDir, "derived", "staff-temp-passwords.txt")
	committed := false
	r := &jobRunner{m: m, kind: "fullsync", jobID: jobID, owner: owner, timeout: 60 * time.Minute, panicPrefix: "full sync panicked", onFail: func() {
		if !committed {
			// INV-R4: file exists iff committed. A failed removal leaves
			// temp credentials on disk, so log loudly (the job is failing).
			if err := os.Remove(credsPath); err != nil && !os.IsNotExist(err) {
				m.logger().Error("full-sync credentials file removal failed", "job_id", jobID, "path", credsPath, "err", err)
			}
		}
	}}
	r.run(func(ctx context.Context) {
		fail := func(stage string, err error) { r.fail(ctx, stage, err) }
		progress := func(stage string) { r.progress(ctx, stage) }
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
		client, err := m.newClient()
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
		cache.log = m.logger()
		progress("harvesting lists")
		if err := client.harvestListsCached(ctx, lakeDir, progress, cache); err != nil {
			fail("harvesting lists", err)
			return
		}
		// Best-effort: the cache is re-derivable from the legacy site, so a
		// failed save costs the next run extra downloads, not correctness.
		if err := cache.save(); err != nil {
			m.logger().Warn("legacy cache save failed; continuing (cache is re-derivable)", "err", err)
		}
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
		manifestHash, err := m.transformLake(ctx, lakeDir, m.cfg.Bangkok)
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
			_ = tx.Rollback(ctx) // benign: the pool recycles/discards the connection; err is the real failure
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
		creds, err := store.AssignTempPasswords(ctx, tx, tempStaffPassword, service.HashPassword)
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
		sb.WriteString("# Legacy migration: temporary staff passwords (rotate on first use). Generated " + m.now().UTC().Format(time.RFC3339) + "\n")
		for _, c := range creds {
			fmt.Fprintf(&sb, "%s\t%s\t%s\n", c.Email, c.Password, c.ID)
		}
		if err := os.WriteFile(credsPath, []byte(sb.String()), 0o600); err != nil {
			rollback("loading", err)
			return
		}
		// S19 publication fencing: a replaced owner must not commit the
		// rebuilt target. Re-check the live-DB lease immediately before
		// the target transaction commits; loss rolls back via rollback.
		if owner != "" {
			live, lerr := m.db.SyncJobLeaseLive(ctx, jobID, owner)
			if lerr != nil {
				rollback("loading", fmt.Errorf("check sync lease: %w", lerr))
				return
			}
			if !live {
				rollback("loading", fmt.Errorf("%w: sync job %d", store.ErrSyncJobFenced, jobID))
				return
			}
		}
		if err := tx.Commit(ctx); err != nil {
			// INV-R4 cleanup (not committed): a lingering file is logged
			// loudly; the job fails below regardless.
			if rerr := os.Remove(credsPath); rerr != nil && !os.IsNotExist(rerr) {
				m.logger().Error("full-sync credentials file removal failed after commit error", "job_id", jobID, "path", credsPath, "err", rerr)
			}
			fail("loading", err)
			return
		}
		committed = true

		// 5. Report.
		entities := make([]service.EntityDiffView, 0, len(store.FreshInserts()))
		for _, st := range store.FreshInserts() {
			entities = append(entities, service.EntityDiffView{Entity: st.Name, Total: loaded[st.Name]})
		}
		quarantine := readQuarantineSamples(gopath.Join(derivedDir, "quarantine.jsonl"), 50)
		hv := client.stats.view(time.Since(started))
		summary := fmt.Sprintf("rebuilt into %s: %d staff credentials · media %d loaded / %d skipped · gates negative=%d ledger_match=%v variance_vs_old=%d · %s · credentials %s",
			targetName, len(creds), mediaLoaded, mediaSkipped, gates.NegativeBalances, gates.LedgerBalanceMatch, gates.BalanceVarianceVsOld, client.stats.summary(), credsPath)
		report := service.SyncReportView{Entities: entities, Quarantine: quarantine, Summary: summary, Harvest: &hv}
		// Audit before marking completed (the target tx is already
		// committed, so an audit failure marks this job failed loudly
		// rather than leaving an unaudited completion on record).
		job, jerr := m.db.GetSyncJob(ctx, jobID)
		if jerr != nil {
			fail("reporting", fmt.Errorf("read sync job for audit: %w", jerr))
			return
		}
		if job.ActorID != nil {
			if err := m.db.InTx(ctx, func(tx store.Querier) error {
				if owner != "" {
					live, lerr := m.db.SyncJobLeaseLive(ctx, jobID, owner)
					if lerr != nil {
						return fmt.Errorf("check sync lease: %w", lerr)
					}
					if !live {
						return fmt.Errorf("%w: sync job %d", store.ErrSyncJobFenced, jobID)
					}
				}
				return noteAudit(ctx, tx, job.ActorID, service.ActMigrationFullSync, "migration", fmt.Sprint(jobID), nil,
					map[string]any{"target_database": targetName, "manifest_hash": manifestHash, "credentials": len(creds)})
			}); err != nil {
				fail("reporting", fmt.Errorf("write full-sync audit: %w", err))
				return
			}
		}
		if err := m.db.UpdateSyncJobOwned(ctx, jobID, owner, "completed", "completed", report, "", true); err != nil {
			fail("reporting", err)
			return
		}
		m.logger().Info("legacy full-sync job completed", "job_id", jobID, "entities", len(entities), "credentials", len(creds), "media_loaded", mediaLoaded, "media_skipped", mediaSkipped)
	})
}

func readQuarantineSamples(path string, limit int) []service.QuarantineView {
	data, err := readFileBytes(path)
	if err != nil {
		return nil
	}
	var out []service.QuarantineView
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" || len(out) >= limit {
			continue
		}
		var q quarantineEntry
		if json.Unmarshal([]byte(line), &q) != nil {
			continue
		}
		out = append(out, service.QuarantineView{Entity: q.Entity, Key: q.Key, Reason: q.Reason})
	}
	return out
}
