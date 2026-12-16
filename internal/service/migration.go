package service

import (
	"time"
)

// MigrationConfig and the DTO types below are the shared contract for
// the staff Migration & Sync page (doc 09): internal/legacy implements
// the work (bundle export/stage/apply, legacy sync + full-sync jobs, job
// history), httpapi owns the consumer interface it calls, and cmd/api
// wires legacy.New directly against that interface. Legacy imports this
// package for the DTOs/config; service never imports legacy.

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

type BalanceDifference struct {
	Student string `json:"student"`
	Legacy  int64  `json:"legacy"`
	Rebuilt int64  `json:"rebuilt"`
}

type SyncReportView struct {
	Differences []BalanceDifference `json:"balance_differences,omitempty"`
	Entities    []EntityDiffView    `json:"entities"`
	Quarantine  []QuarantineView    `json:"quarantine"`
	Summary     string              `json:"summary,omitempty"`
	Harvest     *HarvestStatsView   `json:"harvest,omitempty"`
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
	AppliedAt  *time.Time
	ApplyReady bool
	LakeDir    string
	Report     *SyncReportView
}

type JobHistoryView struct {
	Kind      string    `json:"kind"`
	ID        int64     `json:"id"`
	Status    string    `json:"status"`
	ActorName string    `json:"actor_name"`
	At        time.Time `json:"at"`
	Summary   string    `json:"summary"`
}

type ScheduleInput struct {
	Mode     string `json:"mode"`
	Minutes  int    `json:"minutes"`
	Revision int64  `json:"revision"`
}
type Schedule struct {
	ScheduleInput
	Next      *time.Time `json:"next_run"`
	Last      *time.Time `json:"last_run"`
	LastJob   *int64     `json:"last_job"`
	LastError string     `json:"last_error"`
	Applied   *time.Time `json:"last_applied"`
	Success   *time.Time `json:"last_success"`
	Running   *int64     `json:"running"`
}

type CourseMatch struct {
	ID           string `json:"id"`
	Live         string `json:"live"`
	Rebuilt      string `json:"rebuilt"`
	LiveDates    string `json:"live_dates"`
	RebuiltDates string `json:"rebuilt_dates"`
}

// FullMerge is both the review and the durable receipt for a complete import.
type FullMerge struct {
	Courses []CourseMatch    `json:"course_matches,omitempty"`
	Job     int64            `json:"job_id"`
	Digest  string           `json:"digest"`
	Counts  map[string]int64 `json:"additions"`
	Applied bool             `json:"applied"`
}
