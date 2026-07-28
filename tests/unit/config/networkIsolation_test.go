package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Success criterion 6 / Agent Rule 14: HTTP execution exists only in
// internal/integrations/modelDownload; internal/utils/http.go may build
// requests but never dial. This test scans every production source file for
// net/http usage outside those two locations.
func TestNetworkCodeConfinedToModelDownload(t *testing.T) {
	repositoryRoot := repositoryRootFromTest(t)

	allowedPaths := []string{
		filepath.Join("internal", "integrations", "modelDownload"),
		filepath.Join("internal", "utils", "http.go"),
	}

	var violations []string
	for _, sourceTree := range []string{"internal", "cmd"} {
		root := filepath.Join(repositoryRoot, sourceTree)
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			for _, allowed := range allowedPaths {
				if strings.Contains(path, allowed) {
					return nil
				}
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			source := string(raw)
			if strings.Contains(source, `"net/http"`) ||
				strings.Contains(source, "http.Get(") ||
				strings.Contains(source, "http.Post(") ||
				strings.Contains(source, "http.Client{") {
				violations = append(violations, path)
			}
			return nil
		})
		require.NoError(t, err)
	}
	require.Empty(t, violations, "net/http usage found outside internal/integrations/modelDownload")
}

func repositoryRootFromTest(t *testing.T) string {
	t.Helper()
	workingDirectory, err := os.Getwd()
	require.NoError(t, err)
	return filepath.Join(workingDirectory, "..", "..", "..")
}
