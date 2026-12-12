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
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"

	"github.com/warwick/checkin/internal/cmdutil"
	"github.com/warwick/checkin/internal/httpapi"
	"github.com/warwick/checkin/internal/legacy"
	"github.com/warwick/checkin/internal/qr"
	"github.com/warwick/checkin/internal/realtime"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

func main() {
	if err := run(); err != nil {
		slog.Error("api failed", "err", err)
		os.Exit(1)
	}
}

func run() error {
	started := time.Now()

	// .env is a developer convenience; the environment always wins.
	_ = godotenv.Load(".env")

	cfg, err := cmdutil.LoadConfig()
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

	ctx, stop := cmdutil.SignalContext()
	defer stop()

	// The api keeps its tuned pool config; cmdutil.OpenPool (pool defaults)
	// is for the one-shot tools that previously used pgxpool.New.
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("database url: %w", err)
	}
	poolCfg.MaxConns = cfg.PoolMaxConns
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

	// Sync jobs whose lease expired become failed at boot (S19): a live
	// owner's running job is never stolen, a dead owner's never sticks.
	if n, err := db.FailStaleRunningSyncJobs(ctx); err != nil {
		log.Warn("reconcile sync jobs", "err", err)
	} else if n > 0 {
		log.Warn("reconciled interrupted sync jobs", "count", n)
	}

	hub := realtime.NewHub()
	defer hub.CloseAll()

	gen := qr.New(cfg.QRSecret, cfg.QRTTL)

	// One Attendance service, shared: a student's check-in by login and a scan
	// by code must run the same rules, so they cannot grant different things.
	// One ledger write module for the whole process: every writer of points
	// goes through this instance, so the balance lock, the audit discipline
	// and the published events cannot drift between services.
	eligibility := service.NewEligibility(db.Points(), db.Attendance())
	ledger := service.NewLedger(db, db.Points(), db.Attendance(), db.Courses(), db.Rewards(), db.Admin(), db.Students(), db.Attendance(), eligibility, service.HubPublisher(hub))
	// One Capability module for the whole process: every student door proves
	// identity through it, so resolution, renewal and revocation cannot drift
	// between routes. A scan is a fixed 30-minute capability. A login is
	// remembered on the phone: 180 days of idle time, renewed on use once an
	// hour at most, capped at five years.
	capability := service.NewCapability(db.Students(), db.StudentSessions(), db.Courses(), gen, db.Attendance(),
		30*time.Minute, 180*24*time.Hour, 5*365*24*time.Hour, time.Hour, time.Now)
	attend := service.NewAttendance(db, db.Courses(), db.Students(), db.Attendance(), eligibility, hub, service.HubPublisher(hub), gen, cfg.QRRotations, 480, ledger, capability)
	adminSvc := service.NewAdmin(db, db.Admin(), db.StudentSessions(), db.Users(), ledger)

	pointsSvc := service.NewPoints(db, db.Points(), db.Presets(), db.Students(), cfg.BangkokLocation, ledger)

	srv := &httpapi.Server{
		Config:        &cfg,
		Log:           log,
		DB:            db,
		Started:       started,
		Auth:          service.NewAuth(db.Users(), cfg.SessionIdleTTL, cfg.SessionMaxTTL),
		Room:          attend.Room,
		CheckIn:       attend.CheckIn,
		Absences:      attend.Absences,
		Points:        pointsSvc,
		Rewards:       service.NewRewards(db, db.Rewards(), ledger),
		Catalog:       service.NewCatalog(db.Courses(), db.Students()),
		AdminCourses:  adminSvc.Courses,
		AdminStudents: adminSvc.Students,
		AdminRewards:  adminSvc.Rewards,
		AdminStaff:    adminSvc.AdminStaff,
		Students:      service.NewStudent(db.Students(), db.Rewards(), db.Attendance(), pointsSvc, db.Courses(), ledger, time.Now),
		Capability:    capability,
		Ledger:        ledger,
		Audit:         service.NewAudit(db.Audit()),
		Media:         service.NewMediaService(db.MediaStore()),
		Importer:      service.NewImporter(db, db.Students(), db.Imports(), adminSvc, ledger),
		Migration: legacy.New(db, service.MigrationConfig{
			OldSiteBaseURL: cfg.OldSiteBaseURL, OldSiteUsername: cfg.OldSiteUsername,
			OldSitePassword: cfg.OldSitePassword, DataDir: cfg.DataDir, Bangkok: cfg.BangkokLocation,
			HarvestWorkers: cfg.HarvestWorkers, HarvestRPS: cfg.HarvestRPS,
			MediaWorkers: cfg.MediaWorkers, CacheTTLHours: cfg.CacheTTLHours,
			MediaBaseURL: cfg.MediaBaseURL, FullSyncTargetDatabaseURL: cfg.FullSyncTargetDatabaseURL,
		}, slog.Default()),
		Hub: hub,
	}

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		// Imports read whole upload bodies under their 120s route
		// deadline (S07). That 120s starts when the handler starts,
		// but the server's read clock starts earlier -- when the
		// request begins arriving, headers and body included -- so a
		// 120s ReadTimeout could kill an import whose route deadline
		// still had time left. 150s leaves the route deadline (120s
		// from handler start) as the binding bound, with headroom for
		// the upload that preceded it. Ordinary handlers stay
		// ctx-bounded at 30s by their route deadline, so this only
		// bounds slow uploads.
		ReadTimeout: 150 * time.Second,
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
				if n, err := db.Users().PurgeExpiredSessions(ctx); err != nil {
					log.Warn("purge sessions", "err", err)
				} else if n > 0 {
					log.Info("purged sessions", "count", n)
				}
				if n, err := db.StudentSessions().Purge(ctx, time.Now()); err != nil {
					log.Warn("purge student sessions", "err", err)
				} else if n > 0 {
					log.Info("purged student sessions", "count", n)
				}
				// Uploads nobody referenced (abandoned forms) older than a
				// week are garbage; referenced images are never touched.
				if n, err := db.MediaStore().DeleteOrphans(ctx, time.Now().Add(-7*24*time.Hour)); err != nil {
					log.Warn("purge orphan media", "err", err)
				} else if n > 0 {
					log.Info("purged orphan media", "count", n)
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
