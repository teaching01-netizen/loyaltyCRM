// Command load migrates the harvested lake (derived CSVs from
// scripts/transform.py) into a freshly migrated target database, per
// docs/architecture/08-legacy-data-migration-plan.md section 9.
//
// Method: COPY derived CSVs into staging tables (schema mig, all-text), then
// set-based INSERT..SELECT into target tables in FK order inside ONE
// transaction. The staging DDL, specs and inserts live in internal/store
// (migrationload.go, extracted under doc 09 phase 0); this file is the thin
// CLI shell: flags, preconditions, the one-time staff password file, gates.
//
// Preconditions: DATABASE_URL points at an empty, fully migrated database
// (roles may hold the 3 seeded rows). Re-runs are restore-fresh + reload;
// the ledger's append-only trigger forbids patching by UPDATE/DELETE.
//
//	-derived harvest-lake/derived   input CSV directory
//	-dry-run                        stage + count, then ROLLBACK
//	-keep-staging                   keep schema mig after commit
package main

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/warwick/checkin/internal/cmdutil"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// Temp passwords come from service.GenerateTempPassword (144 bits,
// unbiased — SEC-011); this tool no longer mints its own weaker shape.

type csvRows struct {
	recs [][]string
	idx  int
}

func (r *csvRows) Next() bool { r.idx++; return r.idx < len(r.recs) }
func (r *csvRows) Values() ([]any, error) {
	row := r.recs[r.idx]
	out := make([]any, len(row))
	for i, v := range row {
		out[i] = v
	}
	return out, nil
}
func (r *csvRows) Err() error { return nil }

func readCSV(path string) (*csvRows, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(recs) > 0 {
		recs = recs[1:] // header
	}
	return &csvRows{recs: recs, idx: -1}, nil
}

func main() {
	if err := run(); err != nil {
		slog.Error("load failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	derived := flag.String("derived", "harvest-lake/derived", "input CSV directory")
	dryRun := flag.Bool("dry-run", false, "stage and count, then roll back")
	keep := flag.Bool("keep-staging", false, "keep schema mig after commit")
	mediaDir := flag.String("media", "harvest-lake/media", "media lake directory (manifest.jsonl + {id}.bin)")
	flag.Parse()

	cfg, err := cmdutil.LoadConfig()
	if err != nil {
		return err
	}
	ctx := context.Background()
	pool, err := cmdutil.OpenPool(ctx, cfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) // no-op after Commit

	// Precondition: target empty except seeded roles (shared with the
	// full-sync worker, doc 10 R1).
	if err := store.CheckFreshTarget(ctx, tx); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx, store.StagingDDL); err != nil {
		return fmt.Errorf("staging DDL: %w", err)
	}

	staged, err := store.StageDerivedCSV(ctx, tx, *derived)
	if err != nil {
		return err
	}
	for _, sp := range store.DerivedSpecs {
		slog.Info("staged", "file", sp.File, "rows", staged[sp.File])
	}

	creds, err := store.AssignTempPasswords(ctx, tx, service.GenerateTempPassword, service.HashPassword)
	if err != nil {
		return err
	}

	loaded, err := store.InsertFreshStaged(ctx, tx, service.NewPhoneCrypto(cfg.QRSecret), service.SanitizeRichText)
	if err != nil {
		return err
	}
	for _, st := range store.FreshInserts() {
		slog.Info("loaded", "name", st.Name, "rows", loaded[st.Name])
	}

	mediaLoaded, mediaSkipped, err := store.LoadMediaDir(ctx, tx, *mediaDir)
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(filepath.Join(*mediaDir, "manifest.jsonl")); statErr == nil {
		slog.Info("media loaded", "loaded", mediaLoaded, "skipped", mediaSkipped)
	} else {
		slog.Info("media: no manifest (skipping)", "dir", *mediaDir)
	}

	if err := store.ResetSequences(ctx, tx); err != nil {
		return err
	}

	// Gates (shared with the full-sync worker, doc 10 R1). The CLI keeps
	// its historical behaviour: negative balances abort; the variance is
	// printed. The ledger/balance sum check is a hard gate for rebuilds.
	gates, _, gerr := store.CheckFullSyncGates(ctx, tx)
	if gerr != nil {
		return gerr
	}
	balanceVariance := gates.BalanceVarianceVsOld
	slog.Info("gate balances", "negative", gates.NegativeBalances, "variance_vs_old_current", balanceVariance, "expected", "~99 drift")
	if gates.NegativeBalances > 0 {
		return errors.New("negative balances after recompute; rolling back")
	}

	if !*keep {
		if _, err := tx.Exec(ctx, "DROP SCHEMA mig CASCADE"); err != nil {
			return err
		}
	}

	if *dryRun {
		if err := tx.Rollback(ctx); err != nil {
			return err
		}
		slog.Info("DRY-RUN rolled back; target untouched")
		return nil
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	// Operator channel for temp passwords: 0600 file in the gitignored lake.
	pwPath := filepath.Join(*derived, "staff-temp-passwords.txt")
	var sb strings.Builder
	sb.WriteString("# Legacy migration: temporary staff passwords. Each account MUST change its password at first sign-in (enforced server-side). Delete this file after handing each password to its person. Generated " + time.Now().UTC().Format(time.RFC3339) + "\n")
	for _, c := range creds {
		sb.WriteString(c.Email + "\t" + c.Password + "\t" + c.ID + "\n")
	}
	if err := os.WriteFile(pwPath, []byte(sb.String()), 0o600); err != nil {
		return err
	}
	manifest := map[string]any{"loaded_at": time.Now().UTC().Format(time.RFC3339), "staged": staged, "staff_credentials": len(creds), "balance_variance_vs_old": balanceVariance}
	mb, _ := json.MarshalIndent(manifest, "", "  ")
	_ = os.WriteFile(filepath.Join(*derived, "load-manifest.json"), mb, 0o600)
	slog.Info("COMMIT done", "staff_temp_passwords_file", pwPath, "mode", "0600, gitignored")
	return nil
}
