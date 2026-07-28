package pipeline

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/ipc/rpc"
	"github.com/hindsight-app/hindsight/internal/models"
)

func searchTotal(client *rpc.Client, query string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err := client.Call(ctx, "search.query", map[string]any{"query": query})
	if err != nil {
		return -1
	}
	var response struct {
		Total int `json:"total"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return -1
	}
	return response.Total
}

func fileStatusByPath(client *rpc.Client, path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, err := client.Call(ctx, "files.list", map[string]any{"limit": 200})
	if err != nil {
		return ""
	}
	var response struct {
		Files []struct {
			Path   string `json:"path"`
			Status string `json:"status"`
		} `json:"files"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return ""
	}
	for _, file := range response.Files {
		if file.Path == path {
			return file.Status
		}
	}
	return ""
}

// TestWatcherAndReconciliationFlow drives the Phase 4 milestone end to end:
// a dropped file becomes searchable within seconds, a deleted file is marked
// missing, and a file written during daemon downtime is healed by the
// startup reconciliation pass.
func TestWatcherAndReconciliationFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns real daemon processes")
	}
	binaryPath := buildDaemonBinary(t)
	shortBase, err := os.MkdirTemp("", "hs")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(shortBase) })

	watchedFolder := filepath.Join(shortBase, "watched")
	require.NoError(t, os.MkdirAll(watchedFolder, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(watchedFolder, "seed.txt"),
		[]byte("seed document about lighthouse blueprints"), 0644))

	harness := &daemonHarness{
		binaryPath: binaryPath,
		dataDir:    filepath.Join(shortBase, "data"),
		socketPath: filepath.Join(shortBase, "d.sock"),
	}
	client := rpc.NewClient(harness.socketPath)
	harness.start(t)
	t.Cleanup(func() { harness.stopGracefully(t) })
	callDaemon(t, client, "index.addFolder", map[string]any{"path": watchedFolder})

	// 1. Drop a file into the watched folder → searchable within seconds.
	droppedPath := filepath.Join(watchedFolder, "dropped.txt")
	require.NoError(t, os.WriteFile(droppedPath,
		[]byte("freshly dropped screenshot transcript about zeppelin maintenance"), 0644))
	require.Eventually(t, func() bool {
		return searchTotal(client, "zeppelin maintenance") > 0
	}, 10*time.Second, 200*time.Millisecond, "dropped file must become searchable via the watcher")

	// 2. Delete it → marked missing, not purged.
	require.NoError(t, os.Remove(droppedPath))
	require.Eventually(t, func() bool {
		return fileStatusByPath(client, droppedPath) == string(models.FileStatusMissing)
	}, 10*time.Second, 200*time.Millisecond, "deleted file must be marked missing")

	// 3. Write during daemon downtime → the startup reconciliation heals it.
	harness.stopGracefully(t)
	downtimePath := filepath.Join(watchedFolder, "downtime.txt")
	require.NoError(t, os.WriteFile(downtimePath,
		[]byte("written while the daemon slept: aurora borealis itinerary"), 0644))

	harness.start(t)
	require.Eventually(t, func() bool {
		return searchTotal(client, "aurora borealis itinerary") > 0
	}, 30*time.Second, 500*time.Millisecond,
		"file written during downtime must be healed by the reconciliation scan")
}
