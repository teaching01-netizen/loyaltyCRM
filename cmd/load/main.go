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
	"crypto/rand"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

func tempPassword() (string, error) {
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
	derived := flag.String("derived", "harvest-lake/derived", "input CSV directory")
	dryRun := flag.Bool("dry-run", false, "stage and count, then roll back")
	keep := flag.Bool("keep-staging", false, "keep schema mig after commit")
	mediaDir := flag.String("media", "harvest-lake/media", "media lake directory (manifest.jsonl + {id}.bin)")
	flag.Parse()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer tx.Rollback(ctx) // no-op after Commit

	// Precondition: target empty except seeded roles (shared with the
	// full-sync worker, doc 10 R1).
	if err := store.CheckFreshTarget(ctx, tx); err != nil {
		log.Fatal(err)
	}

	if _, err := tx.Exec(ctx, store.StagingDDL); err != nil {
		log.Fatalf("staging DDL: %v", err)
	}

	staged, err := store.StageDerivedCSV(ctx, tx, *derived)
	if err != nil {
		log.Fatal(err)
	}
	for _, sp := range store.DerivedSpecs {
		fmt.Printf("staged %-28s %d rows\n", sp.File, staged[sp.File])
	}

	creds, err := store.AssignTempPasswords(ctx, tx, tempPassword, service.HashPassword)
	if err != nil {
		log.Fatal(err)
	}

	loaded, err := store.InsertFreshStaged(ctx, tx)
	if err != nil {
		log.Fatal(err)
	}
	for _, st := range store.FreshInserts() {
		fmt.Printf("loaded %-20s %d rows\n", st.Name, loaded[st.Name])
	}

	mediaLoaded, mediaSkipped, err := store.LoadMediaDir(ctx, tx, *mediaDir)
	if err != nil {
		log.Fatal(err)
	}
	if _, statErr := os.Stat(filepath.Join(*mediaDir, "manifest.jsonl")); statErr == nil {
		fmt.Printf("media loaded=%d skipped=%d\n", mediaLoaded, mediaSkipped)
	} else {
		fmt.Printf("media: no manifest at %s (skipping)\n", *mediaDir)
	}

	if err := store.ResetSequences(ctx, tx); err != nil {
		log.Fatal(err)
	}

	// Gates (shared with the full-sync worker, doc 10 R1). The CLI keeps
	// its historical behaviour: negative balances abort; the variance is
	// printed. The ledger/balance sum check is a hard gate for rebuilds.
	gates, _, gerr := store.CheckFullSyncGates(ctx, tx)
	if gerr != nil {
		log.Fatal(gerr)
	}
	balanceVariance := gates.BalanceVarianceVsOld
	fmt.Printf("gate balances: negative=%d variance_vs_old_current=%d (expected ~99 drift)\n", gates.NegativeBalances, balanceVariance)
	if gates.NegativeBalances > 0 {
		log.Fatal("negative balances after recompute; rolling back")
	}

	if !*keep {
		if _, err := tx.Exec(ctx, "DROP SCHEMA mig CASCADE"); err != nil {
			log.Fatal(err)
		}
	}

	if *dryRun {
		if err := tx.Rollback(ctx); err != nil {
			log.Fatal(err)
		}
		fmt.Println("DRY-RUN rolled back; target untouched")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		log.Fatal(err)
	}

	// Operator channel for temp passwords: 0600 file in the gitignored lake.
	pwPath := filepath.Join(*derived, "staff-temp-passwords.txt")
	var sb strings.Builder
	sb.WriteString("# Legacy migration: temporary staff passwords (rotate on first use). Generated " + time.Now().UTC().Format(time.RFC3339) + "\n")
	for _, c := range creds {
		fmt.Fprintf(&sb, "%s\t%s\t%s\n", c.Email, c.Password, c.ID)
	}
	if err := os.WriteFile(pwPath, []byte(sb.String()), 0o600); err != nil {
		log.Fatal(err)
	}
	manifest := map[string]any{"loaded_at": time.Now().UTC().Format(time.RFC3339), "staged": staged, "staff_credentials": len(creds), "balance_variance_vs_old": balanceVariance}
	mb, _ := json.MarshalIndent(manifest, "", "  ")
	_ = os.WriteFile(filepath.Join(*derived, "load-manifest.json"), mb, 0o600)
	fmt.Printf("COMMIT done. staff temp passwords -> %s (0600, gitignored)\n", pwPath)
}
