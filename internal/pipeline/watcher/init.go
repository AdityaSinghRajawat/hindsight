package watcher

import (
	"context"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

type FileEventKind string

const (
	FileEventKindWritten FileEventKind = "written"
	FileEventKindRemoved FileEventKind = "removed"
)

type FileEvent struct {
	Path string
	Kind FileEventKind
}

// FileEventHandler decides what an event means (extract, mark missing);
// the watcher only normalizes and debounces. Implemented by FileService.
type FileEventHandler interface {
	HandleFileEvent(ctx context.Context, event FileEvent)
}

type FileSystemWatcher struct {
	handler        FileEventHandler
	notifier       *fsnotify.Watcher
	mutex          sync.Mutex
	debounceTimers map[string]*time.Timer
	watchedRoots   map[string]bool
	stopped        chan struct{}
	loopDone       chan struct{}
}

func NewFileSystemWatcher(handler FileEventHandler) *FileSystemWatcher {
	return &FileSystemWatcher{
		handler:        handler,
		debounceTimers: map[string]*time.Timer{},
		watchedRoots:   map[string]bool{},
		stopped:        make(chan struct{}),
		loopDone:       make(chan struct{}),
	}
}
