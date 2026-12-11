// Command reconcile reports every student whose cached balance disagrees with the
// ledger, and with -fix rebuilds those caches. The ledger is never touched: it
// is the truth, and the balance is the cache.
package main

import (
	"context"
	"flag"
	"log/slog"
	"os"

	_ "github.com/joho/godotenv/autoload"

	"github.com/warwick/checkin/internal/cmdutil"
	"github.com/warwick/checkin/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("reconcile failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	fix := flag.Bool("fix", false, "rebuild the disagreeing balances from the ledger")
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

	points := store.NewPoints(pool)

	drift, err := points.DriftRows(ctx)
	if err != nil {
		return err
	}

	if len(drift) == 0 {
		slog.Info("no drift: every balance equals its ledger")
		return nil
	}

	for _, d := range drift {
		slog.Info("drift", "wcode", d.WCode, "cached", d.Cached, "ledger", d.Ledger)
	}

	if !*fix {
		slog.Info("students disagree", "count", len(drift), "hint", "run with -fix to rebuild them")
		return nil
	}

	n, err := points.RebalanceAll(ctx)
	if err != nil {
		return err
	}
	slog.Info("rebuilt balances", "count", n)
	return nil
}
