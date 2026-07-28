package scheduler

import (
	"context"

	"github.com/hindsight-app/hindsight/internal/config"
)

// dailyQueuePruneJob hard-deletes old done queue jobs — the single documented
// exception to the soft-delete rule, executed via indexService.
func (cronManager *CronManager) dailyQueuePruneJob() {
	cronManager.register("daily_queue_prune", config.GetQueuePruneInterval(),
		func(ctx context.Context) error {
			_, err := cronManager.indexMaintainer.PruneQueue(ctx)
			return err
		})
}
