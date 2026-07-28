package scanner

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/utils"
)

// ScanFolder diffs disk state against the index: new or changed files are
// enqueued for extraction, vanished files are marked missing. It is the
// correctness backstop for missed watcher events — read-only on the
// filesystem, no extraction.
func (reconciliationScanner *ReconciliationScanner) ScanFolder(
	ctx context.Context,
	folder models.Folder,
) (int, int, error) {
	knownFiles, err := reconciliationScanner.fileRepository.ListLiveByFolder(ctx, folder.ID)
	if err != nil {
		return 0, 0, fmt.Errorf("load indexed files of folder %q: %w", folder.Path, err)
	}
	knownByPath := make(map[string]models.File, len(knownFiles))
	for _, file := range knownFiles {
		knownByPath[file.Path] = file
	}

	discovered, enqueued := 0, 0
	seen := make(map[string]bool, len(knownFiles))
	walkErr := filepath.WalkDir(folder.Path, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			utils.LogDebug(ctx, "scan skip", slog.String("reason", err.Error()))
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if entry.IsDir() {
			if isHiddenName(entry.Name()) && path != folder.Path {
				return fs.SkipDir
			}
			return nil
		}
		if isHiddenName(entry.Name()) || !entry.Type().IsRegular() {
			return nil
		}

		discovered++
		seen[path] = true
		info, statErr := entry.Info()
		if statErr != nil {
			return nil
		}
		known, exists := knownByPath[path]
		if exists && !fileChanged(known, info.Size(), info.ModTime().UnixMilli()) {
			return nil
		}
		wasEnqueued, enqueueErr := reconciliationScanner.enqueuer.Enqueue(
			ctx,
			models.QueueJobKindExtract,
			path,
			nil,
		)
		if enqueueErr != nil {
			return fmt.Errorf("enqueue extract for %q: %w", path, enqueueErr)
		}
		if wasEnqueued {
			enqueued++
		}
		return nil
	})
	if walkErr != nil {
		return discovered, enqueued, fmt.Errorf("walk folder %q: %w", folder.Path, walkErr)
	}

	for path, file := range knownByPath {
		if seen[path] || file.Status == models.FileStatusMissing {
			continue
		}
		if err := reconciliationScanner.fileRepository.MarkMissingByPath(ctx, path); err != nil {
			utils.LogError(ctx, err)
		}
	}

	if err := reconciliationScanner.fileRepository.UpdateFolderLastScannedAt(ctx, folder.ID, utils.GetCurrTimeStamp()); err != nil {
		utils.LogError(ctx, err)
	}
	return discovered, enqueued, nil
}

// fileChanged compares cheap stat fields; content hashing happens at
// extraction time where the file is read anyway.
func fileChanged(known models.File, sizeBytes int64, modifiedAtMillis int64) bool {
	if known.Status == models.FileStatusFailed || known.Status == models.FileStatusMissing {
		return true
	}
	if known.Status == models.FileStatusPending || known.Status == models.FileStatusExtracting {
		return false
	}
	return known.SizeBytes != sizeBytes ||
		known.FileSystemModifiedAt.UnixMilli() != modifiedAtMillis
}

func isHiddenName(name string) bool {
	return strings.HasPrefix(name, ".")
}
