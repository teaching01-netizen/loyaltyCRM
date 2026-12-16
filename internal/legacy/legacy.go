package legacy

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// Legacy is the staff Migration & Sync backend: bundle
// export/stage/apply, legacy sync and full-sync jobs, and job history.
// It was *Migration in package service; the DTOs (service views, bundle
// types) and MigrationConfig stay in package service. httpapi owns the
// consumer interface this type satisfies structurally, and the
// composition root wires legacy.New(db, cfg, log) directly against it;
// service never imports legacy.

// Harvest defaults (doc 10 §3/OD-H1): spike-confirmed values, workers=1
// remains the operator kill-switch. The cfg* helpers below are the sole
// source of these fallbacks for service.MigrationConfig zero values.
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
	phones  *service.PhoneCrypto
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
// job logger. A nil log uses slog.Default().
func New(db *store.Store, cfg service.MigrationConfig, log *slog.Logger, phones *service.PhoneCrypto) *Legacy {
	if log == nil {
		log = slog.Default()
	}
	return &Legacy{
		db:         db,
		imports:    db.Imports(),
		cfg:        cfg,
		phones:     phones,
		log:        log,
		now:        time.Now,
		httpClient: &http.Client{Timeout: 120 * time.Second, CheckRedirect: SameHostRedirectPolicy},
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

// noteAudit writes one audit row inside tx. The zero-uuid actor nulling
// lives in store.WriteAudit now, so this is a mechanical adapter only.
func noteAudit(ctx context.Context, q store.Querier, actor *uuid.UUID, action, entity, entityID string, before, after any) error {
	return store.WriteAudit(ctx, q, store.AuditSpec{Actor: actor, Action: action, Entity: entity, EntityID: entityID, Before: before, After: after})
}

// detachedCtx mirrors service's unexported helper (10s, WithoutCancel):
// batch/job bookkeeping must survive the request's cancellation.
func detachedCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
}
