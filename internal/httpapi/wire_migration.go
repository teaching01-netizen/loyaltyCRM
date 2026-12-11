package httpapi

import (
	"time"

	"github.com/warwick/checkin/internal/service"
)

// Migration & Sync wire DTOs (doc 09). Every shape here is declared in
// web/src/shared/api/types.ts and contract-tested in wire_test.go.

type migrationEntityCount struct {
	Entity      string `json:"entity"`
	Total       int64  `json:"total"`
	New         int64  `json:"new_count"`
	Changed     int64  `json:"changed_count"`
	Conflict    int64  `json:"conflict_count"`
	Quarantined int64  `json:"quarantined_count"`
}

func toMigrationEntityCounts(in []service.EntityDiffView) []migrationEntityCount {
	out := make([]migrationEntityCount, 0, len(in))
	for _, e := range in {
		out = append(out, migrationEntityCount{e.Entity, e.Total, e.New, e.Changed, e.Conflict, e.Quarantined})
	}
	return out
}

type migrationQuarantineRow struct {
	Entity string `json:"entity"`
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

func toMigrationQuarantine(in []service.QuarantineView) []migrationQuarantineRow {
	out := make([]migrationQuarantineRow, 0, len(in))
	for _, q := range in {
		out = append(out, migrationQuarantineRow{q.Entity, q.Key, q.Reason})
	}
	return out
}

type harvestStatsBody struct {
	Requests       int64 `json:"requests"`
	Retries        int64 `json:"retries"`
	CacheHits      int64 `json:"cache_hits"`
	DetailsFetched int64 `json:"details_fetched"`
	MediaFetched   int64 `json:"media_fetched"`
	MediaCacheHits int64 `json:"media_cache_hits"`
	DeletedKeys    int64 `json:"deleted_keys"`
	ElapsedSeconds int64 `json:"elapsed_seconds"`
}

func toHarvestStats(h *service.HarvestStatsView) *harvestStatsBody {
	if h == nil {
		return nil
	}
	return &harvestStatsBody{h.Requests, h.Retries, h.CacheHits, h.DetailsFetched, h.MediaFetched, h.MediaCacheHits, h.DeletedKeys, h.ElapsedSeconds}
}

type migrationReportBody struct {
	Entities   []migrationEntityCount   `json:"entities"`
	Quarantine []migrationQuarantineRow `json:"quarantine"`
	Summary    string                   `json:"summary,omitempty"`
	Harvest    *harvestStatsBody        `json:"harvest,omitempty"`
}

type migrationUploadResponse struct {
	UploadID   string                   `json:"upload_id"`
	Entities   []migrationEntityCount   `json:"entities"`
	Quarantine []migrationQuarantineRow `json:"quarantine"`
}

func toMigrationUpload(rep service.UploadReportView) migrationUploadResponse {
	return migrationUploadResponse{
		UploadID:   rep.UploadID,
		Entities:   toMigrationEntityCounts(rep.Entities),
		Quarantine: toMigrationQuarantine(rep.Quarantine),
	}
}

type migrationApplyEntity struct {
	Entity  string `json:"entity"`
	Applied int64  `json:"applied"`
	Failed  bool   `json:"failed"`
}

type migrationApplyResponse struct {
	BatchID  int64                  `json:"batch_id"`
	Entities []migrationApplyEntity `json:"entities"`
	Failures []string               `json:"failures"`
}

func toMigrationApply(res service.ApplyResultView) migrationApplyResponse {
	out := migrationApplyResponse{BatchID: res.BatchID, Entities: make([]migrationApplyEntity, 0, len(res.Entities)), Failures: res.Failures}
	if out.Failures == nil {
		out.Failures = []string{}
	}
	for _, e := range res.Entities {
		out.Entities = append(out.Entities, migrationApplyEntity{e.Entity, e.Applied, e.Failed})
	}
	return out
}

type syncStartResponse struct {
	JobID  int64  `json:"job_id"`
	Status string `json:"status"`
}

type syncJobResponse struct {
	JobID      int64                `json:"job_id"`
	Kind       string               `json:"kind"`
	Status     string               `json:"status"`
	Stage      string               `json:"stage"`
	StartedAt  time.Time            `json:"started_at"`
	FinishedAt *time.Time           `json:"finished_at"`
	Error      string               `json:"error"`
	Report     *migrationReportBody `json:"report"`
}

func toSyncJob(job service.SyncJobView) syncJobResponse {
	out := syncJobResponse{
		JobID: job.ID, Kind: job.Kind, Status: job.Status, Stage: job.Stage,
		StartedAt: job.StartedAt, FinishedAt: job.FinishedAt, Error: job.Error,
	}
	if job.Report != nil {
		out.Report = &migrationReportBody{
			Entities:   toMigrationEntityCounts(job.Report.Entities),
			Quarantine: toMigrationQuarantine(job.Report.Quarantine),
			Summary:    job.Report.Summary,
			Harvest:    toHarvestStats(job.Report.Harvest),
		}
	}
	return out
}

type migrationJobRow struct {
	Kind      string    `json:"kind"`
	ID        int64     `json:"id"`
	Status    string    `json:"status"`
	ActorName string    `json:"actor_name"`
	At        time.Time `json:"at"`
	Summary   string    `json:"summary"`
}

type migrationJobsResponse struct {
	Jobs              []migrationJobRow `json:"jobs"`
	SyncConfigured    bool              `json:"sync_configured"`
	RebuildConfigured bool              `json:"rebuild_configured"`
}

func toMigrationJobs(rows []service.JobHistoryView, configured bool, rebuildConfigured ...bool) migrationJobsResponse {
	rebuild := false
	if len(rebuildConfigured) > 0 {
		rebuild = rebuildConfigured[0]
	}
	out := migrationJobsResponse{Jobs: make([]migrationJobRow, 0, len(rows)), SyncConfigured: configured, RebuildConfigured: rebuild}
	for _, r := range rows {
		out.Jobs = append(out.Jobs, migrationJobRow{r.Kind, r.ID, r.Status, r.ActorName, r.At, r.Summary})
	}
	return out
}
