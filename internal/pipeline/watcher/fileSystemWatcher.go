package watcher

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (fileSystemWatcher *FileSystemWatcher) Start(ctx context.Context) error {
	notifier, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("create filesystem notifier: %w", err)
	}
	fileSystemWatcher.mutex.Lock()
	fileSystemWatcher.notifier = notifier
	roots := make([]string, 0, len(fileSystemWatcher.watchedRoots))
	for root := range fileSystemWatcher.watchedRoots {
		roots = append(roots, root)
	}
	fileSystemWatcher.mutex.Unlock()

	for _, root := range roots {
		fileSystemWatcher.watchRecursively(ctx, root)
	}
	go fileSystemWatcher.eventLoop(ctx)
	return nil
}

func (fileSystemWatcher *FileSystemWatcher) Stop() {
	fileSystemWatcher.mutex.Lock()
	select {
	case <-fileSystemWatcher.stopped:
		fileSystemWatcher.mutex.Unlock()
		return
	default:
	}
	close(fileSystemWatcher.stopped)
	for _, timer := range fileSystemWatcher.debounceTimers {
		timer.Stop()
	}
	notifier := fileSystemWatcher.notifier
	fileSystemWatcher.mutex.Unlock()

	if notifier != nil {
		notifier.Close()
		<-fileSystemWatcher.loopDone
	}
}

// Watch registers a folder root; safe to call before or after Start.
func (fileSystemWatcher *FileSystemWatcher) Watch(ctx context.Context, root string) error {
	fileSystemWatcher.mutex.Lock()
	fileSystemWatcher.watchedRoots[root] = true
	started := fileSystemWatcher.notifier != nil
	fileSystemWatcher.mutex.Unlock()
	if started {
		fileSystemWatcher.watchRecursively(ctx, root)
	}
	return nil
}

func (fileSystemWatcher *FileSystemWatcher) Unwatch(ctx context.Context, root string) error {
	fileSystemWatcher.mutex.Lock()
	delete(fileSystemWatcher.watchedRoots, root)
	notifier := fileSystemWatcher.notifier
	fileSystemWatcher.mutex.Unlock()
	if notifier == nil {
		return nil
	}
	for _, watched := range notifier.WatchList() {
		if watched == root || strings.HasPrefix(watched, root+string(filepath.Separator)) {
			notifier.Remove(watched)
		}
	}
	return nil
}

// watchRecursively adds fsnotify watches on a directory tree; fsnotify is
// per-directory, so every non-hidden subdirectory needs its own watch.
func (fileSystemWatcher *FileSystemWatcher) watchRecursively(ctx context.Context, root string) {
	filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return nil
		}
		if isHiddenName(entry.Name()) && path != root {
			return fs.SkipDir
		}
		if watchErr := fileSystemWatcher.notifier.Add(path); watchErr != nil {
			utils.LogDebug(ctx, "watch failed", slog.String("error", watchErr.Error()))
		}
		return nil
	})
}

func (fileSystemWatcher *FileSystemWatcher) eventLoop(ctx context.Context) {
	defer close(fileSystemWatcher.loopDone)
	for {
		select {
		case <-ctx.Done():
			return
		case <-fileSystemWatcher.stopped:
			return
		case event, open := <-fileSystemWatcher.notifier.Events:
			if !open {
				return
			}
			fileSystemWatcher.handleRawEvent(ctx, event)
		case err, open := <-fileSystemWatcher.notifier.Errors:
			if !open {
				return
			}
			utils.LogDebug(ctx, "watcher error", slog.String("error", err.Error()))
		}
	}
}

func (fileSystemWatcher *FileSystemWatcher) handleRawEvent(
	ctx context.Context,
	event fsnotify.Event,
) {
	if isHiddenName(filepath.Base(event.Name)) {
		return
	}
	switch {
	case event.Op.Has(fsnotify.Create):
		if info, err := os.Stat(event.Name); err == nil && info.IsDir() {
			fileSystemWatcher.watchRecursively(ctx, event.Name)
			fileSystemWatcher.emitExistingFiles(ctx, event.Name)
			return
		}
		fileSystemWatcher.debounceWritten(ctx, event.Name)
	case event.Op.Has(fsnotify.Write):
		fileSystemWatcher.debounceWritten(ctx, event.Name)
	case event.Op.Has(fsnotify.Remove), event.Op.Has(fsnotify.Rename):
		fileSystemWatcher.cancelDebounce(event.Name)
		fileSystemWatcher.handler.HandleFileEvent(
			ctx,
			FileEvent{Path: event.Name, Kind: FileEventKindRemoved},
		)
	}
}

// emitExistingFiles surfaces files that arrived inside a directory moved into
// the watched tree (their individual create events never fired).
func (fileSystemWatcher *FileSystemWatcher) emitExistingFiles(
	ctx context.Context,
	directory string,
) {
	filepath.WalkDir(directory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if isHiddenName(entry.Name()) && path != directory {
				return fs.SkipDir
			}
			return nil
		}
		if !isHiddenName(entry.Name()) && entry.Type().IsRegular() {
			fileSystemWatcher.debounceWritten(ctx, path)
		}
		return nil
	})
}

// debounceWritten coalesces the several write events editors emit per save
// into one event after the configured quiet window.
func (fileSystemWatcher *FileSystemWatcher) debounceWritten(ctx context.Context, path string) {
	fileSystemWatcher.mutex.Lock()
	defer fileSystemWatcher.mutex.Unlock()
	select {
	case <-fileSystemWatcher.stopped:
		return
	default:
	}
	if existing, exists := fileSystemWatcher.debounceTimers[path]; exists {
		existing.Stop()
	}
	fileSystemWatcher.debounceTimers[path] = time.AfterFunc(config.DebounceWindow(), func() {
		fileSystemWatcher.mutex.Lock()
		delete(fileSystemWatcher.debounceTimers, path)
		fileSystemWatcher.mutex.Unlock()
		fileSystemWatcher.handler.HandleFileEvent(
			ctx,
			FileEvent{Path: path, Kind: FileEventKindWritten},
		)
	})
}

func (fileSystemWatcher *FileSystemWatcher) cancelDebounce(path string) {
	fileSystemWatcher.mutex.Lock()
	defer fileSystemWatcher.mutex.Unlock()
	if existing, exists := fileSystemWatcher.debounceTimers[path]; exists {
		existing.Stop()
		delete(fileSystemWatcher.debounceTimers, path)
	}
}

func isHiddenName(name string) bool {
	return strings.HasPrefix(name, ".")
}
