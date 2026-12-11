package legacy

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// jobRunner is the shared scaffolding for the sync and full-sync jobs
// (was the duplicated fail/progress/recover blocks in runSyncJob and
// runFullSyncJob): a job-scoped context timeout, throttled progress
// writes (one DB update per 2s, NFR-4), panic recovery to a failed job
// row, and the failed-row write. Each job supplies its stages as a work
// function; timeouts (30m sync / 60m full-sync), throttling, stage names,
// and audit actions inside the work functions are unchanged.
type jobRunner struct {
	m           *Legacy
	kind        string // "sync" / "fullsync", for log lines
	jobID       int64
	timeout     time.Duration
	panicPrefix string // "sync panicked" / "full sync panicked"
	onFail      func() // optional cleanup before the failed-row write (full-sync credentials file)

	mu       sync.Mutex
	lastProg time.Time
}

func (r *jobRunner) run(work func(ctx context.Context)) {
	r.m.logger().Info("legacy job started", "job_id", r.jobID, "kind", r.kind)
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	defer func() {
		if rec := recover(); rec != nil {
			r.fail(ctx, "failed", fmt.Errorf("%s: %v", r.panicPrefix, rec))
		}
	}()
	work(ctx)
}

func (r *jobRunner) fail(ctx context.Context, stage string, err error) {
	r.m.logger().Error("legacy job failed", "job_id", r.jobID, "kind", r.kind, "stage", stage, "err", err)
	if r.onFail != nil {
		r.onFail()
	}
	if uerr := r.m.db.UpdateSyncJob(ctx, r.jobID, "failed", stage, nil, truncateStr(err.Error(), 500), true); uerr != nil {
		// Nothing else can be done: the row may stay "running" until the
		// startup reconcile sweeps stale jobs (cmd/api).
		r.m.logger().Error("legacy job failure not recorded in DB", "job_id", r.jobID, "kind", r.kind, "stage", stage, "err", uerr, "job_err", err)
	}
}

func (r *jobRunner) progress(ctx context.Context, stage string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.m.now()
	if now.Sub(r.lastProg) < 2*time.Second && r.lastProg != (time.Time{}) {
		return
	}
	r.lastProg = now
	if err := r.m.db.UpdateSyncJob(ctx, r.jobID, "running", stage, nil, "", false); err != nil {
		r.m.logger().Warn("legacy job progress update failed", "job_id", r.jobID, "kind", r.kind, "stage", stage, "err", err)
	}
}
