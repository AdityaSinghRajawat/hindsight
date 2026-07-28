package repositories

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/models"
	apprepositories "github.com/hindsight-app/hindsight/internal/repositories"
	sqlitestore "github.com/hindsight-app/hindsight/internal/stores/sqlitestore"
)

func openRepositories(
	t *testing.T,
) (*apprepositories.FileRepository, *apprepositories.QueueRepository, *apprepositories.SettingsRepository) {
	t.Helper()
	store := sqlitestore.NewSqliteStore(filepath.Join(t.TempDir(), "sqlite.db"))
	ctx := context.Background()
	require.NoError(t, store.Open(ctx))
	t.Cleanup(func() { store.Close() })
	require.NoError(t, store.Migrate(ctx))
	database := store.Database()
	return apprepositories.NewFileRepository(database),
		apprepositories.NewQueueRepository(database),
		apprepositories.NewSettingsRepository(database)
}

func addFolder(
	t *testing.T,
	fileRepository *apprepositories.FileRepository,
	path string,
) models.Folder {
	t.Helper()
	folder, err := fileRepository.UpsertFolder(context.Background(), models.NewFolder(path))
	require.NoError(t, err)
	return folder
}

func TestFolderUpsertConflictAndRevival(t *testing.T) {
	fileRepository, _, _ := openRepositories(t)
	ctx := context.Background()

	folder := addFolder(t, fileRepository, "/watched/one")
	require.True(t, folder.Enabled)

	_, err := fileRepository.UpsertFolder(ctx, models.NewFolder("/watched/one"))
	require.ErrorIs(t, err, config.ErrAlreadyExists, "live duplicate must conflict")

	require.NoError(t, fileRepository.SoftDeleteFolder(ctx, nil, folder.ID))
	found, err := fileRepository.FindFolderByPath(ctx, "/watched/one")
	require.NoError(t, err)
	require.Nil(t, found)

	revived, err := fileRepository.UpsertFolder(ctx, models.NewFolder("/watched/one"))
	require.NoError(t, err, "re-adding a soft-deleted folder must revive it")
	require.Equal(t, folder.ID, revived.ID)
}

func TestFileUpsertReviveAndSoftDeleteFiltering(t *testing.T) {
	fileRepository, _, _ := openRepositories(t)
	ctx := context.Background()
	folder := addFolder(t, fileRepository, "/watched")

	hash := "abc123"
	file, err := fileRepository.UpsertFile(ctx, nil, models.File{
		FolderID: folder.ID, Path: "/watched/a.txt", ContentHash: &hash,
		SizeBytes: 10, MimeType: "text/plain",
		FileSystemModifiedAt: time.UnixMilli(1000).UTC(), Status: models.FileStatusIndexed,
	})
	require.NoError(t, err)
	require.NotZero(t, file.ID)

	_, err = fileRepository.SoftDeleteFileByPath(ctx, nil, "/watched/a.txt")
	require.NoError(t, err)
	found, err := fileRepository.FindByPath(ctx, "/watched/a.txt")
	require.NoError(t, err)
	require.Nil(t, found, "reads must filter soft-deleted rows")

	revived, err := fileRepository.UpsertFile(ctx, nil, models.File{
		FolderID: folder.ID, Path: "/watched/a.txt", SizeBytes: 12,
		MimeType: "text/plain", FileSystemModifiedAt: time.UnixMilli(2000).UTC(), Status: models.FileStatusPending,
	})
	require.NoError(t, err)
	require.Equal(t, file.ID, revived.ID, "same path must revive the same row (UNIQUE path)")
	require.Nil(t, revived.DeletedAt)
}

func TestReplaceChunksHandlesGrowShrinkUnderUniqueConstraint(t *testing.T) {
	fileRepository, _, _ := openRepositories(t)
	ctx := context.Background()
	folder := addFolder(t, fileRepository, "/watched")
	file, err := fileRepository.UpsertFile(ctx, nil, models.File{
		FolderID: folder.ID, Path: "/watched/b.txt", SizeBytes: 1,
		MimeType: "text/plain", FileSystemModifiedAt: time.UnixMilli(1).UTC(), Status: models.FileStatusIndexed,
	})
	require.NoError(t, err)

	first, err := fileRepository.ReplaceChunks(ctx, nil, file.ID, []models.Chunk{
		{Text: "one"}, {Text: "two"}, {Text: "three"},
	})
	require.NoError(t, err)
	require.Len(t, first, 3)

	second, err := fileRepository.ReplaceChunks(ctx, nil, file.ID, []models.Chunk{
		{Text: "uno"},
	})
	require.NoError(t, err)
	require.Len(t, second, 1)
	require.Equal(t, first[0].ID, second[0].ID, "seq 0 must reuse its row")

	live, err := fileRepository.ChunksByFileID(ctx, file.ID)
	require.NoError(t, err)
	require.Len(t, live, 1)
	require.Equal(t, "uno", live[0].Text)

	third, err := fileRepository.ReplaceChunks(ctx, nil, file.ID, []models.Chunk{
		{Text: "eins"}, {Text: "zwei"},
	})
	require.NoError(t, err)
	require.Len(t, third, 2, "regrowing past a soft-deleted seq must revive it")
	live, err = fileRepository.ChunksByFileID(ctx, file.ID)
	require.NoError(t, err)
	require.Len(t, live, 2)
}

func TestWithTxRollsBackOnError(t *testing.T) {
	store := sqlitestore.NewSqliteStore(filepath.Join(t.TempDir(), "sqlite.db"))
	ctx := context.Background()
	require.NoError(t, store.Open(ctx))
	t.Cleanup(func() { store.Close() })
	require.NoError(t, store.Migrate(ctx))

	database := store.Database()
	fileRepository := apprepositories.NewFileRepository(database)
	transactionManager := apprepositories.NewTransactionManager(database)
	folder := addFolder(t, fileRepository, "/watched")

	err := transactionManager.WithTransaction(ctx, func(transaction *sql.Tx) error {
		_, err := fileRepository.UpsertFile(ctx, transaction, models.File{
			FolderID: folder.ID, Path: "/watched/tx.txt", SizeBytes: 1,
			MimeType: "text/plain", FileSystemModifiedAt: time.UnixMilli(1).UTC(), Status: models.FileStatusPending,
		})
		require.NoError(t, err)
		return context.Canceled // force rollback
	})
	require.Error(t, err)

	rolledBack, err := fileRepository.FindByPath(ctx, "/watched/tx.txt")
	require.NoError(t, err)
	require.Nil(t, rolledBack, "rolled-back insert must not persist")
}

func TestQueueClaimIsAtomicUnderConcurrency(t *testing.T) {
	fileRepository, queueRepository, _ := openRepositories(t)
	ctx := context.Background()
	addFolder(t, fileRepository, "/watched")

	const jobCount = 20
	for index := 0; index < jobCount; index++ {
		_, err := queueRepository.Enqueue(ctx, nil, models.QueueJob{
			Kind:     models.QueueJobKindExtract,
			FilePath: filepath.Join("/watched", "file", string(rune('a'+index))+".txt"),
		})
		require.NoError(t, err)
	}

	var mutex sync.Mutex
	claimed := map[int64]int{}
	var group sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		group.Add(1)
		go func(workerIndex int) {
			defer group.Done()
			for {
				job, err := queueRepository.ClaimNextReady(ctx, "worker")
				if err != nil {
					return // empty queue
				}
				mutex.Lock()
				claimed[job.ID]++
				mutex.Unlock()
			}
		}(worker)
	}
	group.Wait()

	require.Len(t, claimed, jobCount, "every job claimed")
	for jobID, count := range claimed {
		require.Equal(t, 1, count, "job %d claimed more than once", jobID)
	}
}

func TestQueueBackoffGateAndRetry(t *testing.T) {
	_, queueRepository, _ := openRepositories(t)
	ctx := context.Background()

	job, err := queueRepository.Enqueue(ctx, nil, models.QueueJob{
		Kind: models.QueueJobKindExtract, FilePath: "/watched/retry.txt",
	})
	require.NoError(t, err)

	claimed, err := queueRepository.ClaimNextReady(ctx, "w1")
	require.NoError(t, err)
	require.Equal(t, job.ID, claimed.ID)

	future := time.Now().Add(time.Hour).UTC()
	require.NoError(t, queueRepository.ScheduleRetry(ctx, job.ID, 1, future, "boom"))

	_, err = queueRepository.ClaimNextReady(ctx, "w1")
	require.ErrorIs(t, err, config.ErrRecordNotFound, "run_after gate must hold the job back")

	past := time.Now().Add(-time.Minute).UTC()
	require.NoError(t, queueRepository.ScheduleRetry(ctx, job.ID, 1, past, "boom"))
	reclaimed, err := queueRepository.ClaimNextReady(ctx, "w1")
	require.NoError(t, err)
	require.Equal(t, job.ID, reclaimed.ID)
	require.Equal(t, 1, reclaimed.Attempts)
}

func TestQueueCrashRecoveryReReadiesClaimedJobs(t *testing.T) {
	_, queueRepository, _ := openRepositories(t)
	ctx := context.Background()

	_, err := queueRepository.Enqueue(ctx, nil, models.QueueJob{
		Kind: models.QueueJobKindExtract, FilePath: "/watched/crash.txt",
	})
	require.NoError(t, err)
	_, err = queueRepository.ClaimNextReady(ctx, "dead-worker")
	require.NoError(t, err)

	recovered, err := queueRepository.ReReadyClaimed(ctx)
	require.NoError(t, err)
	require.Equal(t, int64(1), recovered)

	job, err := queueRepository.ClaimNextReady(ctx, "new-worker")
	require.NoError(t, err)
	require.Equal(t, "/watched/crash.txt", job.FilePath)
}

func TestQueuePruneDeletesOnlyOldDoneJobs(t *testing.T) {
	_, queueRepository, _ := openRepositories(t)
	ctx := context.Background()

	oldJob, err := queueRepository.Enqueue(ctx, nil, models.QueueJob{
		Kind: models.QueueJobKindExtract, FilePath: "/watched/old.txt",
	})
	require.NoError(t, err)
	require.NoError(t, queueRepository.MarkDone(ctx, nil, oldJob.ID))

	freshJob, err := queueRepository.Enqueue(ctx, nil, models.QueueJob{
		Kind: models.QueueJobKindExtract, FilePath: "/watched/fresh.txt",
	})
	require.NoError(t, err)
	_ = freshJob

	cutoff := time.Now().Add(time.Minute).UTC()
	pruned, err := queueRepository.PruneDone(ctx, cutoff)
	require.NoError(t, err)
	require.Equal(t, int64(1), pruned, "only the done job is pruned; ready jobs stay")

	counts, err := queueRepository.CountByStatus(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, counts[models.QueueJobStatusReady])
	require.Equal(t, 0, counts[models.QueueJobStatusDone])
}

func TestEnqueueDedupeCheck(t *testing.T) {
	_, queueRepository, _ := openRepositories(t)
	ctx := context.Background()

	pending, err := queueRepository.ExistsPending(ctx, models.QueueJobKindExtract, "/watched/x.txt")
	require.NoError(t, err)
	require.False(t, pending)

	_, err = queueRepository.Enqueue(ctx, nil, models.QueueJob{
		Kind: models.QueueJobKindExtract, FilePath: "/watched/x.txt",
	})
	require.NoError(t, err)

	pending, err = queueRepository.ExistsPending(ctx, models.QueueJobKindExtract, "/watched/x.txt")
	require.NoError(t, err)
	require.True(t, pending)
}

func TestSettingsAndSearchLog(t *testing.T) {
	_, _, settingsRepository := openRepositories(t)
	ctx := context.Background()

	missingValue, err := settingsRepository.Get(ctx, "missing")
	require.NoError(t, err)
	require.Empty(t, missingValue)

	require.NoError(t, settingsRepository.Set(ctx, "search_logging_enabled", "true"))
	value, err := settingsRepository.Get(ctx, "search_logging_enabled")
	require.NoError(t, err)
	require.Equal(t, "true", value)

	require.NoError(t, settingsRepository.Set(ctx, "search_logging_enabled", "false"))
	value, err = settingsRepository.Get(ctx, "search_logging_enabled")
	require.NoError(t, err)
	require.Equal(t, "false", value)

	require.NoError(t, settingsRepository.InsertSearchLog(ctx, "wifi password", 3, 12))
}

func TestMarkMissingAndRelinkLookup(t *testing.T) {
	fileRepository, _, _ := openRepositories(t)
	ctx := context.Background()
	folder := addFolder(t, fileRepository, "/watched")

	hash := "deadbeef"
	file, err := fileRepository.UpsertFile(ctx, nil, models.File{
		FolderID: folder.ID, Path: "/watched/moved.txt", ContentHash: &hash,
		SizeBytes: 5, MimeType: "text/plain", FileSystemModifiedAt: time.UnixMilli(1).UTC(),
		Status: models.FileStatusIndexed,
	})
	require.NoError(t, err)

	require.NoError(t, fileRepository.MarkMissingByPath(ctx, "/watched/moved.txt"))
	missing, err := fileRepository.FindMissingByContentHash(ctx, hash)
	require.NoError(t, err)
	require.Equal(t, file.ID, missing.ID)

	require.NoError(
		t,
		fileRepository.UpdatePath(
			ctx,
			file.ID,
			"/watched/renamed.txt",
			folder.ID,
			time.UnixMilli(2).UTC(),
		),
	)
	relinked, err := fileRepository.FindByPath(ctx, "/watched/renamed.txt")
	require.NoError(t, err)
	require.Equal(t, models.FileStatusIndexed, relinked.Status)
}
