package legacy

import (
	"context"
	"testing"
	"time"

	"github.com/warwick/checkin/internal/store"
	"github.com/warwick/checkin/internal/testdb"
)

// S19: a progress write that loses the lease fence cancels the job
// context, so in-flight work stops before its next side effect. The
// owner's own progress write leaves its context alone.
func TestJobRunnerProgressFencedCancelsContext(t *testing.T) {
	pool := testdb.Open(t)
	db := store.New(pool)
	ctx := context.Background()

	jobID, owner, err := db.CreateSyncJobOwned(ctx, "sync", nil, t.TempDir())
	if err != nil {
		t.Fatalf("create owned job: %v", err)
	}
	t.Cleanup(func() {
		_ = db.UpdateSyncJobOwned(context.Background(), jobID, owner, "completed", "completed", nil, "", true)
	})

	m := &Legacy{db: db, now: time.Now}

	fencedCtx, fencedCancel := context.WithCancel(ctx)
	defer fencedCancel()
	fenced := &jobRunner{m: m, kind: "sync", jobID: jobID, owner: "wrong-owner", cancel: fencedCancel}
	fenced.progress(fencedCtx, "working")
	select {
	case <-fencedCtx.Done():
	default:
		t.Fatal("progress on a fenced job did not cancel its context")
	}

	liveCtx, liveCancel := context.WithCancel(ctx)
	defer liveCancel()
	live := &jobRunner{m: m, kind: "sync", jobID: jobID, owner: owner, cancel: liveCancel}
	live.progress(liveCtx, "working")
	select {
	case <-liveCtx.Done():
		t.Fatal("progress on the owner's live job cancelled its context")
	default:
	}
}
