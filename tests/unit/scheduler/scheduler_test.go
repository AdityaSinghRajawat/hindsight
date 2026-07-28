package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	appscheduler "github.com/hindsight-app/hindsight/internal/scheduler"
	"github.com/hindsight-app/hindsight/internal/utils"
)

type fakeIndexMaintainer struct {
	rescans atomic.Int32
	prunes  atomic.Int32
}

func (fake *fakeIndexMaintainer) RescanAllFolders(ctx context.Context) error {
	fake.rescans.Add(1)
	return nil
}

func (fake *fakeIndexMaintainer) PruneQueue(ctx context.Context) (int64, error) {
	fake.prunes.Add(1)
	return 0, nil
}

func newTestCronManager(maintainer *fakeIndexMaintainer) *appscheduler.CronManager {
	return appscheduler.NewCronManager(maintainer, utils.NewLogger("error", "console", ""))
}

func TestStartAndStopJobsCleanly(t *testing.T) {
	cronManager := newTestCronManager(&fakeIndexMaintainer{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cronManager.StartJobs(ctx)

	stopped := make(chan struct{})
	go func() { cronManager.StopJobs(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("StopJobs did not return")
	}
}

func TestStopJobsIsIdempotent(t *testing.T) {
	cronManager := newTestCronManager(&fakeIndexMaintainer{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cronManager.StartJobs(ctx)

	cronManager.StopJobs()
	require.NotPanics(t, func() { cronManager.StopJobs() })
}

func TestContextCancelReleasesStartupGoroutines(t *testing.T) {
	cronManager := newTestCronManager(&fakeIndexMaintainer{})
	ctx, cancel := context.WithCancel(context.Background())
	cronManager.StartJobs(ctx)
	cancel() // must unblock the jittered startup goroutines

	stopped := make(chan struct{})
	go func() { cronManager.StopJobs(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("StopJobs hung after context cancel")
	}
}

// The reconciliation startup-heal actually firing is covered end to end by the
// Phase 4 watcher-flow integration test; here we only assert lifecycle safety,
// keeping this unit test fast and free of the production jitter window.
