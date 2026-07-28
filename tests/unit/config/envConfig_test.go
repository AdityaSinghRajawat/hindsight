package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	appconfig "github.com/hindsight-app/hindsight/internal/config"
)

func loadWithCleanEnvironment(t *testing.T, dataDirectory string) *appconfig.Config {
	t.Helper()
	t.Setenv("HINDSIGHT_DATA_DIR", dataDirectory)
	for _, name := range []string{
		"HINDSIGHT_SOCKET_PATH", "HINDSIGHT_LOG_LEVEL", "HINDSIGHT_LOG_FORMAT",
		"HINDSIGHT_WORKERS", "HINDSIGHT_OCR_ENGINE", "HINDSIGHT_EMBEDDINGS",
		"HINDSIGHT_MODEL_PATH", "HINDSIGHT_DISABLE_NETWORK", "HINDSIGHT_MAX_FILE_MB",
		"HINDSIGHT_EXTRACT_TIMEOUT_S", "HINDSIGHT_SEARCH_TIMEOUT_MS", "HINDSIGHT_THROTTLE_ON_BATTERY",
	} {
		t.Setenv(name, "")
	}
	configuration, err := appconfig.Load()
	require.NoError(t, err)
	return configuration
}

func TestLoadDefaults(t *testing.T) {
	dataDirectory := t.TempDir()
	configuration := loadWithCleanEnvironment(t, dataDirectory)

	require.Equal(t, dataDirectory, configuration.DataDirectory())
	require.Equal(t, "info", configuration.LogLevel())
	require.Equal(t, "auto", configuration.LogFormat())
	require.Equal(t, "auto", configuration.OCREngine())
	require.True(t, configuration.EmbeddingsEnabled())
	require.False(t, configuration.NetworkDisabled())
	require.True(t, configuration.ThrottleOnBattery())
	require.Equal(t, 100, configuration.MaxFileSizeMegabytes())
	require.Equal(t, 60*time.Second, configuration.ExtractTimeout())
	require.Equal(t, 500*time.Millisecond, configuration.SearchTimeout())
	require.GreaterOrEqual(t, configuration.WorkerCount(), 1)
	require.Equal(t, filepath.Join(dataDirectory, "sqlite.db"), configuration.DatabasePath())
	require.Equal(t, filepath.Join(dataDirectory, "models", "minilm-l6-v2.onnx"), configuration.ModelPath())
	require.NoError(t, configuration.Validate())
}

func TestEnvironmentOverrides(t *testing.T) {
	dataDirectory := t.TempDir()
	t.Setenv("HINDSIGHT_WORKERS", "3")
	t.Setenv("HINDSIGHT_SEARCH_TIMEOUT_MS", "250")
	t.Setenv("HINDSIGHT_EMBEDDINGS", "false")
	t.Setenv("HINDSIGHT_OCR_ENGINE", "none")
	configuration := loadWithCleanEnvironmentPartial(t, dataDirectory)

	require.Equal(t, 3, configuration.WorkerCount())
	require.Equal(t, 250*time.Millisecond, configuration.SearchTimeout())
	require.False(t, configuration.EmbeddingsEnabled())
	require.Equal(t, "none", configuration.OCREngine())
}

func loadWithCleanEnvironmentPartial(t *testing.T, dataDirectory string) *appconfig.Config {
	t.Helper()
	t.Setenv("HINDSIGHT_DATA_DIR", dataDirectory)
	configuration, err := appconfig.Load()
	require.NoError(t, err)
	return configuration
}

func TestTOMLMergeAndEnvPrecedence(t *testing.T) {
	dataDirectory := t.TempDir()
	tomlContent := "workers = 7\nsearch_timeout_ms = 321\nlog_level = \"debug\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dataDirectory, "config.toml"), []byte(tomlContent), 0600))

	t.Setenv("HINDSIGHT_DATA_DIR", dataDirectory)
	t.Setenv("HINDSIGHT_WORKERS", "2") // env must beat TOML
	configuration, err := appconfig.Load()
	require.NoError(t, err)

	require.Equal(t, 2, configuration.WorkerCount())
	require.Equal(t, 321*time.Millisecond, configuration.SearchTimeout())
	require.Equal(t, "debug", configuration.LogLevel())
}

func TestLoadRejectsMalformedEnvironmentValues(t *testing.T) {
	t.Setenv("HINDSIGHT_DATA_DIR", t.TempDir())
	t.Setenv("HINDSIGHT_WORKERS", "not-a-number")
	_, err := appconfig.Load()
	require.Error(t, err)
	require.Contains(t, err.Error(), "HINDSIGHT_WORKERS")
}

func TestValidateReportsEveryProblem(t *testing.T) {
	dataDirectory := t.TempDir()
	t.Setenv("HINDSIGHT_DATA_DIR", dataDirectory)
	t.Setenv("HINDSIGHT_LOG_LEVEL", "loud")
	t.Setenv("HINDSIGHT_OCR_ENGINE", "carrier-pigeon")
	t.Setenv("HINDSIGHT_WORKERS", "0")
	configuration, err := appconfig.Load()
	require.NoError(t, err)

	err = configuration.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "HINDSIGHT_LOG_LEVEL")
	require.Contains(t, err.Error(), "HINDSIGHT_OCR_ENGINE")
	require.Contains(t, err.Error(), "HINDSIGHT_WORKERS")
}

func TestErrorCodeGetters(t *testing.T) {
	require.Equal(t, appconfig.CustomErrorCode("BAD_REQUEST"), appconfig.GetErrCodeBadRequest())
	require.Equal(t, appconfig.CustomErrorCode("INTERNAL_SERVER_ERROR"), appconfig.GetErrCodeInternalServerError())
	require.Equal(t, appconfig.CustomErrorCode("RECORD_NOT_FOUND"), appconfig.GetErrCodeRecordNotFound())
	require.Equal(t, appconfig.CustomErrorCode("CONFLICT"), appconfig.GetErrCodeConflict())
	require.Equal(t, appconfig.CustomErrorCode("SERVICE_UNAVAILABLE"), appconfig.GetErrCodeUnavailable())
	require.Equal(t, appconfig.CustomErrorCode("PAYLOAD_TOO_LARGE"), appconfig.GetErrCodePayloadTooLarge())
	require.Equal(t, appconfig.CustomErrorCode("REQUEST_TIMEOUT"), appconfig.GetErrCodeRequestTimeout())
}

func TestCustomErrorWrapsUnderlyingError(t *testing.T) {
	customError := appconfig.NewCustomError(appconfig.ErrRecordNotFound, appconfig.GetErrCodeRecordNotFound())
	require.Equal(t, appconfig.ErrRecordNotFound.Error(), customError.Error())
	require.ErrorIs(t, customError, appconfig.ErrRecordNotFound)
}

// The getter pattern is absolute (§9): os.Getenv outside internal/config is a
// review failure, enforced here.
func TestOsGetenvConfinedToConfigPackage(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	repositoryRoot := filepath.Join(filepath.Dir(thisFile), "..", "..", "..")

	var violations []string
	for _, sourceTree := range []string{"internal", "cmd", "scripts"} {
		root := filepath.Join(repositoryRoot, sourceTree)
		if _, err := os.Stat(root); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			if strings.Contains(path, filepath.Join("internal", "config")) {
				return nil
			}
			raw, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}
			if strings.Contains(string(raw), "os.Getenv") {
				violations = append(violations, path)
			}
			return nil
		})
		require.NoError(t, err)
	}
	require.Empty(t, violations, "os.Getenv must only be called inside internal/config")
}
