// Command api is the one binary: HTTP, SSE and the built single-page app.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"

	"github.com/warwick/checkin/internal/config"
	"github.com/warwick/checkin/internal/httpapi"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/realtime"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "api: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	started := time.Now()

	// .env is a developer convenience; the environment always wins.
	_ = godotenv.Load(".env")

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	level := slog.LevelInfo
	if cfg.IsDev() {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	if cfg.IsDev() {
		log = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: level}))
	}
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database url: %w", err)
	}
	poolCfg.MaxConns = 10
	poolCfg.MinConns = 1
	poolCfg.MaxConnLifetime = time.Hour
	poolCfg.MaxConnIdleTime = 15 * time.Minute
	poolCfg.HealthCheckPeriod = 30 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer pool.Close()

	pingCtx, cancelPing := context.WithTimeout(ctx, 5*time.Second)
	defer cancelPing()
	if err := pool.Ping(pingCtx); err != nil {
		return fmt.Errorf("database unreachable: %w", err)
	}

	db := store.New(pool)
	hub := realtime.NewHub()
	defer hub.CloseAll()

	gen := qr.New(cfg.QRSecret, cfg.QRTTL)

	// One Attendance service, shared: a student's check-in by login and a scan
	// by code must run the same rules, so they cannot grant different things.
	attend := service.NewAttendance(db, hub, gen, cfg.QRRotations, 480)

	deps := httpapi.Deps{
		Config:  cfg,
		Log:     log,
		DB:      db,
		Auth:    service.NewAuth(store.NewUsers(pool), cfg.SessionIdleTTL, cfg.SessionMaxTTL),
		Attend:  attend,
		Points:  service.NewPoints(db, cfg.BangkokLocation),
		Rewards: service.NewRewards(db),
		Catalog: service.NewCatalog(db),
		// A scan is a fixed 30-minute capability. A login is remembered on the
		// phone: 180 days of idle time, renewed on use, capped at five years.
		Students: service.NewStudent(db, gen, attend, 30*time.Minute,
			180*24*time.Hour, 5*365*24*time.Hour),
		Audit:   service.NewAudit(db),
		Admin:   service.NewAdmin(db),
		Hub:     hub,
		QR:      gen,
		Started: started,
	}

	srv := httpapi.New(deps)

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// A room screen holds an SSE stream open, so the write timeout must not
		// cut it. Handlers that need one set it themselves.
		WriteTimeout: 0,
		IdleTimeout:  120 * time.Second,
		BaseContext:  func(net.Listener) context.Context { return ctx },
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr, "env", cfg.Env)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	// A ticker clears expired sessions, so the table does not grow forever.
	go func() {
		t := time.NewTicker(30 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if n, err := store.NewUsers(pool).PurgeExpiredSessions(ctx); err != nil {
					log.Warn("purge sessions", "err", err)
				} else if n > 0 {
					log.Info("purged sessions", "count", n)
				}
				if n, err := store.NewStudentSessions(pool).Purge(ctx, time.Now()); err != nil {
					log.Warn("purge student sessions", "err", err)
				} else if n > 0 {
					log.Info("purged student sessions", "count", n)
				}
			}
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")

	// Close the streams first, so the browser reconnects against the new
	// instance instead of holding a dead connection.
	hub.CloseAll()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownGrace)
	defer cancel()

	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	log.Info("stopped")
	return nil
}
