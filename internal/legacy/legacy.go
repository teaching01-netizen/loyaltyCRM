package legacy

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// Legacy is the staff Migration & Sync backend behind the C1 service facade:
// bundle export/stage/apply, legacy sync and full-sync jobs, and job
// history. It was *Migration in package service; the DTOs (service views,
// bundle types) and MigrationConfig stay in package service, and this
// package implements service.Backend. service never imports legacy; the
// composition root wires service.NewMigration(legacy.New(db, cfg, log)).

// Harvest defaults (doc 10 §3/OD-H1): spike-confirmed values, workers=1
// remains the operator kill-switch. The values mirror the defaults on
// service.MigrationConfig; they are duplicated here because the config
// helpers are unexported in service and legacy must resolve the same
// fallbacks without widening service's exported API.
const (
	defaultHarvestWorkers = 4
	defaultHarvestRPS     = 20
	defaultMediaWorkers   = 24
	defaultCacheTTLHours  = 24

	defaultMediaBaseURL = "https://warwick-content.humantix.cloud/Images/"
)

func cfgWorkers(c service.MigrationConfig) int {
	if c.HarvestWorkers < 1 {
		return defaultHarvestWorkers
	}
	return c.HarvestWorkers
}

func cfgRPS(c service.MigrationConfig) int {
	if c.HarvestRPS < 1 {
		return defaultHarvestRPS
	}
	return c.HarvestRPS
}

func cfgMediaWorkers(c service.MigrationConfig) int {
	if c.MediaWorkers < 1 {
		return defaultMediaWorkers
	}
	return c.MediaWorkers
}

func cfgCacheTTL(c service.MigrationConfig) time.Duration {
	h := c.CacheTTLHours
	if h < 1 {
		h = defaultCacheTTLHours
	}
	return time.Duration(h) * time.Hour
}

func cfgMediaBaseURL(c service.MigrationConfig) string {
	if c.MediaBaseURL == "" {
		return defaultMediaBaseURL
	}
	return c.MediaBaseURL
}

// Legacy holds the per-process migration state (it was *Migration).
type Legacy struct {
	db      *store.Store
	imports *store.Imports
	cfg     service.MigrationConfig
	// log is the injected job logger (composition root). It may be nil
	// on struct literals that bypass New (tests, standalone transform);
	// logger() then falls back to slog.Default().
	log *slog.Logger
	// now is the injected clock (tests may set it); New defaults it to
	// time.Now. All moved prod code reads the clock through this field
	// or a client/harvester copy of it, never the wall clock directly.
	now func() time.Time
	// httpClient is the single configured HTTP client (120s timeout).
	// Per-job legacy clients clone its timeout with a fresh cookie jar,
	// preserving the previous per-job session isolation.
	httpClient *http.Client
	// mediaManifestMu serializes appends to the shared media cache
	// manifest (was the package-level mediaManifestMu in service).
	mediaManifestMu sync.Mutex
}

// New builds a Legacy over db with the service MigrationConfig and the
// job logger. A nil log uses slog.Default(). It implements
// service.Backend.
func New(db *store.Store, cfg service.MigrationConfig, log *slog.Logger) *Legacy {
	if log == nil {
		log = slog.Default()
	}
	return &Legacy{
		db:         db,
		imports:    db.Imports(),
		cfg:        cfg,
		log:        log,
		now:        time.Now,
		httpClient: &http.Client{Timeout: 120 * time.Second},
	}
}

// logger returns the injected job logger, falling back to slog.Default()
// for Legacy values built as struct literals (tests, standalone transform).
func (m *Legacy) logger() *slog.Logger {
	if m.log != nil {
		return m.log
	}
	return slog.Default()
}

// newClient builds a per-job legacy client wired to this Legacy's clock,
// manifest mutex, and configured HTTP timeout.
func (m *Legacy) newClient() (*legacyClient, error) {
	timeout := 120 * time.Second
	if m.httpClient != nil {
		timeout = m.httpClient.Timeout
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	c, err := newLegacyClientWithHTTP(m.cfg, &http.Client{Timeout: timeout, Jar: jar})
	if err != nil {
		return nil, err
	}
	c.owner = m
	c.now = m.now
	c.limiter.now = m.now
	return c, nil
}

// noteAudit writes one audit row inside tx. It mirrors service's unexported
// note helper exactly (including the zero-uuid actor nulling) because the
// helper lives in a package legacy cannot call into.
func noteAudit(ctx context.Context, q pgx.Tx, actor *uuid.UUID, action, entity, entityID string, before, after any) error {
	if actor != nil && *actor == uuid.Nil {
		actor = nil
	}
	return store.WriteAudit(ctx, q, actor, action, entity, entityID, before, after)
}

// detachedCtx mirrors service's unexported helper (10s, WithoutCancel):
// batch/job bookkeeping must survive the request's cancellation.
func detachedCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
}

var _ service.Backend = (*Legacy)(nil)
