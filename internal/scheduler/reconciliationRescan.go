package scheduler

import "github.com/hindsight-app/hindsight/internal/config"

// reconciliationRescanJob periodically diffs disk state against the index —
// the correctness backstop for watcher events missed during sleep or bursts.
// It also runs once shortly after boot so a restart heals downtime quickly.
func (cronManager *CronManager) reconciliationRescanJob() {
	cronManager.register("reconciliation_rescan", config.ReconciliationInterval(),
		cronManager.indexMaintainer.RescanAllFolders)
	cronManager.runAfterJitter("reconciliation_rescan", cronManager.indexMaintainer.RescanAllFolders)
}
