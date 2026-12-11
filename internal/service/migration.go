package service

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/store"
)

// Migration is the staff Migration & Sync page's backend (doc 09): export
// today's data as a bundle zip, stage+diff+apply an uploaded bundle, run
// legacy sync jobs, and list job history. SQL lives in internal/store; the
// zip contract lives in migration_bundle.go; the legacy harvest/transform
// port lives in legacysync*.go.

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

type Migration struct {
	db      *store.Store
	imports *store.Imports
	cfg     MigrationConfig
}

func NewMigration(db *store.Store, cfg MigrationConfig) *Migration {
	return &Migration{db: db, imports: store.NewImports(db.Pool()), cfg: cfg}
}

// SyncConfigured reports whether legacy credentials are complete.
func (m *Migration) SyncConfigured() bool {
	return m.cfg.OldSiteBaseURL != "" && m.cfg.OldSiteUsername != "" && m.cfg.OldSitePassword != ""
}

// FullSyncConfigured reports whether a rebuild target database is set.
func (m *Migration) FullSyncConfigured() bool {
	return m.cfg.FullSyncTargetDatabaseURL != ""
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

// --- export ------------------------------------------------------------------

// ExportBundle renders [from,to) of this system's data as a bundle zip and
// records the export in job history + audit. The export is a pure read of
// the domain tables (INV-5): the only writes are the history and audit rows.
func (m *Migration) ExportBundle(ctx context.Context, from, to time.Time, fromLabel, toLabel string, actor domain.User) ([]byte, BundleManifest, error) {
	files, maxTS, err := m.db.ExportRange(ctx, from, to)
	if err != nil {
		return nil, BundleManifest{}, errs.Internal(err)
	}
	genAt := from
	if maxTS != nil {
		genAt = *maxTS
	}
	rng := BundleRange{From: fromLabel, To: toLabel, TZ: "Asia/Bangkok"}
	zipBytes, manifest, err := BuildBundleZip(files, genAt, rng)
	if err != nil {
		return nil, BundleManifest{}, errs.Internal(err)
	}
	entities := make([]EntityDiffView, 0, len(store.BundleSpecs))
	for _, sp := range store.BundleSpecs {
		entities = append(entities, EntityDiffView{Entity: sp.Entity, Total: int64(len(files[sp.File]))})
	}
	report := SyncReportView{Entities: entities}
	jobID, err := m.db.CreateExportJob(ctx, &actor.ID, report)
	if err != nil {
		return nil, BundleManifest{}, errs.Internal(err)
	}
	counts := map[string]any{}
	for _, e := range entities {
		counts[e.Entity] = e.Total
	}
	dctx, cancel := detachedCtx(ctx)
	defer cancel()
	if err := m.db.InTx(dctx, func(tx pgx.Tx) error {
		return note(dctx, tx, &actor.ID, ActMigrationExport, "migration", fmt.Sprint(jobID), nil,
			map[string]any{"from": fromLabel, "to": toLabel, "counts": counts})
	}); err != nil {
		return nil, BundleManifest{}, errs.Internal(err)
	}
	return zipBytes, manifest, nil
}

// --- upload: stage + diff -----------------------------------------------------

// StageBundle validates a bundle zip, stages its valid rows under a fresh
// upload id, and returns the dry-run classification. It writes staging rows
// only — never target tables (FR-3).
func (m *Migration) StageBundle(ctx context.Context, data []byte, actor domain.User) (UploadReportView, error) {
	files, _, notes, err := ParseBundleZip(data)
	if err != nil {
		return UploadReportView{}, err
	}
	uploadID := uuid.New()
	if err := m.db.StageBundleRows(ctx, uploadID, files); err != nil {
		return UploadReportView{}, errs.Internal(err)
	}
	report, err := m.diffReport(ctx, uploadID, notes)
	if err != nil {
		return UploadReportView{}, err
	}
	report.UploadID = uploadID.String()
	return report, nil
}

// diffReport classifies one staged upload: store diff counts plus parse-time
// quarantine notes folded into the same per-entity numbers.
func (m *Migration) diffReport(ctx context.Context, uploadID uuid.UUID, parseNotes []QuarantineNote) (UploadReportView, error) {
	watermark, _, err := m.db.Watermark(ctx)
	if err != nil {
		return UploadReportView{}, errs.Internal(err)
	}
	diffs, err := m.db.DiffBundle(ctx, uploadID, watermark)
	if err != nil {
		return UploadReportView{}, errs.Internal(err)
	}
	samples, err := m.db.QuarantineSamples(ctx, uploadID, watermark, 50)
	if err != nil {
		return UploadReportView{}, errs.Internal(err)
	}
	parseCounts := map[string]int64{}
	quarantine := make([]QuarantineView, 0, len(samples)+len(parseNotes))
	for _, n := range parseNotes {
		parseCounts[n.Entity]++
		quarantine = append(quarantine, QuarantineView{Entity: n.Entity, Key: n.Key, Reason: n.Reason})
	}
	for _, s := range samples {
		quarantine = append(quarantine, QuarantineView{Entity: s.Entity, Key: s.Key, Reason: s.Reason})
	}
	entities := make([]EntityDiffView, 0, len(diffs))
	for _, d := range diffs {
		extra := parseCounts[d.Entity]
		entities = append(entities, EntityDiffView{
			Entity:      d.Entity,
			Total:       d.Total + extra,
			New:         d.New,
			Changed:     d.Changed,
			Conflict:    d.Conflict,
			Quarantined: d.Quarantined + extra,
		})
	}
	return UploadReportView{UploadID: uploadID.String(), Entities: entities, Quarantine: quarantine}, nil
}

func (m *Migration) stagedExists(ctx context.Context, uploadID uuid.UUID) (bool, error) {
	var sb strings.Builder
	sb.WriteString("select ")
	for i, sp := range store.BundleSpecs {
		if i > 0 {
			sb.WriteString(" or ")
		}
		fmt.Fprintf(&sb, "exists(select 1 from mig2.%s where upload_id = $1)", sp.Table)
	}
	var ok bool
	err := m.db.Pool().QueryRow(ctx, sb.String(), uploadID).Scan(&ok)
	return ok, err
}

// --- upload: apply ------------------------------------------------------------

// ApplyBundle applies one staged upload (all entities, FK order, one tx per
// entity) and records it as an import batch of kind 'bundle' + audit. It is
// safe to re-run: every statement is an idempotent upsert/insert-or-ignore.
func (m *Migration) ApplyBundle(ctx context.Context, uploadID uuid.UUID, actor domain.User) (ApplyResultView, error) {
	exists, err := m.stagedExists(ctx, uploadID)
	if err != nil {
		return ApplyResultView{}, errs.Internal(err)
	}
	if !exists {
		return ApplyResultView{}, errs.Conflict("That upload is no longer staged (it may have expired). Upload the bundle again.")
	}
	watermark, _, err := m.db.Watermark(ctx)
	if err != nil {
		return ApplyResultView{}, errs.Internal(err)
	}
	results, err := m.db.ApplyBundle(ctx, uploadID, watermark, false)
	if err != nil {
		return ApplyResultView{}, errs.Internal(err)
	}
	return m.finishApply(ctx, uploadID, results, actor.ID, true, ActMigrationUpload)
}

// finishApply records an apply outcome (batch + audits) and cleans staging
// when every entity succeeded. bundle=true writes an import_batches row.
func (m *Migration) finishApply(ctx context.Context, uploadID uuid.UUID, results []store.ApplyEntityResult, actorID uuid.UUID, bundle bool, action string) (ApplyResultView, error) {
	view := ApplyResultView{Entities: []ApplyEntityView{}, Failures: []string{}}
	totalRows, succeeded := 0, 0
	var failures []store.ImportFailure
	for _, r := range results {
		failed := r.Err != ""
		view.Entities = append(view.Entities, ApplyEntityView{Entity: r.Entity, Applied: r.Applied, Failed: failed})
		totalRows += int(r.Applied)
		if failed {
			msg := r.Entity + ": apply failed"
			view.Failures = append(view.Failures, msg)
			failures = append(failures, store.ImportFailure{Row: 0, Message: msg})
		} else {
			succeeded += int(r.Applied)
		}
	}
	status := "completed"
	if len(failures) > 0 {
		status = "failed"
	}
	dctx, cancel := detachedCtx(ctx)
	defer cancel()
	var batchID int64
	if bundle {
		id, err := m.imports.Start(dctx, m.db.Pool(), "bundle", "bundle-"+uploadID.String()[:8]+".zip", totalRows, &actorID)
		if err != nil {
			return ApplyResultView{}, errs.Internal(err)
		}
		batchID = id
		view.BatchID = id
	}
	err := m.db.InTx(dctx, func(tx pgx.Tx) error {
		if bundle {
			if err := m.imports.Finish(dctx, tx, batchID, totalRows, succeeded, failures, status); err != nil {
				return err
			}
			if err := note(dctx, tx, &actorID, ActImport, "import", fmt.Sprint(batchID), nil,
				map[string]any{"kind": "bundle", "succeeded": succeeded, "failed": len(failures), "status": status}); err != nil {
				return err
			}
		}
		return note(dctx, tx, &actorID, action, "migration", uploadID.String(), nil,
			map[string]any{"batch_id": batchID, "succeeded": succeeded, "failed": len(failures), "status": status})
	})
	if err != nil {
		return ApplyResultView{}, errs.Internal(err)
	}
	if len(failures) == 0 {
		if err := m.db.DeleteStaged(ctx, uploadID); err != nil {
			// Staging ages out on the next stage anyway; a failed sweep is
			// not an apply failure.
			_ = err
		}
	}
	return view, nil
}

// --- jobs ---------------------------------------------------------------------

// Jobs returns the merged history and whether sync is configured.
func (m *Migration) Jobs(ctx context.Context, limit int) ([]JobHistoryView, bool, error) {
	rows, err := m.db.JobHistory(ctx, limit)
	if err != nil {
		return nil, false, errs.Internal(err)
	}
	out := make([]JobHistoryView, 0, len(rows))
	for _, r := range rows {
		summary := r.Summary
		if r.Report != nil && (r.Kind == "sync" || r.Kind == "export" || r.Kind == "fullsync") {
			var rep SyncReportView
			if err := json.Unmarshal(r.Report, &rep); err == nil && len(rep.Entities) > 0 {
				summary = summariseReport(r.Kind, rep)
			}
		}
		out = append(out, JobHistoryView{Kind: r.Kind, ID: r.ID, Status: r.Status, ActorName: r.ActorName, At: r.At, Summary: summary})
	}
	return out, m.SyncConfigured(), nil
}

func summariseReport(kind string, rep SyncReportView) string {
	var total, nw, changed, conflict, quar int64
	for _, e := range rep.Entities {
		total += e.Total
		nw += e.New
		changed += e.Changed
		conflict += e.Conflict
		quar += e.Quarantined
	}
	if kind == "export" {
		return fmt.Sprintf("%d rows exported", total)
	}
	if rep.Summary != "" {
		return rep.Summary
	}
	base := fmt.Sprintf("%d new, %d changed, %d conflict, %d quarantined", nw, changed, conflict, quar)
	if rep.Harvest != nil {
		base += fmt.Sprintf(" · harvest %ds · %d requests · %d cache hits", rep.Harvest.ElapsedSeconds, rep.Harvest.Requests, rep.Harvest.CacheHits)
	}
	return base
}

// legacyCacheDir is the shared fast-harvest cache lake (doc 10 FR-4):
// details + media persist here across jobs, under DATA_DIR.
func (m *Migration) legacyCacheDir() string {
	base := m.cfg.DataDir
	if base == "" {
		base = "./migration-lake"
	}
	return filepath.Join(base, "legacy-cache")
}

// syncLakeDir is the per-job lake directory (doc 09 OD-D).
func (m *Migration) syncLakeDir(jobKey string) string {
	base := m.cfg.DataDir
	if base == "" {
		base = "./migration-lake"
	}
	return filepath.Join(base, jobKey)
}
