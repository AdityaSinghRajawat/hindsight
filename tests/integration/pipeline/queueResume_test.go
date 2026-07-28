package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/ipc/rpc"
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/repositories"
	sqlitestore "github.com/hindsight-app/hindsight/internal/stores/sqlitestore"
)

const corpusFileCount = 300

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Join(filepath.Dir(thisFile), "..", "..", "..")
}

func buildDaemonBinary(t *testing.T) string {
	t.Helper()
	binaryPath := filepath.Join(t.TempDir(), "hindsightd")
	build := exec.Command("go", "build", "-o", binaryPath, "./cmd/hindsightd")
	build.Dir = repositoryRoot(t)
	output, err := build.CombinedOutput()
	require.NoError(t, err, "build daemon: %s", output)
	return binaryPath
}

type daemonHarness struct {
	binaryPath string
	dataDir    string
	socketPath string
	process    *exec.Cmd
}

func (harness *daemonHarness) environment() []string {
	return append(
		os.Environ(),
		"HINDSIGHT_DATA_DIR="+harness.dataDir,
		"HINDSIGHT_SOCKET_PATH="+harness.socketPath,
		"HINDSIGHT_WORKERS=2",
		"HINDSIGHT_LOG_LEVEL=error",
		"HINDSIGHT_SEARCH_TIMEOUT_MS=30000", // initial scan of 300 files must not hit the per-request timeout
	)
}

// start launches the daemon and waits until it answers a ping. Polling the
// socket file is not enough: a kill -9 leaves the previous socket file behind.
func (harness *daemonHarness) start(t *testing.T) {
	t.Helper()
	command := exec.Command(harness.binaryPath)
	command.Env = harness.environment()
	command.Stdout = os.Stderr
	command.Stderr = os.Stderr
	require.NoError(t, command.Start())
	harness.process = command

	client := rpc.NewClient(harness.socketPath)
	require.Eventually(t, func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, err := client.Call(ctx, "system.ping", struct{}{})
		return err == nil
	}, 15*time.Second, 50*time.Millisecond, "daemon never answered ping")
}

func (harness *daemonHarness) killHard(t *testing.T) {
	t.Helper()
	require.NoError(t, harness.process.Process.Kill()) // SIGKILL: no cleanup runs
	harness.process.Wait()
	// The socket file survives a kill -9; the next start must reclaim it.
}

func (harness *daemonHarness) stopGracefully(t *testing.T) {
	t.Helper()
	if harness.process == nil || harness.process.ProcessState != nil {
		return
	}
	harness.process.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() { harness.process.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		harness.process.Process.Kill()
		<-done
	}
}

func writeLargeCorpus(t *testing.T) string {
	t.Helper()
	corpus := t.TempDir()
	for index := 0; index < corpusFileCount; index++ {
		name := filepath.Join(corpus, fmt.Sprintf("doc_%03d.txt", index))
		content := fmt.Sprintf(
			"synthetic corpus document number %d with searchable resume-marker content",
			index,
		)
		require.NoError(t, os.WriteFile(name, []byte(content), 0644))
	}
	return corpus
}

func callDaemon(t *testing.T, client *rpc.Client, method string, params any) json.RawMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	data, err := client.Call(ctx, method, params)
	require.NoError(t, err, method)
	return data
}

// queueStatus returns an error instead of failing the test so it is safe to
// call inside require.Eventually's polling goroutine.
func queueStatus(client *rpc.Client) (pending int, queueDepth int, indexed int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	data, err := client.Call(ctx, "system.status", struct{}{})
	if err != nil {
		return 0, 0, 0, err
	}
	var status struct {
		FilesIndexed int `json:"filesIndexed"`
		FilesPending int `json:"filesPending"`
		QueueDepth   int `json:"queueDepth"`
	}
	if err := json.Unmarshal(data, &status); err != nil {
		return 0, 0, 0, err
	}
	return status.FilesPending, status.QueueDepth, status.FilesIndexed, nil
}

// TestKillNineMidIndexResumesWithoutLossOrDuplication is Success Criterion 4:
// killing the daemon mid-index and restarting resumes the queue with no lost
// or duplicated work.
func TestKillNineMidIndexResumesWithoutLossOrDuplication(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns real daemon processes")
	}
	binaryPath := buildDaemonBinary(t)
	shortBase, err := os.MkdirTemp("", "hs")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(shortBase) })

	harness := &daemonHarness{
		binaryPath: binaryPath,
		dataDir:    filepath.Join(shortBase, "data"),
		socketPath: filepath.Join(shortBase, "d.sock"),
	}
	corpus := writeLargeCorpus(t)
	client := rpc.NewClient(harness.socketPath)

	// First run: enqueue the corpus, then kill -9 while workers are mid-index.
	harness.start(t)
	callDaemon(t, client, "index.addFolder", map[string]any{"path": corpus})
	harness.killHard(t)

	// Second run: startup must re-ready crash-claimed jobs and finish the queue.
	harness.start(t)
	t.Cleanup(func() { harness.stopGracefully(t) })

	require.Eventually(t, func() bool {
		pending, queueDepth, _, err := queueStatus(client)
		return err == nil && pending == 0 && queueDepth == 0
	}, 120*time.Second, 200*time.Millisecond, "queue never drained after crash-restart")

	_, _, indexed, err := queueStatus(client)
	require.NoError(t, err)
	require.Equal(t, corpusFileCount, indexed, "every corpus file indexed exactly once")

	// Search proves the index is coherent end to end after the crash.
	data := callDaemon(
		t,
		client,
		"search.query",
		map[string]any{"query": "resume-marker", "limit": 5},
	)
	var searchResponse struct {
		Total int `json:"total"`
	}
	require.NoError(t, json.Unmarshal(data, &searchResponse))
	require.Greater(t, searchResponse.Total, 0)

	harness.stopGracefully(t)

	// Ground truth from SQLite: no duplicate rows, one live chunk per file,
	// no ready/claimed jobs left behind.
	store := sqlitestore.NewSqliteStore(filepath.Join(harness.dataDir, "sqlite.db"))
	ctx := context.Background()
	require.NoError(t, store.Open(ctx))
	defer store.Close()

	fileRepository := repositories.NewFileRepository(store.Database())
	queueRepository := repositories.NewQueueRepository(store.Database())

	counts, err := fileRepository.CountsByStatus(ctx)
	require.NoError(t, err)
	require.Equal(t, corpusFileCount, counts[models.FileStatusIndexed])

	queueCounts, err := queueRepository.CountByStatus(ctx)
	require.NoError(t, err)
	require.Zero(t, queueCounts[models.QueueJobStatusReady])
	require.Zero(t, queueCounts[models.QueueJobStatusClaimed])
	require.Zero(t, queueCounts[models.QueueJobStatusFailed])

	var duplicatePaths int
	require.NoError(t, store.Database().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM (
		    SELECT path FROM files WHERE deleted_at IS NULL GROUP BY path HAVING COUNT(*) > 1
		 )`).Scan(&duplicatePaths))
	require.Zero(t, duplicatePaths, "no duplicated file rows")

	var multiChunkFiles int
	require.NoError(t, store.Database().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM (
		    SELECT file_id FROM chunks WHERE deleted_at IS NULL GROUP BY file_id HAVING COUNT(*) > 1
		 )`).Scan(&multiChunkFiles))
	require.Zero(t, multiChunkFiles, "no duplicated chunks per file")
}
