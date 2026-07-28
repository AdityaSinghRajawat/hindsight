package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

func DefaultDataDirectory() string {
	configDirectory, err := os.UserConfigDir()
	if err != nil {
		homeDirectory, homeErr := os.UserHomeDir()
		if homeErr != nil {
			return filepath.Join(".", "hindsight-data")
		}
		return filepath.Join(homeDirectory, ".hindsight")
	}
	return filepath.Join(configDirectory, "hindsight")
}

func DefaultSocketPath() string {
	return filepath.Join(DefaultDataDirectory(), "hindsightd.sock")
}

// DefaultServiceUnitPath is where `hindsight service install` writes the
// user-level service definition.
func DefaultServiceUnitPath() (string, error) {
	homeDirectory, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(
			homeDirectory,
			"Library",
			"LaunchAgents",
			"com.hindsight.hindsightd.plist",
		), nil
	case "linux":
		return filepath.Join(homeDirectory, ".config", "systemd", "user", "hindsightd.service"), nil
	default:
		return "", fmt.Errorf("service install is not supported on %s yet", runtime.GOOS)
	}
}

// ServiceUnitContent renders the per-OS service definition for the daemon.
func ServiceUnitContent(daemonPath string) (string, error) {
	switch runtime.GOOS {
	case "darwin":
		return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>com.hindsight.hindsightd</string>
	<key>ProgramArguments</key><array><string>` + daemonPath + `</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><true/>
	<key>ProcessType</key><string>Background</string>
</dict>
</plist>
`, nil
	case "linux":
		return `[Unit]
Description=HINDSIGHT local search daemon

[Service]
ExecStart=` + daemonPath + `
Restart=on-failure

[Install]
WantedBy=default.target
`, nil
	default:
		return "", fmt.Errorf("service install is not supported on %s yet", runtime.GOOS)
	}
}

// ServiceActivationCommands returns the commands the user runs to load and
// unload the installed unit; hindsight prints them rather than executing
// system tools itself (see DECISIONS.md #22).
func ServiceActivationCommands(unitPath string) (activate string, deactivate string) {
	switch runtime.GOOS {
	case "darwin":
		return "launchctl load -w " + unitPath, "launchctl unload " + unitPath
	case "linux":
		return "systemctl --user enable --now hindsightd", "systemctl --user disable --now hindsightd"
	default:
		return "", ""
	}
}
