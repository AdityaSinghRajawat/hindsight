package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/ipc/rpc"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func main() {
	configuration, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed to load configuration:", err)
		os.Exit(1)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	app := NewApp(configuration)
	if err := app.Execute(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(cliExitCode(err))
	}
}

// cliExitCode unwraps a daemon RemoteError (transport-specific) and defers the
// code→exit-status mapping to utils; a non-RemoteError is a generic failure.
func cliExitCode(err error) int {
	var remoteError *rpc.RemoteError
	if !errors.As(err, &remoteError) {
		return 1
	}
	return utils.ExitCodeForError(config.CustomErrorCode(remoteError.ErrCode))
}
