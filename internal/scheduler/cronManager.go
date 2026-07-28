package scheduler

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/utils"
)

// StartJobs starts the cron instance and registers every job — the one and
// only place job registration happens. The root context bounds each run and
// stops the jittered startup goroutines on shutdown.
func (cronManager *CronManager) StartJobs(ctx context.Context) {
	cronManager.rootContext = ctx
	cronManager.cronInstance.Start()
	cronManager.reconciliationRescanJob()
	cronManager.dailyQueuePruneJob()
}

// StopJobs halts the scheduler and waits for any in-flight run to finish.
func (cronManager *CronManager) StopJobs() {
	<-cronManager.cronInstance.Stop().Done()
}

// register adds a recurring cron entry at the given interval. cron itself does
// not fire on Start, so callers that must heal state at boot pair this with
// runAfterJitter.
func (cronManager *CronManager) register(
	jobName string,
	interval time.Duration,
	job func(context.Context) error,
) {
	spec := "@every " + interval.String()
	if _, err := cronManager.cronInstance.AddFunc(spec, func() {
		cronManager.runJob(jobName, job)
	}); err != nil {
		utils.LogInfoWithoutCtx(cronManager.logger,
			fmt.Sprintf("failed to schedule job %s: %v", jobName, err))
	}
}

// runAfterJitter runs a job once, soon after boot, after a small jittered delay
// capped by config — so a daemon restart heals missed work within seconds
// instead of waiting a full interval. It exits early if the daemon shuts down.
func (cronManager *CronManager) runAfterJitter(jobName string, job func(context.Context) error) {
	delay := time.Duration(rand.Float64() * float64(config.GetSchedulerFirstRunDelayCap()))
	go func() {
		select {
		case <-cronManager.rootContext.Done():
		case <-time.After(delay):
			cronManager.runJob(jobName, job)
		}
	}()
}

// runJob executes one job under a per-run timeout and a request-ID-scoped
// context so every log line correlates to the run that produced it.
func (cronManager *CronManager) runJob(jobName string, job func(context.Context) error) {
	base := cronManager.rootContext
	if base == nil {
		base = context.Background()
	}
	jobCtx := utils.WithRequestID(utils.WithLogger(base, cronManager.logger), uuid.NewString())
	jobCtx, cancel := context.WithTimeout(jobCtx, config.GetScheduledJobTimeout())
	defer cancel()

	startTime := time.Now()
	if err := job(jobCtx); err != nil {
		utils.LogError(jobCtx, fmt.Errorf("scheduled job %s: %w", jobName, err))
	}
	utils.LogInfoWithTimeTaken(jobCtx, "scheduled job "+jobName, startTime)
}
