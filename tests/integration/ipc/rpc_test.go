package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/handlers"
	"github.com/hindsight-app/hindsight/internal/ipc/rpc"
	"github.com/hindsight-app/hindsight/internal/utils"
)

// shortTempDir avoids the ~104-character sun_path limit that t.TempDir()'s
// deeply nested paths can exceed on macOS.
func shortTempDir(t *testing.T) string {
	t.Helper()
	directory, err := os.MkdirTemp("", "hs")
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(directory) })
	return directory
}

func startTestServer(t *testing.T, register func(server *rpc.Server)) (*rpc.Client, string, context.CancelFunc) {
	t.Helper()
	directory := shortTempDir(t)
	socketPath := filepath.Join(directory, "d.sock")
	t.Setenv("HINDSIGHT_DATA_DIR", directory)
	t.Setenv("HINDSIGHT_SOCKET_PATH", socketPath)
	configuration, err := config.Load()
	require.NoError(t, err)

	server := rpc.NewServer(configuration, utils.NewLogger("error", "console", ""))
	register(server)

	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(ctx) }()
	t.Cleanup(func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer shutdownCancel()
		server.Shutdown(shutdownCtx)
		cancel()
		<-serveDone
	})

	require.Eventually(t, func() bool {
		_, statErr := os.Stat(socketPath)
		return statErr == nil
	}, 2*time.Second, 10*time.Millisecond, "socket never appeared")

	return rpc.NewClient(socketPath), socketPath, cancel
}

func TestPingRoundTrip(t *testing.T) {
	systemHandler := handlers.NewSystemHandler(config.GetApplicationVersion(), nil, func() {})
	client, socketPath, _ := startTestServer(t, func(server *rpc.Server) {
		server.RegisterMethod("system.ping", systemHandler.Ping)
	})

	info, err := os.Stat(socketPath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm(), "socket must be 0600")

	data, err := client.Call(context.Background(), "system.ping", struct{}{})
	require.NoError(t, err)
	var ping struct {
		Pong    bool   `json:"pong"`
		Version string `json:"version"`
	}
	require.NoError(t, json.Unmarshal(data, &ping))
	require.True(t, ping.Pong)
	require.Equal(t, config.GetApplicationVersion(), ping.Version)
}

func TestUnknownMethodReturnsMethodNotFound(t *testing.T) {
	client, _, _ := startTestServer(t, func(server *rpc.Server) {})

	_, err := client.Call(context.Background(), "no.suchMethod", struct{}{})
	require.Error(t, err)
	var remoteError *rpc.RemoteError
	require.True(t, errors.As(err, &remoteError))
	require.Equal(t, -32601, remoteError.Code)
}

func TestHandlerErrorCarriesTypedCode(t *testing.T) {
	client, _, _ := startTestServer(t, func(server *rpc.Server) {
		server.RegisterMethod("test.notFound", func(ctx context.Context, rawParams json.RawMessage) (any, *config.CustomError) {
			return nil, config.NewCustomError(config.ErrRecordNotFound, config.GetErrCodeRecordNotFound())
		})
	})

	_, err := client.Call(context.Background(), "test.notFound", struct{}{})
	var remoteError *rpc.RemoteError
	require.True(t, errors.As(err, &remoteError))
	require.Equal(t, 1002, remoteError.Code)
	require.Equal(t, "RECORD_NOT_FOUND", remoteError.ErrCode)
}

func TestPanicRecoveryReturnsInternalErrorAndServerSurvives(t *testing.T) {
	systemHandler := handlers.NewSystemHandler(config.GetApplicationVersion(), nil, func() {})
	client, _, _ := startTestServer(t, func(server *rpc.Server) {
		server.RegisterMethod("system.ping", systemHandler.Ping)
		server.RegisterMethod("test.panic", func(ctx context.Context, rawParams json.RawMessage) (any, *config.CustomError) {
			panic("deliberate test panic")
		})
	})

	_, err := client.Call(context.Background(), "test.panic", struct{}{})
	var remoteError *rpc.RemoteError
	require.True(t, errors.As(err, &remoteError))
	require.Equal(t, "INTERNAL_SERVER_ERROR", remoteError.ErrCode)

	_, err = client.Call(context.Background(), "system.ping", struct{}{})
	require.NoError(t, err, "server must survive a handler panic")
}

func TestStrictDecodeRejectsUnknownParamFields(t *testing.T) {
	systemHandler := handlers.NewSystemHandler(config.GetApplicationVersion(), nil, func() {})
	client, _, _ := startTestServer(t, func(server *rpc.Server) {
		server.RegisterMethod("system.ping", systemHandler.Ping)
	})

	_, err := client.Call(context.Background(), "system.ping", map[string]any{"unexpected": true})
	var remoteError *rpc.RemoteError
	require.True(t, errors.As(err, &remoteError))
	require.Equal(t, "BAD_REQUEST", remoteError.ErrCode)
}

func TestShutdownRemovesSocketFile(t *testing.T) {
	directory := shortTempDir(t)
	socketPath := filepath.Join(directory, "d.sock")
	t.Setenv("HINDSIGHT_DATA_DIR", directory)
	t.Setenv("HINDSIGHT_SOCKET_PATH", socketPath)
	configuration, err := config.Load()
	require.NoError(t, err)

	server := rpc.NewServer(configuration, utils.NewLogger("error", "console", ""))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(ctx) }()
	require.Eventually(t, func() bool {
		_, statErr := os.Stat(socketPath)
		return statErr == nil
	}, 2*time.Second, 10*time.Millisecond)

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer shutdownCancel()
	require.NoError(t, server.Shutdown(shutdownCtx))
	require.NoError(t, <-serveDone)

	_, statErr := os.Stat(socketPath)
	require.True(t, os.IsNotExist(statErr), "socket file must be removed on shutdown")
}

func TestSecondDaemonInstanceFailsLoudly(t *testing.T) {
	_, socketPath, _ := startTestServer(t, func(server *rpc.Server) {})

	t.Setenv("HINDSIGHT_SOCKET_PATH", socketPath)
	configuration, err := config.Load()
	require.NoError(t, err)
	second := rpc.NewServer(configuration, utils.NewLogger("error", "console", ""))
	err = second.Serve(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "already in use")
}
