package scheduler

import (
	"context"
	"log/slog"

	"github.com/robfig/cron/v3"
)

// IndexMaintainer is the service surface the scheduler triggers; implemented
// by services.IndexService.
type IndexMaintainer interface {
	RescanAllFolders(ctx context.Context) error
	PruneQueue(ctx context.Context) (int64, error)
}

// CronManager owns every periodic trigger through a single robfig/cron
// instance. SkipIfStillRunning is wired at construction so a long run never
// overlaps its own next tick (the mandatory skip-if-still-running guard); each
// job additionally carries a per-run timeout and request ID (see cronManager.go).
type CronManager struct {
	cronInstance    *cron.Cron
	logger          *slog.Logger
	indexMaintainer IndexMaintainer
	rootContext     context.Context
}

func NewCronManager(indexMaintainer IndexMaintainer, logger *slog.Logger) *CronManager {
	return &CronManager{
		cronInstance:    cron.New(cron.WithChain(cron.SkipIfStillRunning(cron.DiscardLogger))),
		logger:          logger,
		indexMaintainer: indexMaintainer,
	}
}
