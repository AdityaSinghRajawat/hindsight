package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/hindsight-app/hindsight/internal/config"
	customtypes "github.com/hindsight-app/hindsight/internal/customTypes"
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/utils"
)

// AddFolder registers a watched folder. The request DTO already validated the
// path is absolute; the service adds the filesystem checks (exists, is a dir).
func (indexService *IndexService) AddFolder(
	ctx context.Context,
	folder models.Folder,
) (customtypes.AddFolderResult, *config.CustomError) {
	folder.Path = filepath.Clean(folder.Path)
	info, err := os.Stat(folder.Path)
	if err != nil {
		return customtypes.AddFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			errors.New(config.GetMessageFolderNotFound()),
			config.GetErrCodeRecordNotFound(),
		)
	}
	if !info.IsDir() {
		return customtypes.AddFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			errors.New(config.GetMessageFolderNotFound()),
			config.GetErrCodeBadRequest(),
		)
	}

	saved, err := indexService.fileRepository.UpsertFolder(ctx, folder)
	if errors.Is(err, config.ErrAlreadyExists) {
		return customtypes.AddFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			errors.New(config.GetMessageFolderAlreadyAdded()),
			config.GetErrCodeConflict(),
		)
	}
	if err != nil {
		return customtypes.AddFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}

	utils.LogWithMasking(ctx, "folder added", map[string]any{"path": saved.Path})
	if err := indexService.folderWatcher.Watch(ctx, saved.Path); err != nil {
		utils.LogError(ctx, err)
	}

	discovered, enqueued, scanErr := indexService.folderScanner.ScanFolder(ctx, saved)
	if scanErr != nil {
		return customtypes.AddFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("initial scan of %q: %w", saved.Path, scanErr),
			config.GetErrCodeInternalServerError(),
		)
	}

	utils.LogInfo(
		ctx,
		"initial folder scan complete",
		slog.Int("discovered", discovered),
		slog.Int("enqueued", enqueued),
	)

	return customtypes.AddFolderResult{FolderID: saved.ID, Discovered: discovered}, nil
}

func (indexService *IndexService) RemoveFolder(
	ctx context.Context,
	path string,
) (customtypes.RemoveFolderResult, *config.CustomError) {
	cleaned := filepath.Clean(path)
	folder, err := indexService.fileRepository.FindFolderByPath(ctx, cleaned)
	if err != nil {
		return customtypes.RemoveFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}
	if folder == nil {
		return customtypes.RemoveFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			errors.New(config.GetMessageFolderNotFound()),
			config.GetErrCodeRecordNotFound(),
		)
	}

	if err := indexService.folderWatcher.Unwatch(ctx, cleaned); err != nil {
		utils.LogError(ctx, err)
	}

	files, err := indexService.fileRepository.ListLiveByFolder(ctx, folder.ID)
	if err != nil {
		return customtypes.RemoveFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}

	fileIDs := make([]int64, len(files))
	for index, file := range files {
		fileIDs[index] = file.ID
	}

	chunkIDs, err := indexService.fileRepository.ChunkIDsByFileIDs(ctx, fileIDs)
	if err != nil {
		return customtypes.RemoveFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}

	// The full-text and vector stores are independent; purge both concurrently.
	purgeGroup, purgeCtx := errgroup.WithContext(ctx)
	purgeGroup.Go(func() error {
		if err := indexService.fullTextStore.DeleteChunks(chunkIDs); err != nil {
			return fmt.Errorf("purge folder %q from full-text index: %w", cleaned, err)
		}
		return nil
	})
	purgeGroup.Go(func() error {
		if err := indexService.vectorStore.DeleteChunks(purgeCtx, chunkIDs); err != nil {
			return fmt.Errorf("purge folder %q from vector index: %w", cleaned, err)
		}
		return nil
	})
	if err := purgeGroup.Wait(); err != nil {
		return customtypes.RemoveFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}

	var removedFiles int64
	txErr := indexService.transactionManager.WithTransaction(ctx, func(transaction *sql.Tx) error {
		removed, err := indexService.fileRepository.SoftDeleteFilesByFolder(
			ctx,
			transaction,
			folder.ID,
		)
		if err != nil {
			return err
		}
		removedFiles = removed

		if err := indexService.fileRepository.SoftDeleteFolder(ctx, transaction, folder.ID); err != nil {
			return err
		}

		return nil
	})
	if txErr != nil {
		return customtypes.RemoveFolderResult{}, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("remove folder %q: %w", cleaned, txErr),
			config.GetErrCodeInternalServerError(),
		)
	}

	return customtypes.RemoveFolderResult{RemovedFiles: removedFiles}, nil
}

func (indexService *IndexService) ListFolders(
	ctx context.Context,
) (customtypes.FolderList, *config.CustomError) {
	statuses, err := indexService.folderStatuses(ctx)
	if err != nil {
		return customtypes.FolderList{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}

	return customtypes.FolderList{Folders: statuses}, nil
}

func (indexService *IndexService) folderStatuses(
	ctx context.Context,
) ([]customtypes.FolderStatus, error) {
	var (
		folders []models.Folder
		counts  map[int64]int
	)

	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() (err error) {
		folders, err = indexService.fileRepository.ListFolders(groupCtx)
		return err
	})
	group.Go(func() (err error) {
		counts, err = indexService.fileRepository.CountFilesPerFolder(groupCtx)
		return err
	})
	if err := group.Wait(); err != nil {
		return nil, err
	}

	return customtypes.ToFolderStatusResponses(folders, counts), nil
}

// Rescan re-diffs one folder (or all watched folders when path is empty)
// against the index and returns how many extraction jobs were enqueued.
func (indexService *IndexService) Rescan(
	ctx context.Context,
	path string,
) (customtypes.RescanResult, *config.CustomError) {
	if path == "" {
		enqueued, err := indexService.rescanAll(ctx)
		if err != nil {
			return customtypes.RescanResult{}, utils.LogAndReturnCustomError(
				ctx,
				err,
				config.GetErrCodeInternalServerError(),
			)
		}
		return customtypes.RescanResult{Enqueued: enqueued}, nil
	}

	folder, err := indexService.fileRepository.FindFolderByPath(ctx, filepath.Clean(path))
	if err != nil {
		return customtypes.RescanResult{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}
	if folder == nil {
		return customtypes.RescanResult{}, utils.LogAndReturnCustomError(
			ctx,
			errors.New(config.GetMessageFolderNotFound()),
			config.GetErrCodeRecordNotFound(),
		)
	}

	_, enqueued, scanErr := indexService.folderScanner.ScanFolder(ctx, *folder)
	if scanErr != nil {
		return customtypes.RescanResult{}, utils.LogAndReturnCustomError(
			ctx,
			scanErr,
			config.GetErrCodeInternalServerError(),
		)
	}

	return customtypes.RescanResult{Enqueued: enqueued}, nil
}

func (indexService *IndexService) RescanAllFolders(ctx context.Context) error {
	_, err := indexService.rescanAll(ctx)
	return err
}

// WatchAllFolders registers every enabled folder with the live watcher —
// called once at daemon startup before the watcher starts.
func (indexService *IndexService) WatchAllFolders(ctx context.Context) error {
	folders, err := indexService.fileRepository.ListFolders(ctx)
	if err != nil {
		return err
	}

	for _, folder := range folders {
		if !folder.IsWatchable() {
			continue
		}
		if err := indexService.folderWatcher.Watch(ctx, folder.Path); err != nil {
			utils.LogError(ctx, err)
		}
	}

	return nil
}

func (indexService *IndexService) rescanAll(ctx context.Context) (int, error) {
	folders, err := indexService.fileRepository.ListFolders(ctx)
	if err != nil {
		return 0, err
	}

	totalEnqueued := 0
	var problems []error
	for _, folder := range folders {
		if !folder.IsWatchable() {
			continue
		}

		_, enqueued, err := indexService.folderScanner.ScanFolder(ctx, folder)
		totalEnqueued += enqueued
		if err != nil {
			problems = append(problems, err)
		}
	}

	return totalEnqueued, errors.Join(problems...)
}

func (indexService *IndexService) Status(
	ctx context.Context,
) (customtypes.SystemStatus, *config.CustomError) {
	var (
		fileCounts  map[models.FileStatus]int
		queueCounts map[models.QueueJobStatus]int
		folders     []customtypes.FolderStatus
		memoryStats runtime.MemStats
	)

	// The three counts are independent reads; gather them concurrently.
	group, groupCtx := errgroup.WithContext(ctx)

	group.Go(func() (err error) {
		fileCounts, err = indexService.fileRepository.CountsByStatus(groupCtx)
		return err
	})
	group.Go(func() (err error) {
		queueCounts, err = indexService.queueRepository.CountByStatus(groupCtx)
		return err
	})
	group.Go(func() (err error) {
		folders, err = indexService.folderStatuses(groupCtx)
		return err
	})

	// Reading in-process memory stats needs no I/O, so do it while the queries run.
	runtime.ReadMemStats(&memoryStats)

	if err := group.Wait(); err != nil {
		return customtypes.SystemStatus{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}

	return customtypes.SystemStatus{
		FilesIndexed: fileCounts[models.FileStatusIndexed] + fileCounts[models.FileStatusPartial],
		FilesPending: fileCounts[models.FileStatusPending] + fileCounts[models.FileStatusExtracting],
		FilesFailed:  fileCounts[models.FileStatusFailed],
		Folders:      folders,
		QueueDepth: queueCounts[models.QueueJobStatusReady] +
			queueCounts[models.QueueJobStatusClaimed],
		Workers:         indexService.configuration.WorkerCount(),
		UptimeSeconds:   int64(time.Since(indexService.startTime).Seconds()),
		MemoryMegabytes: int64(memoryStats.Sys / (1024 * 1024)),
	}, nil
}

// PruneQueue hard-deletes old done jobs — the scheduler-invoked exception to
// the soft-delete rule.
func (indexService *IndexService) PruneQueue(ctx context.Context) (int64, error) {
	cutoff := time.Now().Add(-config.QueueDonePruneAfter()).UTC()
	pruned, err := indexService.queueRepository.PruneDone(ctx, cutoff)
	if err != nil {
		return 0, err
	}
	if pruned > 0 {
		utils.LogInfo(ctx, "pruned done queue jobs", slog.Int64("count", pruned))
	}

	return pruned, nil
}
