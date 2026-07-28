package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/platform"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (persistentQueue *PersistentQueue) Start(ctx context.Context) {
	startupCtx := utils.WithRequestID(utils.WithLogger(ctx, persistentQueue.logger), uuid.NewString())
	recovered, err := persistentQueue.queueRepository.ReReadyClaimed(startupCtx)
	if err != nil {
		utils.LogError(startupCtx, fmt.Errorf("recover claimed jobs at startup: %w", err))
	} else if recovered > 0 {
		utils.LogInfo(startupCtx, "recovered crash-orphaned queue jobs", slog.Int64("count", recovered))
	}

	persistentQueue.workerGroup, ctx = errgroup.WithContext(ctx)
	for workerIndex := 0; workerIndex < persistentQueue.configuration.WorkerCount(); workerIndex++ {
		persistentQueue.workerGroup.Go(func() error { return persistentQueue.runWorker(ctx, workerIndex) })
	}
}

// Drain blocks until every worker has finished its current job and exited.
func (persistentQueue *PersistentQueue) Drain() {
	if persistentQueue.workerGroup == nil {
		return
	}
	if err := persistentQueue.workerGroup.Wait(); err != nil {
		utils.LogInfoWithoutCtx(persistentQueue.logger, "queue drained with error", slog.String("error", err.Error()))
	}
}

// Enqueue inserts a job unless an identical ready/claimed job already targets
// the path, keeping repeated watcher/scanner events idempotent.
func (persistentQueue *PersistentQueue) Enqueue(ctx context.Context, kind models.QueueJobKind, filePath string, fileID *int64) (bool, error) {
	pending, err := persistentQueue.queueRepository.ExistsPending(ctx, kind, filePath)
	if err != nil {
		return false, err
	}
	if pending {
		return false, nil
	}
	if _, err := persistentQueue.queueRepository.Enqueue(ctx, nil, models.NewQueueJob(kind, filePath, fileID)); err != nil {
		return false, err
	}
	select {
	case persistentQueue.wake <- struct{}{}:
	default:
	}
	return true, nil
}

func (persistentQueue *PersistentQueue) runWorker(ctx context.Context, workerIndex int) error {
	workerID := uuid.NewString()
	for {
		if ctx.Err() != nil {
			return nil
		}
		// Battery throttle hook: on battery only worker 0 keeps draining, so
		// indexing degrades to a single low-priority lane instead of spinning
		// every core.
		if workerIndex > 0 && persistentQueue.configuration.ThrottleOnBattery() && platform.IsOnBattery() {
			if waitErr := persistentQueue.waitForWork(ctx); waitErr != nil {
				return nil
			}
			continue
		}
		job, err := persistentQueue.queueRepository.ClaimNextReady(ctx, workerID)
		switch {
		case errors.Is(err, config.ErrRecordNotFound):
			if waitErr := persistentQueue.waitForWork(ctx); waitErr != nil {
				return nil // context cancelled: clean exit
			}
			continue
		case err != nil:
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("claim job: %w", err)
		}
		jobCtx := utils.WithRequestID(utils.WithLogger(ctx, persistentQueue.logger), uuid.NewString())
		persistentQueue.execute(jobCtx, job)
	}
}

func (persistentQueue *PersistentQueue) waitForWork(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-persistentQueue.wake:
		return nil
	case <-time.After(config.QueueIdlePollInterval()):
		return nil
	}
}

// dispatch routes a claimed job to the executor method for its kind. Routing
// is the queue's responsibility; the executor owns only the work per kind.
func (persistentQueue *PersistentQueue) dispatch(ctx context.Context, job models.QueueJob) error {
	switch job.Kind {
	case models.QueueJobKindExtract:
		return persistentQueue.executor.ExecuteExtract(ctx, job)
	case models.QueueJobKindRemove:
		return persistentQueue.executor.ExecuteRemove(ctx, job)
	case models.QueueJobKindEmbed:
		return persistentQueue.executor.ExecuteEmbed(ctx, job)
	case models.QueueJobKindRescanFolder:
		return nil // scheduler-driven; the job kind is reserved
	default:
		return fmt.Errorf("unknown job kind %q", job.Kind)
	}
}

func (persistentQueue *PersistentQueue) execute(jobCtx context.Context, job models.QueueJob) {
	startTime := time.Now()
	executionCtx, cancel := context.WithTimeout(jobCtx, persistentQueue.configuration.ExtractTimeout())
	err := persistentQueue.dispatch(executionCtx, job)
	cancel()
	utils.LogInfoWithTimeTaken(jobCtx, fmt.Sprintf("queue job %d (%s)", job.ID, job.Kind), startTime)

	if err == nil {
		if markErr := persistentQueue.queueRepository.MarkDone(jobCtx, nil, job.ID); markErr != nil {
			utils.LogError(jobCtx, markErr)
		}
		return
	}

	utils.LogError(jobCtx, fmt.Errorf("job %d (%s) failed: %w", job.ID, job.Kind, err))
	attempts := job.Attempts + 1
	if attempts >= config.QueueMaxAttempts() {
		if markErr := persistentQueue.queueRepository.MarkFailed(jobCtx, job.ID, attempts, err.Error()); markErr != nil {
			utils.LogError(jobCtx, markErr)
		}
		persistentQueue.executor.HandleJobFailure(jobCtx, job, err)
		return
	}
	backoff := time.Duration(attempts*attempts) * config.QueueBackoffBaseDelay()
	runAfter := time.Now().Add(backoff).UTC()
	if retryErr := persistentQueue.queueRepository.ScheduleRetry(jobCtx, job.ID, attempts, runAfter, err.Error()); retryErr != nil {
		utils.LogError(jobCtx, retryErr)
	}
}
