// Package cmdutil is the shared bootstrap for the cmd/* binaries: config,
// pool and signal context, so each main stays a thin shell over run().
package cmdutil

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/warwick/checkin/internal/config"
)

// LoadConfig wraps config.Load. Callers that load a .env file keep doing
// so in their own main (godotenv autoload stays there), before calling
// LoadConfig.
func LoadConfig() (config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return config.Config{}, err
	}
	if cfg == nil {
		return config.Config{}, fmt.Errorf("config: Load returned no config")
	}
	return *cfg, nil
}

// OpenPool opens a default-configured pool for one-shot tools. The caller
// closes it. cmd/api and cmd/migrate keep their own tuned pool configs
// (PoolMaxConns/lifetimes and a single connection respectively).
func OpenPool(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	return pgxpool.New(ctx, cfg.DatabaseURL)
}

// SignalContext returns a context cancelled on SIGINT/SIGTERM.
func SignalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// LegacyEnv reads the old Warwick site credentials directly from the
// environment. It is a documented exception used only by cmd/harvest,
// which must run without the full application config.
func LegacyEnv() (baseURL, username, password string) {
	baseURL = strings.TrimRight(os.Getenv("OLD_SITE_BASE_URL"), "/")
	username = os.Getenv("OLD_SITE_USERNAME")
	password = os.Getenv("OLD_SITE_PASSWORD")
	return baseURL, username, password
}
