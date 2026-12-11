package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
)

// Migration is the staff Migration & Sync page's backend (doc 09), a thin
// facade over Backend: internal/legacy implements the work (bundle
// export/stage/apply, legacy sync + full-sync jobs, job history) and
// cmd/api wires service.NewMigration(legacy.New(db, cfg)). The DTO types
// and MigrationConfig stay here so httpapi depends only on this package;
// service never imports legacy.

type MigrationConfig struct {
	OldSiteBaseURL  string
	OldSiteUsername string
	OldSitePassword string
	DataDir         string
	Bangkok         *time.Location
	// Fast harvest (doc 10): zero values fall back to the conservative
	// defaults in newLegacyClient / cache TTL resolution.
	HarvestWorkers int
	HarvestRPS     int
	MediaWorkers   int
	CacheTTLHours  int
	MediaBaseURL   string
	// FullSyncTargetDatabaseURL is the empty target database for a
	// full-sync rebuild (appendix A). Empty disables rebuilds.
	FullSyncTargetDatabaseURL string
}

// harvest defaults (doc 10 §3/OD-H1): spike-confirmed values land here;
// workers=1 remains the operator kill-switch.
const (
	// Spike-confirmed 2026-12-11 (doc 10 §7 phase 0): the legacy site
	// serializes same-session requests; throughput peaks at 4 workers
	// (~20/s) and collapses by 8. rps=20 keeps offered load at that knee.
	defaultHarvestWorkers = 4
	defaultHarvestRPS     = 20
	defaultMediaWorkers   = 24
	defaultCacheTTLHours  = 24

	defaultMediaBaseURL = "https://warwick-content.humantix.cloud/Images/"
)

func (c MigrationConfig) workers() int {
	if c.HarvestWorkers < 1 {
		return defaultHarvestWorkers
	}
	return c.HarvestWorkers
}

func (c MigrationConfig) rps() int {
	if c.HarvestRPS < 1 {
		return defaultHarvestRPS
	}
	return c.HarvestRPS
}

func (c MigrationConfig) mediaWorkers() int {
	if c.MediaWorkers < 1 {
		return defaultMediaWorkers
	}
	return c.MediaWorkers
}

func (c MigrationConfig) cacheTTL() time.Duration {
	h := c.CacheTTLHours
	if h < 1 {
		h = defaultCacheTTLHours
	}
	return time.Duration(h) * time.Hour
}

func (c MigrationConfig) mediaBaseURL() string {
	if c.MediaBaseURL == "" {
		return defaultMediaBaseURL
	}
	return c.MediaBaseURL
}

// --- bundle DTOs (doc 09 zip contract; the logic lives in internal/legacy) ---

const BundleSchemaVersion = 1

// BundleManifest is the zip's contract file.
type BundleManifest struct {
	SchemaVersion  int             `json:"schemaVersion"`
	GeneratedAt    string          `json:"generatedAt"`
	Range          BundleRange     `json:"range"`
	SourceInstance string          `json:"sourceInstance"`
	Files          []BundleFileRef `json:"files"`
}

// BundleRange is the export window (dates are Asia/Bangkok calendar days).
type BundleRange struct {
	From string `json:"from"`
	To   string `json:"to"`
	TZ   string `json:"tz"`
}

// BundleFileRef is one file's row count and hash.
type BundleFileRef struct {
	Name   string `json:"name"`
	Rows   int    `json:"rows"`
	SHA256 string `json:"sha256"`
}

// QuarantineNote is one row refused at parse time (the diff adds more).
type QuarantineNote struct {
	Entity string
	Key    string
	Reason string
}

// --- views -------------------------------------------------------------------

type EntityDiffView struct {
	Entity      string `json:"entity"`
	Total       int64  `json:"total"`
	New         int64  `json:"new_count"`
	Changed     int64  `json:"changed_count"`
	Conflict    int64  `json:"conflict_count"`
	Quarantined int64  `json:"quarantined_count"`
}

type QuarantineView struct {
	Entity string `json:"entity"`
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

type UploadReportView struct {
	UploadID   string           `json:"upload_id"`
	Entities   []EntityDiffView `json:"entities"`
	Quarantine []QuarantineView `json:"quarantine"`
}

// HarvestStatsView is the fast-harvest counters surfaced in job reports
// (doc 10 FR-6). Zero means the phase did not run (e.g. media in a delta).
type HarvestStatsView struct {
	Requests       int64 `json:"requests"`
	Retries        int64 `json:"retries"`
	CacheHits      int64 `json:"cache_hits"`
	DetailsFetched int64 `json:"details_fetched"`
	MediaFetched   int64 `json:"media_fetched"`
	MediaCacheHits int64 `json:"media_cache_hits"`
	DeletedKeys    int64 `json:"deleted_keys"`
	ElapsedSeconds int64 `json:"elapsed_seconds"`
}

type SyncReportView struct {
	Entities   []EntityDiffView  `json:"entities"`
	Quarantine []QuarantineView  `json:"quarantine"`
	Summary    string            `json:"summary,omitempty"`
	Harvest    *HarvestStatsView `json:"harvest,omitempty"`
}

type ApplyEntityView struct {
	Entity  string `json:"entity"`
	Applied int64  `json:"applied"`
	Failed  bool   `json:"failed"`
}

type ApplyResultView struct {
	BatchID  int64             `json:"batch_id"`
	Entities []ApplyEntityView `json:"entities"`
	Failures []string          `json:"failures"`
}

type SyncJobView struct {
	ID         int64
	Kind       string
	Status     string
	Stage      string
	StartedAt  time.Time
	FinishedAt *time.Time
	Error      string
	LakeDir    string
	Report     *SyncReportView
}

type JobHistoryView struct {
	Kind      string
	ID        int64
	Status    string
	ActorName string
	At        time.Time
	Summary   string
}

// --- Backend (C1 facade) -------------------------------------------------------

// Backend is the migration work internal/legacy performs. Signatures are
// copied verbatim from today's *Migration receiver methods.
type Backend interface {
	ExportBundle(ctx context.Context, from, to time.Time, fromLabel, toLabel string, actor domain.User) ([]byte, BundleManifest, error)
	StageBundle(ctx context.Context, data []byte, actor domain.User) (UploadReportView, error)
	ApplyBundle(ctx context.Context, uploadID uuid.UUID, actor domain.User) (ApplyResultView, error)
	StartSync(ctx context.Context, actorID uuid.UUID) (int64, error)
	StartFullSync(ctx context.Context, actorID uuid.UUID) (int64, error)
	GetSyncJob(ctx context.Context, id int64) (SyncJobView, error)
	ApplySync(ctx context.Context, jobID int64, actorID uuid.UUID) (ApplyResultView, error)
	Jobs(ctx context.Context, limit int) ([]JobHistoryView, bool, error)
	SyncConfigured() bool
	FullSyncConfigured() bool
}

// Migration delegates 1:1 to its Backend. Construct with NewMigration.
type Migration struct {
	backend Backend
}

func NewMigration(backend Backend) *Migration {
	return &Migration{backend: backend}
}

// ExportBundle renders [from,to) of this system's data as a bundle zip and
// records the export in job history + audit.
func (m *Migration) ExportBundle(ctx context.Context, from, to time.Time, fromLabel, toLabel string, actor domain.User) ([]byte, BundleManifest, error) {
	return m.backend.ExportBundle(ctx, from, to, fromLabel, toLabel, actor)
}

// StageBundle validates a bundle zip, stages its valid rows under a fresh
// upload id, and returns the dry-run classification.
func (m *Migration) StageBundle(ctx context.Context, data []byte, actor domain.User) (UploadReportView, error) {
	return m.backend.StageBundle(ctx, data, actor)
}

// ApplyBundle applies one staged upload and records it as an import batch.
func (m *Migration) ApplyBundle(ctx context.Context, uploadID uuid.UUID, actor domain.User) (ApplyResultView, error) {
	return m.backend.ApplyBundle(ctx, uploadID, actor)
}

// StartSync starts a legacy delta sync job.
func (m *Migration) StartSync(ctx context.Context, actorID uuid.UUID) (int64, error) {
	return m.backend.StartSync(ctx, actorID)
}

// StartFullSync starts a full-sync rebuild job.
func (m *Migration) StartFullSync(ctx context.Context, actorID uuid.UUID) (int64, error) {
	return m.backend.StartFullSync(ctx, actorID)
}

// GetSyncJob reads one sync job for the page's poll.
func (m *Migration) GetSyncJob(ctx context.Context, id int64) (SyncJobView, error) {
	return m.backend.GetSyncJob(ctx, id)
}

// ApplySync applies a completed sync's safe entities.
func (m *Migration) ApplySync(ctx context.Context, jobID int64, actorID uuid.UUID) (ApplyResultView, error) {
	return m.backend.ApplySync(ctx, jobID, actorID)
}

// Jobs returns the merged history and whether sync is configured.
func (m *Migration) Jobs(ctx context.Context, limit int) ([]JobHistoryView, bool, error) {
	return m.backend.Jobs(ctx, limit)
}

// SyncConfigured reports whether legacy credentials are complete.
func (m *Migration) SyncConfigured() bool {
	return m.backend.SyncConfigured()
}

// FullSyncConfigured reports whether a rebuild target database is set.
func (m *Migration) FullSyncConfigured() bool {
	return m.backend.FullSyncConfigured()
}
