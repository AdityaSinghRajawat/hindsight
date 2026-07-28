package queue

import (
	"context"
	"log/slog"

	"golang.org/x/sync/errgroup"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/repositories"
)

// JobExecutor performs the per-kind work of a claimed job. The queue owns
// claiming, retries, backoff, timeouts, and routing jobs to the right method;
// the executor owns only the work itself (implemented by services.FileService).
type JobExecutor interface {
	ExecuteExtract(ctx context.Context, job models.QueueJob) error
	ExecuteRemove(ctx context.Context, job models.QueueJob) error
	ExecuteEmbed(ctx context.Context, job models.QueueJob) error
	HandleJobFailure(ctx context.Context, job models.QueueJob, jobError error)
}

type PersistentQueue struct {
	configuration   *config.Config
	logger          *slog.Logger
	queueRepository *repositories.QueueRepository
	executor        JobExecutor
	workerGroup     *errgroup.Group
	wake            chan struct{}
}

func NewPersistentQueue(
	configuration *config.Config,
	logger *slog.Logger,
	queueRepository *repositories.QueueRepository,
	executor JobExecutor,
) *PersistentQueue {
	return &PersistentQueue{
		configuration:   configuration,
		logger:          logger,
		queueRepository: queueRepository,
		executor:        executor,
		wake:            make(chan struct{}, 1),
	}
}
