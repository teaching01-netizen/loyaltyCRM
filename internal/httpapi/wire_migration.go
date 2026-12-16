package httpapi

import (
	"time"

	"github.com/warwick/checkin/internal/service"
)

// Migration & Sync wire DTOs (doc 09). The entity, quarantine, harvest,
// report, upload, apply and job shapes are the pre-tagged service views
// returned directly; only the sync-job subset wrapper and the jobs envelope
// (which adds the configured flags) live here. Every shape is declared in
// web/src/shared/api/types.ts and contract-tested in wire_test.go.

type syncStartResponse struct {
	JobID  int64  `json:"job_id"`
	Status string `json:"status"`
}

type syncJobResponse struct {
	AppliedAt  *time.Time              `json:"applied_at,omitempty"`
	ApplyReady bool                    `json:"apply_ready"`
	JobID      int64                   `json:"job_id"`
	Kind       string                  `json:"kind"`
	Status     string                  `json:"status"`
	Stage      string                  `json:"stage"`
	StartedAt  time.Time               `json:"started_at"`
	FinishedAt *time.Time              `json:"finished_at"`
	Error      string                  `json:"error"`
	Report     *service.SyncReportView `json:"report"`
}

func toSyncJob(job service.SyncJobView) syncJobResponse {
	out := syncJobResponse{AppliedAt: job.AppliedAt, ApplyReady: job.ApplyReady,
		JobID: job.ID, Kind: job.Kind, Status: job.Status, Stage: job.Stage,
		StartedAt: job.StartedAt, FinishedAt: job.FinishedAt, Error: job.Error,
	}
	if job.Report != nil {
		// A stored report can carry null slices (e.g. an export report with
		// no quarantine); the wire has always sent [] for those, so the
		// subset wrapper normalizes on a copy rather than mutating the view.
		rep := *job.Report
		if rep.Entities == nil {
			rep.Entities = []service.EntityDiffView{}
		}
		if rep.Quarantine == nil {
			rep.Quarantine = []service.QuarantineView{}
		}
		out.Report = &rep
	}
	return out
}

type migrationJobsResponse struct {
	Total             *int                     `json:"total,omitempty"`
	Jobs              []service.JobHistoryView `json:"jobs"`
	SyncConfigured    bool                     `json:"sync_configured"`
	RebuildConfigured bool                     `json:"rebuild_configured"`
}

func toMigrationJobs(rows []service.JobHistoryView, configured bool, rebuildConfigured ...bool) migrationJobsResponse {
	rebuild := false
	if len(rebuildConfigured) > 0 {
		rebuild = rebuildConfigured[0]
	}
	jobs := rows
	if jobs == nil {
		jobs = []service.JobHistoryView{}
	}
	return migrationJobsResponse{Jobs: jobs, SyncConfigured: configured, RebuildConfigured: rebuild}
}
