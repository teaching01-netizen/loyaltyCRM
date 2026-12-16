package legacy

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/warwick/checkin/internal/domain"
	"github.com/warwick/checkin/internal/errs"
	"github.com/warwick/checkin/internal/service"
	"github.com/warwick/checkin/internal/store"
)

// Legacy is the Backend implementation behind the service facade (C1;
// was *Migration in package service): export today's data as a bundle
// zip, stage+diff+apply an uploaded bundle, and list job history. The
// bundle zip logic lives in bundle.go, the sync/full-sync jobs in
// sync.go/fullsync.go, and SQL stays in internal/store.

// SyncConfigured reports whether legacy credentials are complete.
func (m *Legacy) SyncConfigured() bool {
	return m.cfg.OldSiteBaseURL != "" && m.cfg.OldSiteUsername != "" && m.cfg.OldSitePassword != ""
}

// FullSyncConfigured reports whether a rebuild target database is set.
func (m *Legacy) FullSyncConfigured() bool {
	return m.cfg.FullSyncTargetDatabaseURL != ""
}

// --- export ------------------------------------------------------------------

// ExportBundle renders [from,to) of this system's data as a bundle zip and
// records the export in job history + audit. The export is a pure read of
// the domain tables (INV-5): the only writes are the history and audit rows.
func (m *Legacy) ExportBundle(ctx context.Context, from, to time.Time, fromLabel, toLabel string, actor domain.User) ([]byte, service.BundleManifest, error) {
	files, maxTS, err := m.db.ExportRange(ctx, from, to)
	if err != nil {
		return nil, service.BundleManifest{}, errs.Internal(err)
	}
	// SEC-002: ExportRange selects encrypted phone copies; the bundle
	// format carries plaintext phones (the admin-portable copy), recovered
	// here under the administrator-gated export. Decrypt columns 6/7 of students.csv.
	if m.phones == nil {
		return nil, service.BundleManifest{}, errs.Internal(fmt.Errorf("legacy: phone crypto not configured"))
	}
	for i, row := range files["students.csv"] {
		for _, col := range []int{6, 7} {
			if col < len(row) && row[col] != "" {
				plain, derr := m.phones.Decrypt(row[col])
				if derr != nil {
					return nil, service.BundleManifest{}, errs.Internal(derr)
				}
				files["students.csv"][i][col] = plain
			}
		}
	}
	genAt := from
	if maxTS != nil {
		genAt = *maxTS
	}
	rng := service.BundleRange{From: fromLabel, To: toLabel, TZ: "Asia/Bangkok"}
	zipBytes, manifest, err := BuildBundleZip(files, genAt, rng)
	if err != nil {
		return nil, service.BundleManifest{}, errs.Internal(err)
	}
	entities := make([]service.EntityDiffView, 0, len(store.BundleSpecs))
	for _, sp := range store.BundleSpecs {
		entities = append(entities, service.EntityDiffView{Entity: sp.Entity, Total: int64(len(files[sp.File]))})
	}
	report := service.SyncReportView{Entities: entities}
	jobID, err := m.db.CreateExportJob(ctx, &actor.ID, report)
	if err != nil {
		return nil, service.BundleManifest{}, errs.Internal(err)
	}
	counts := map[string]any{}
	for _, e := range entities {
		counts[e.Entity] = e.Total
	}
	dctx, cancel := detachedCtx(ctx)
	defer cancel()
	if err := m.db.InTx(dctx, func(tx store.Querier) error {
		return noteAudit(dctx, tx, &actor.ID, service.ActMigrationExport, "migration", fmt.Sprint(jobID), nil,
			map[string]any{"from": fromLabel, "to": toLabel, "counts": counts})
	}); err != nil {
		return nil, service.BundleManifest{}, errs.Internal(err)
	}
	return zipBytes, manifest, nil
}

// --- upload: stage + diff -----------------------------------------------------

// StageBundle validates a bundle zip, stages its valid rows under a fresh
// upload id, and returns the dry-run classification. It writes staging rows
// only — never target tables (FR-3).
func (m *Legacy) StageBundle(ctx context.Context, data []byte, actor domain.User) (service.UploadReportView, error) {
	files, _, notes, err := ParseBundleZip(data)
	if err != nil {
		return service.UploadReportView{}, err
	}
	uploadID := uuid.New()
	if err := m.db.StageBundleRows(ctx, uploadID, files, m.phones, service.SanitizeRichText); err != nil {
		return service.UploadReportView{}, errs.Internal(err)
	}
	report, err := m.diffReport(ctx, uploadID, notes)
	if err != nil {
		return service.UploadReportView{}, err
	}
	report.UploadID = uploadID.String()
	return report, nil
}

// diffReport classifies one staged upload: store diff counts plus parse-time
// quarantine notes folded into the same per-entity numbers.
func (m *Legacy) diffReport(ctx context.Context, uploadID uuid.UUID, parseNotes []service.QuarantineNote) (service.UploadReportView, error) {
	watermark, _, err := m.db.Watermark(ctx)
	if err != nil {
		return service.UploadReportView{}, errs.Internal(err)
	}
	diffs, err := m.db.DiffBundle(ctx, uploadID, watermark)
	if err != nil {
		return service.UploadReportView{}, errs.Internal(err)
	}
	samples, err := m.db.QuarantineSamples(ctx, uploadID, watermark, 50)
	if err != nil {
		return service.UploadReportView{}, errs.Internal(err)
	}
	parseCounts := map[string]int64{}
	quarantine := make([]service.QuarantineView, 0, len(samples)+len(parseNotes))
	for _, n := range parseNotes {
		parseCounts[n.Entity]++
		quarantine = append(quarantine, service.QuarantineView{Entity: n.Entity, Key: n.Key, Reason: n.Reason})
	}
	for _, s := range samples {
		quarantine = append(quarantine, service.QuarantineView{Entity: s.Entity, Key: s.Key, Reason: s.Reason})
	}
	entities := make([]service.EntityDiffView, 0, len(diffs))
	for _, d := range diffs {
		extra := parseCounts[d.Entity]
		entities = append(entities, service.EntityDiffView{
			Entity:      d.Entity,
			Total:       d.Total + extra,
			New:         d.New,
			Changed:     d.Changed,
			Conflict:    d.Conflict,
			Quarantined: d.Quarantined + extra,
		})
	}
	return service.UploadReportView{UploadID: uploadID.String(), Entities: entities, Quarantine: quarantine}, nil
}

func (m *Legacy) stagedExists(ctx context.Context, uploadID uuid.UUID) (bool, error) {
	var sb strings.Builder
	sb.WriteString("select ")
	for i, sp := range store.BundleSpecs {
		if i > 0 {
			sb.WriteString(" or ")
		}
		fmt.Fprintf(&sb, "exists(select 1 from mig2.%s where upload_id = $1)", sp.Table)
	}
	var ok bool
	err := m.db.QueryRow(ctx, "select not exists(select 1 from sync_jobs where staged_id=$1) and ("+sb.String()+")", uploadID).Scan(&ok)
	return ok, err
}

// --- upload: apply ------------------------------------------------------------

// ApplyBundle applies one staged upload (all entities, FK order, one tx per
// entity) and records it as an import batch of kind 'bundle' + audit. It is
// safe to re-run: every statement is an idempotent upsert/insert-or-ignore.
func (m *Legacy) ApplyBundle(ctx context.Context, uploadID uuid.UUID, actor domain.User) (service.ApplyResultView, error) {
	exists, err := m.stagedExists(ctx, uploadID)
	if err != nil {
		return service.ApplyResultView{}, errs.Internal(err)
	}
	if !exists {
		return service.ApplyResultView{}, errs.Conflict("That upload is no longer staged (it may have expired). Upload the bundle again.")
	}
	watermark, _, err := m.db.Watermark(ctx)
	if err != nil {
		return service.ApplyResultView{}, errs.Internal(err)
	}
	results, err := m.db.ApplyBundle(ctx, uploadID, watermark, false)
	if err != nil {
		return service.ApplyResultView{}, errs.Internal(err)
	}
	return m.finishApply(ctx, uploadID, results, actor.ID, true, service.ActMigrationUpload)
}

// finishApply records an apply outcome (batch + audits) and cleans staging
// when every entity succeeded. bundle=true writes an import_batches row.
func (m *Legacy) finishApply(ctx context.Context, uploadID uuid.UUID, results []store.ApplyEntityResult, actorID uuid.UUID, bundle bool, action string) (service.ApplyResultView, error) {
	view := service.ApplyResultView{Entities: []service.ApplyEntityView{}, Failures: []string{}}
	totalRows, succeeded := 0, 0
	var failures []store.ImportFailure
	for _, r := range results {
		// S11: terminal rows that differ from the staged bundle are
		// left unchanged but reported as failures (with their keys),
		// never a silent skip.
		failed := r.Err != "" || len(r.Conflicts) > 0
		view.Entities = append(view.Entities, service.ApplyEntityView{Entity: r.Entity, Applied: r.Applied, Failed: failed})
		totalRows += int(r.Applied)
		if failed {
			if r.Err != "" {
				msg := r.Entity + ": apply failed"
				view.Failures = append(view.Failures, msg)
				failures = append(failures, store.ImportFailure{Row: 0, Message: msg})
			}
			if len(r.Conflicts) > 0 {
				msg := fmt.Sprintf("%s: %d terminal row(s) differ from the staged bundle and were left unchanged: %s", r.Entity, r.ConflictCount, strings.Join(r.Conflicts, ", "))
				if r.ConflictCount > int64(len(r.Conflicts)) {
					msg += ", ..."
				}
				view.Failures = append(view.Failures, msg)
				failures = append(failures, store.ImportFailure{Row: 0, Message: msg})
			}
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
		id, err := m.imports.Start(dctx, m.db, "bundle", "bundle-"+uploadID.String()[:8]+".zip", totalRows, &actorID)
		if err != nil {
			return service.ApplyResultView{}, errs.Internal(err)
		}
		batchID = id
		view.BatchID = id
	}
	err := m.db.InTx(dctx, func(tx store.Querier) error {
		if bundle {
			if err := m.imports.Finish(dctx, tx, batchID, totalRows, succeeded, failures, status); err != nil {
				return err
			}
			if err := noteAudit(dctx, tx, &actorID, service.ActImport, "import", fmt.Sprint(batchID), nil,
				map[string]any{"kind": "bundle", "succeeded": succeeded, "failed": len(failures), "status": status}); err != nil {
				return err
			}
		}
		return noteAudit(dctx, tx, &actorID, action, "migration", uploadID.String(), nil,
			map[string]any{"batch_id": batchID, "succeeded": succeeded, "failed": len(failures), "status": status})
	})
	if err != nil {
		return service.ApplyResultView{}, errs.Internal(err)
	}
	if len(failures) == 0 {
		if err := m.db.DeleteStaged(ctx, uploadID); err != nil {
			// Staging ages out on the next stage anyway; a failed sweep is
			// not an apply failure (the apply is already recorded above).
			m.logger().Warn("failed to delete staged rows after successful apply; staging ages out on next stage", "upload_id", uploadID.String(), "err", err)
		}
	}
	return view, nil
}

// --- jobs ---------------------------------------------------------------------

// Jobs returns the merged history and whether sync is configured.
func (m *Legacy) Jobs(ctx context.Context, limit int, query string, page *domain.Page) ([]service.JobHistoryView, bool, error) {
	rows, err := m.db.JobHistory(ctx, limit, query, page)
	if err != nil {
		return nil, false, errs.Internal(err)
	}
	out := make([]service.JobHistoryView, 0, len(rows))
	for _, r := range rows {
		summary := r.Summary
		if r.Report != nil && (r.Kind == "sync" || r.Kind == "export" || r.Kind == "fullsync") {
			var rep service.SyncReportView
			if err := json.Unmarshal(r.Report, &rep); err == nil && len(rep.Entities) > 0 {
				summary = summariseReport(r.Kind, rep)
			}
		}
		out = append(out, service.JobHistoryView{Kind: r.Kind, ID: r.ID, Status: r.Status, ActorName: r.ActorName, At: r.At, Summary: summary})
	}
	return out, m.SyncConfigured(), nil
}

func summariseReport(kind string, rep service.SyncReportView) string {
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
func (m *Legacy) legacyCacheDir() string {
	base := m.cfg.DataDir
	if base == "" {
		base = "./migration-lake"
	}
	return filepath.Join(base, "legacy-cache")
}

// syncLakeDir is the per-job lake directory (doc 09 OD-D).
func (m *Legacy) syncLakeDir(jobKey string) string {
	base := m.cfg.DataDir
	if base == "" {
		base = "./migration-lake"
	}
	return filepath.Join(base, jobKey)
}
