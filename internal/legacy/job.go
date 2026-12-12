package legacy

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/warwick/checkin/internal/store"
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
	owner       string // sync-job owner token (S19); empty = unfenced legacy rows
	timeout     time.Duration
	panicPrefix string // "sync panicked" / "full sync panicked"
	onFail      func() // optional cleanup before the failed-row write (full-sync credentials file)

	mu       sync.Mutex
	lastProg time.Time
	cancel   context.CancelFunc // job context cancel, set in run (S19 progress fencing)
}

func (r *jobRunner) run(work func(ctx context.Context)) {
	r.m.logger().Info("legacy job started", "job_id", r.jobID, "kind", r.kind)
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	r.cancel = cancel
	defer cancel()
	if r.owner != "" {
		stop := make(chan struct{})
		defer close(stop)
		go r.renewLease(stop, cancel)
	}
	defer func() {
		if rec := recover(); rec != nil {
			r.fail(ctx, "failed", fmt.Errorf("%s: %v", r.panicPrefix, rec))
		}
	}()
	work(ctx)
}

// renewLease keeps the job's DB-time lease alive independently of work
// progress (S19) and cancels the job context the moment ownership is
// lost, so the work stops before its next side effect.
func (r *jobRunner) renewLease(stop <-chan struct{}, cancel context.CancelFunc) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			ctx, cancelCtx := context.WithTimeout(context.Background(), 10*time.Second)
			ok, err := r.m.db.RenewSyncJobLease(ctx, r.jobID, r.owner)
			cancelCtx()
			if err != nil || !ok {
				r.m.logger().Error("legacy job lease lost; stopping work", "job_id", r.jobID, "kind", r.kind, "err", err)
				cancel()
				return
			}
		}
	}
}

// writeJob is the fenced job-row write: owned jobs only ever advance
// their own row, and only while the lease is live (S19).
func (r *jobRunner) writeJob(ctx context.Context, status, stage string, report any, errText string, finished bool) error {
	if r.owner != "" {
		return r.m.db.UpdateSyncJobOwned(ctx, r.jobID, r.owner, status, stage, report, errText, finished)
	}
	return r.m.db.UpdateSyncJob(ctx, r.jobID, status, stage, report, errText, finished)
}

func (r *jobRunner) fail(ctx context.Context, stage string, err error) {
	r.m.logger().Error("legacy job failed", "job_id", r.jobID, "kind", r.kind, "stage", stage, "err", err)
	if r.onFail != nil {
		r.onFail()
	}
	// The failure write must land even when the job context is done
	// (timeout): use a fresh bounded context, fenced on ownership.
	wctx, wcancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer wcancel()
	if uerr := r.writeJob(wctx, "failed", stage, nil, truncateStr(err.Error(), 500), true); uerr != nil {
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
	if err := r.writeJob(ctx, "running", stage, nil, "", false); err != nil {
		r.m.logger().Warn("legacy job progress update failed", "job_id", r.jobID, "kind", r.kind, "stage", stage, "err", err)
		if errors.Is(err, store.ErrSyncJobFenced) && r.cancel != nil {
			r.cancel()
		}
	}
}
