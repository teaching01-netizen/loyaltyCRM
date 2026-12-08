// Command reconcile reports every student whose cached balance disagrees with the
// ledger, and with -fix rebuilds those caches. The ledger is never touched: it
// is the truth, and the balance is the cache.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/joho/godotenv/autoload"

	"github.com/warwick/checkin/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "reconcile: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	fix := flag.Bool("fix", false, "rebuild the disagreeing balances from the ledger")
	flag.Parse()

	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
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
		fmt.Println("no drift: every balance equals its ledger")
		return nil
	}

	for _, d := range drift {
		fmt.Printf("%s cached %d ledger %d\n", d.WCode, d.Cached, d.Ledger)
	}

	if !*fix {
		fmt.Printf("%d students disagree. Run with -fix to rebuild them.\n", len(drift))
		return nil
	}

	n, err := points.RebalanceAll(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("rebuilt %d balances from the ledger\n", n)
	return nil
}
