package integrations

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/config"
	modeldownload "github.com/hindsight-app/hindsight/internal/integrations/modelDownload"
)

func loadConfigWithNetworkDisabled(t *testing.T) *config.Config {
	t.Helper()
	t.Setenv("HINDSIGHT_DATA_DIR", t.TempDir())
	t.Setenv("HINDSIGHT_DISABLE_NETWORK", "true")
	configuration, err := config.Load()
	require.NoError(t, err)
	return configuration
}

func TestEnsureModelFilesHonorsNetworkDisabled(t *testing.T) {
	configuration := loadConfigWithNetworkDisabled(t)
	downloader := modeldownload.NewModelDownloader(configuration)

	err := downloader.EnsureModelFiles(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "HINDSIGHT_DISABLE_NETWORK",
		"missing model with network disabled must fail loudly, never dial")
}

// A file with the wrong content must fail checksum verification and, with the
// network disabled, refuse to be used.
func TestEnsureModelFilesRejectsChecksumMismatch(t *testing.T) {
	configuration := loadConfigWithNetworkDisabled(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(configuration.ModelPath()), 0700))
	require.NoError(t, os.WriteFile(configuration.ModelPath(), []byte("tampered model bytes"), 0600))
	require.NoError(t, os.WriteFile(configuration.VocabularyPath(), []byte("tampered vocab"), 0600))

	downloader := modeldownload.NewModelDownloader(configuration)
	err := downloader.EnsureModelFiles(context.Background())
	require.Error(t, err, "checksum-mismatched files must never be accepted")
}

func TestPinnedChecksumsAreWellFormed(t *testing.T) {
	require.Len(t, config.GetModelChecksumSHA256(), 64)
	require.Len(t, config.GetVocabularyChecksumSHA256(), 64)
	require.Contains(t, config.GetModelDownloadURL(), "https://")
	require.Contains(t, config.GetVocabularyDownloadURL(), "https://")
}
