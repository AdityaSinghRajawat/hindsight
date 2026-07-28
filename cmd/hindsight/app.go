package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/ipc/rpc"
	"github.com/hindsight-app/hindsight/internal/platform"
	"github.com/hindsight-app/hindsight/internal/utils"
)

type App struct {
	configuration *config.Config
	rpcClient     *rpc.Client
	rootCommand   *cobra.Command
}

func NewApp(configuration *config.Config) *App {
	app := &App{configuration: configuration}
	app.initRPCClient()
	app.loadCommands()
	return app
}

func (app *App) initRPCClient() {
	app.rpcClient = rpc.NewClient(app.configuration.SocketPath())
}

func (app *App) loadCommands() {
	app.rootCommand = &cobra.Command{
		Use:           "hindsight",
		Short:         "Find anything you've ever saved — locally, by content.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	app.rootCommand.AddCommand(app.statusCommand())
	app.rootCommand.AddCommand(app.versionCommand())
	app.rootCommand.AddCommand(app.indexCommand())
	app.rootCommand.AddCommand(app.searchCommand())
	app.rootCommand.AddCommand(app.fileCommand())
	app.rootCommand.AddCommand(app.serviceCommand())
}

func (app *App) Execute(ctx context.Context) error {
	return app.rootCommand.ExecuteContext(ctx)
}

// call performs one RPC and either prints the raw data object (--json) or
// hands it to render for human output.
func (app *App) call(
	command *cobra.Command,
	method string,
	params any,
	asJSON bool,
	render func(data json.RawMessage) error,
) error {
	data, err := app.rpcClient.Call(command.Context(), method, params)
	if err != nil {
		return err
	}
	if asJSON {
		fmt.Fprintln(command.OutOrStdout(), string(data))
		return nil
	}
	return render(data)
}

func (app *App) statusCommand() *cobra.Command {
	var asJSON bool
	command := &cobra.Command{
		Use:   "status",
		Short: "Show files indexed, queued, and failed",
		RunE: func(command *cobra.Command, arguments []string) error {
			return app.call(
				command,
				"system.status",
				struct{}{},
				asJSON,
				func(data json.RawMessage) error {
					var status struct {
						FilesIndexed int `json:"filesIndexed"`
						FilesPending int `json:"filesPending"`
						FilesFailed  int `json:"filesFailed"`
						Folders      []struct {
							Path      string `json:"path"`
							Enabled   bool   `json:"enabled"`
							FileCount int    `json:"fileCount"`
						} `json:"folders"`
						QueueDepth int   `json:"queueDepth"`
						Workers    int   `json:"workers"`
						UptimeSec  int64 `json:"uptimeSec"`
						MemMb      int64 `json:"memMb"`
					}
					if err := json.Unmarshal(data, &status); err != nil {
						return fmt.Errorf("decode status response: %w", err)
					}
					out := command.OutOrStdout()
					fmt.Fprintf(
						out,
						"indexed: %d   pending: %d   failed: %d   queue: %d\n",
						status.FilesIndexed,
						status.FilesPending,
						status.FilesFailed,
						status.QueueDepth,
					)
					fmt.Fprintf(
						out,
						"workers: %d   uptime: %s   memory: %d MB\n",
						status.Workers,
						(time.Duration(status.UptimeSec) * time.Second).String(),
						status.MemMb,
					)
					if len(status.Folders) == 0 {
						fmt.Fprintln(
							out,
							"no folders watched — add one with: hindsight index add <path>",
						)
						return nil
					}
					fmt.Fprintln(out, "watched folders:")
					for _, folder := range status.Folders {
						state := "enabled"
						if !folder.Enabled {
							state = "paused"
						}
						fmt.Fprintf(
							out,
							"  %s (%d files, %s)\n",
							folder.Path,
							folder.FileCount,
							state,
						)
					}
					return nil
				},
			)
		},
	}
	command.Flags().BoolVar(&asJSON, "json", false, "print the raw JSON data object")
	return command
}

func (app *App) versionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the hindsight version",
		RunE: func(command *cobra.Command, arguments []string) error {
			fmt.Fprintln(command.OutOrStdout(), config.GetApplicationVersion())
			return nil
		},
	}
}

func (app *App) indexCommand() *cobra.Command {
	indexCommand := &cobra.Command{
		Use:   "index",
		Short: "Manage watched folders",
	}

	addCommand := &cobra.Command{
		Use:   "add <path>",
		Short: "Watch a folder and index its contents",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			absolute, err := filepath.Abs(arguments[0])
			if err != nil {
				return fmt.Errorf("resolve path: %w", err)
			}
			return app.call(command, "index.addFolder", map[string]any{"path": absolute}, false,
				func(data json.RawMessage) error {
					var added struct {
						FolderID   int64 `json:"folderId"`
						Discovered int   `json:"discovered"`
					}
					if err := json.Unmarshal(data, &added); err != nil {
						return fmt.Errorf("decode addFolder response: %w", err)
					}
					fmt.Fprintf(
						command.OutOrStdout(),
						"watching %s — %d files discovered, indexing in background\n",
						absolute,
						added.Discovered,
					)
					return nil
				})
		},
	}

	removeCommand := &cobra.Command{
		Use:   "rm <path>",
		Short: "Stop watching a folder and purge it from the index",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			absolute, err := filepath.Abs(arguments[0])
			if err != nil {
				return fmt.Errorf("resolve path: %w", err)
			}
			return app.call(command, "index.removeFolder", map[string]any{"path": absolute}, false,
				func(data json.RawMessage) error {
					var removed struct {
						RemovedFiles int64 `json:"removedFiles"`
					}
					if err := json.Unmarshal(data, &removed); err != nil {
						return fmt.Errorf("decode removeFolder response: %w", err)
					}
					fmt.Fprintf(
						command.OutOrStdout(),
						"stopped watching %s — %d files removed from the index\n",
						absolute,
						removed.RemovedFiles,
					)
					return nil
				})
		},
	}

	rescanCommand := &cobra.Command{
		Use:   "rescan [path]",
		Short: "Reconcile the index with what is on disk",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			path := ""
			if len(arguments) == 1 {
				absolute, err := filepath.Abs(arguments[0])
				if err != nil {
					return fmt.Errorf("resolve path: %w", err)
				}
				path = absolute
			}
			return app.call(command, "index.rescan", map[string]any{"path": path}, false,
				func(data json.RawMessage) error {
					var rescan struct {
						Enqueued int `json:"enqueued"`
					}
					if err := json.Unmarshal(data, &rescan); err != nil {
						return fmt.Errorf("decode rescan response: %w", err)
					}
					fmt.Fprintf(
						command.OutOrStdout(),
						"rescan complete — %d files enqueued\n",
						rescan.Enqueued,
					)
					return nil
				})
		},
	}

	indexCommand.AddCommand(addCommand, removeCommand, rescanCommand)
	return indexCommand
}

func (app *App) searchCommand() *cobra.Command {
	var fileTypes []string
	var folders []string
	var after, before string
	var limit int
	var asJSON bool

	command := &cobra.Command{
		Use:   "search <query>",
		Short: "Search indexed files by content and filename",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			params := map[string]any{
				"query": strings.Join(arguments, " "),
				"limit": limit,
			}
			if len(fileTypes) > 0 {
				// The daemon's type filter is upper-case; accept any case from the user.
				normalized := make([]string, len(fileTypes))
				for index, fileType := range fileTypes {
					normalized[index] = strings.ToUpper(fileType)
				}
				params["types"] = normalized
			}
			if len(folders) > 0 {
				params["folders"] = folders
			}
			if after != "" {
				afterMillis, err := utils.RelativeTimeToUnixMillis(after)
				if err != nil {
					return err
				}
				params["after"] = afterMillis
			}
			if before != "" {
				beforeMillis, err := utils.RelativeTimeToUnixMillis(before)
				if err != nil {
					return err
				}
				params["before"] = beforeMillis
			}
			return app.call(
				command,
				"search.query",
				params,
				asJSON,
				func(data json.RawMessage) error {
					var response struct {
						Results []struct {
							FileID      int64  `json:"fileId"`
							Path        string `json:"path"`
							SnippetHTML string `json:"snippetHtml"`
						} `json:"results"`
						Total int `json:"total"`
					}
					if err := json.Unmarshal(data, &response); err != nil {
						return fmt.Errorf("decode search response: %w", err)
					}
					out := command.OutOrStdout()
					if len(response.Results) == 0 {
						fmt.Fprintln(
							out,
							"no matches — try broader words, or check `hindsight status` for pending files",
						)
						return nil
					}
					for _, result := range response.Results {
						fmt.Fprintf(out, "%d\t%s\n", result.FileID, result.Path)
						if snippet := utils.StripHighlightMarkup(result.SnippetHTML); snippet != "" {
							fmt.Fprintf(out, "\t%s\n", snippet)
						}
					}
					fmt.Fprintf(out, "%d results\n", response.Total)
					return nil
				},
			)
		},
	}
	command.Flags().
		StringSliceVar(&fileTypes, "type", nil, "filter by type: image, pdf, text, other")
	command.Flags().StringSliceVar(&folders, "folder", nil, "filter by watched folder path")
	command.Flags().StringVar(&after, "after", "", "only files modified within, e.g. 7d, 24h")
	command.Flags().StringVar(&before, "before", "", "only files modified before, e.g. 7d, 24h")
	command.Flags().IntVar(&limit, "limit", 0, "maximum results (default 20, max 50)")
	command.Flags().BoolVar(&asJSON, "json", false, "print the raw JSON data object")
	return command
}

func (app *App) fileCommand() *cobra.Command {
	fileCommand := &cobra.Command{
		Use:   "file",
		Short: "Inspect indexed files",
	}
	var asJSON bool
	getCommand := &cobra.Command{
		Use:   "get <id>",
		Short: "Show one file's metadata and extracted text",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			fileID, err := strconv.ParseInt(arguments[0], 10, 64)
			if err != nil {
				return fmt.Errorf("file id must be a number, got %q", arguments[0])
			}
			return app.call(command, "files.get", map[string]any{"fileId": fileID}, asJSON,
				func(data json.RawMessage) error {
					var response struct {
						File struct {
							Path      string  `json:"path"`
							MimeType  string  `json:"mimeType"`
							SizeBytes int64   `json:"sizeBytes"`
							Status    string  `json:"status"`
							Error     *string `json:"error"`
						} `json:"file"`
						Chunks []struct {
							Text string `json:"text"`
						} `json:"chunks"`
					}
					if err := json.Unmarshal(data, &response); err != nil {
						return fmt.Errorf("decode file response: %w", err)
					}
					out := command.OutOrStdout()
					fmt.Fprintf(
						out,
						"%s\n%s · %d bytes · %s\n",
						response.File.Path,
						response.File.MimeType,
						response.File.SizeBytes,
						response.File.Status,
					)
					if response.File.Error != nil {
						fmt.Fprintf(out, "error: %s\n", *response.File.Error)
					}
					for _, chunk := range response.Chunks {
						if chunk.Text != "" {
							fmt.Fprintln(out, "---")
							fmt.Fprintln(out, chunk.Text)
						}
					}
					return nil
				})
		},
	}
	getCommand.Flags().BoolVar(&asJSON, "json", false, "print the raw JSON data object")
	fileCommand.AddCommand(getCommand)
	return fileCommand
}

func (app *App) serviceCommand() *cobra.Command {
	serviceCommand := &cobra.Command{
		Use:   "service",
		Short: "Install or uninstall the background daemon service",
	}

	installCommand := &cobra.Command{
		Use:   "install",
		Short: "Write the launchd/systemd user unit for hindsightd",
		RunE: func(command *cobra.Command, arguments []string) error {
			cliPath, err := os.Executable()
			if err != nil {
				return fmt.Errorf("locate executable: %w", err)
			}
			daemonPath := filepath.Join(filepath.Dir(cliPath), "hindsightd")
			if _, err := os.Stat(daemonPath); err != nil {
				return fmt.Errorf("hindsightd not found beside this binary at %s", daemonPath)
			}

			unitPath, err := platform.DefaultServiceUnitPath()
			if err != nil {
				return err
			}
			unitContent, err := platform.ServiceUnitContent(daemonPath)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(unitPath), 0755); err != nil {
				return fmt.Errorf("create service directory: %w", err)
			}
			if err := os.WriteFile(unitPath, []byte(unitContent), 0644); err != nil {
				return fmt.Errorf("write service unit: %w", err)
			}

			activate, _ := platform.ServiceActivationCommands(unitPath)
			out := command.OutOrStdout()
			fmt.Fprintf(out, "service unit written to %s\n", unitPath)
			fmt.Fprintf(out, "activate it with:\n  %s\n", activate)
			return nil
		},
	}

	uninstallCommand := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove the launchd/systemd user unit",
		RunE: func(command *cobra.Command, arguments []string) error {
			unitPath, err := platform.DefaultServiceUnitPath()
			if err != nil {
				return err
			}
			_, deactivate := platform.ServiceActivationCommands(unitPath)
			out := command.OutOrStdout()
			if _, err := os.Stat(unitPath); os.IsNotExist(err) {
				fmt.Fprintln(out, "no service unit installed")
				return nil
			}
			fmt.Fprintf(out, "deactivate the running service first if needed:\n  %s\n", deactivate)
			if err := os.Remove(unitPath); err != nil {
				return fmt.Errorf("remove service unit: %w", err)
			}
			fmt.Fprintf(out, "service unit removed from %s\n", unitPath)
			return nil
		},
	}

	serviceCommand.AddCommand(installCommand, uninstallCommand)
	return serviceCommand
}
