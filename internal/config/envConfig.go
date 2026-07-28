package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/go-playground/validator/v10"

	"github.com/hindsight-app/hindsight/internal/platform"
)

// Config holds the resolved runtime configuration. Fields stay unexported and
// are read through the getters below; validation lives on the tagged
// configRules mirror so the getter encapsulation is preserved.
type Config struct {
	dataDirectory        string
	socketPath           string
	logLevel             string
	logFormat            string
	workerCount          int
	ocrEngine            string
	embeddingsEnabled    bool
	modelPath            string
	networkDisabled      bool
	maxFileSizeMegabytes int
	extractTimeout       time.Duration
	searchTimeout        time.Duration
	throttleOnBattery    bool
}

// fileConfig mirrors Config with pointer fields so TOML can tell "absent" from "zero value".
type fileConfig struct {
	SocketPath           *string `toml:"socket_path"`
	LogLevel             *string `toml:"log_level"`
	LogFormat            *string `toml:"log_format"`
	Workers              *int    `toml:"workers"`
	OCREngine            *string `toml:"ocr_engine"`
	Embeddings           *bool   `toml:"embeddings"`
	ModelPath            *string `toml:"model_path"`
	DisableNetwork       *bool   `toml:"disable_network"`
	MaxFileSizeMegabytes *int    `toml:"max_file_mb"`
	ExtractTimeoutSecs   *int    `toml:"extract_timeout_s"`
	SearchTimeoutMillis  *int    `toml:"search_timeout_ms"`
	ThrottleOnBattery    *bool   `toml:"throttle_on_battery"`
}

// Load() defaults; the full valid set is enforced by the Validate() tags.
const (
	logLevelInfo  = "info"
	logFormatAuto = "auto"
	ocrEngineAuto = "auto"
)

func Load() (*Config, error) {
	configuration := &Config{
		dataDirectory:        platform.DefaultDataDirectory(),
		socketPath:           platform.DefaultSocketPath(),
		logLevel:             logLevelInfo,
		logFormat:            logFormatAuto,
		workerCount:          max(1, runtime.NumCPU()-1),
		ocrEngine:            ocrEngineAuto,
		embeddingsEnabled:    true,
		modelPath:            "",
		networkDisabled:      false,
		maxFileSizeMegabytes: 100,
		extractTimeout:       60 * time.Second,
		searchTimeout:        500 * time.Millisecond,
		throttleOnBattery:    true,
	}

	// Data dir resolves before the TOML file it locates, so it is env-only (DECISIONS #6).
	configuration.dataDirectory = getEnvWithDefault(
		"HINDSIGHT_DATA_DIR",
		configuration.dataDirectory,
	)

	if err := configuration.applyTOML(filepath.Join(configuration.dataDirectory, "config.toml")); err != nil {
		return nil, err
	}
	if err := configuration.applyEnvironment(); err != nil {
		return nil, err
	}
	if configuration.modelPath == "" {
		configuration.modelPath = filepath.Join(
			configuration.dataDirectory,
			"models",
			"minilm-l6-v2.onnx",
		)
	}
	return configuration, nil
}

func (configuration *Config) applyTOML(tomlPath string) error {
	raw, err := os.ReadFile(tomlPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read config file %s: %w", tomlPath, err)
	}
	var parsed fileConfig
	if err := toml.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("parse config file %s: %w", tomlPath, err)
	}
	if parsed.SocketPath != nil {
		configuration.socketPath = *parsed.SocketPath
	}
	if parsed.LogLevel != nil {
		configuration.logLevel = *parsed.LogLevel
	}
	if parsed.LogFormat != nil {
		configuration.logFormat = *parsed.LogFormat
	}
	if parsed.Workers != nil {
		configuration.workerCount = *parsed.Workers
	}
	if parsed.OCREngine != nil {
		configuration.ocrEngine = *parsed.OCREngine
	}
	if parsed.Embeddings != nil {
		configuration.embeddingsEnabled = *parsed.Embeddings
	}
	if parsed.ModelPath != nil {
		configuration.modelPath = *parsed.ModelPath
	}
	if parsed.DisableNetwork != nil {
		configuration.networkDisabled = *parsed.DisableNetwork
	}
	if parsed.MaxFileSizeMegabytes != nil {
		configuration.maxFileSizeMegabytes = *parsed.MaxFileSizeMegabytes
	}
	if parsed.ExtractTimeoutSecs != nil {
		configuration.extractTimeout = time.Duration(*parsed.ExtractTimeoutSecs) * time.Second
	}
	if parsed.SearchTimeoutMillis != nil {
		configuration.searchTimeout = time.Duration(*parsed.SearchTimeoutMillis) * time.Millisecond
	}
	if parsed.ThrottleOnBattery != nil {
		configuration.throttleOnBattery = *parsed.ThrottleOnBattery
	}
	return nil
}

func GetEnvByKey(key string) string { return os.Getenv(key) }

// GetAllEnvVars is the enumeration escape hatch — callers must not use
// os.Environ directly. Each entry is "KEY=VALUE".
func GetAllEnvVars() []string { return os.Environ() }

func getEnvWithDefault(key, defaultValue string) string {
	if value := GetEnvByKey(key); value != "" {
		return value
	}
	return defaultValue
}

func (configuration *Config) applyEnvironment() error {
	var problems []error

	applyString := func(name string, target *string) {
		*target = getEnvWithDefault(name, *target)
	}
	applyBool := func(name string, target *bool) {
		if value := GetEnvByKey(name); value != "" {
			parsed, err := strconv.ParseBool(value)
			if err != nil {
				problems = append(problems, fmt.Errorf("%s must be a boolean, got %q", name, value))
				return
			}
			*target = parsed
		}
	}
	applyInt := func(name string, target *int) {
		if value := GetEnvByKey(name); value != "" {
			parsed, err := strconv.Atoi(value)
			if err != nil {
				problems = append(
					problems,
					fmt.Errorf("%s must be an integer, got %q", name, value),
				)
				return
			}
			*target = parsed
		}
	}

	applyString("HINDSIGHT_SOCKET_PATH", &configuration.socketPath)
	applyString("HINDSIGHT_LOG_LEVEL", &configuration.logLevel)
	applyString("HINDSIGHT_LOG_FORMAT", &configuration.logFormat)
	applyInt("HINDSIGHT_WORKERS", &configuration.workerCount)
	applyString("HINDSIGHT_OCR_ENGINE", &configuration.ocrEngine)
	applyBool("HINDSIGHT_EMBEDDINGS", &configuration.embeddingsEnabled)
	applyString("HINDSIGHT_MODEL_PATH", &configuration.modelPath)
	applyBool("HINDSIGHT_DISABLE_NETWORK", &configuration.networkDisabled)
	applyInt("HINDSIGHT_MAX_FILE_MB", &configuration.maxFileSizeMegabytes)

	extractTimeoutSecs := int(configuration.extractTimeout / time.Second)
	searchTimeoutMillis := int(configuration.searchTimeout / time.Millisecond)
	applyInt("HINDSIGHT_EXTRACT_TIMEOUT_S", &extractTimeoutSecs)
	applyInt("HINDSIGHT_SEARCH_TIMEOUT_MS", &searchTimeoutMillis)
	configuration.extractTimeout = time.Duration(extractTimeoutSecs) * time.Second
	configuration.searchTimeout = time.Duration(searchTimeoutMillis) * time.Millisecond

	applyBool("HINDSIGHT_THROTTLE_ON_BATTERY", &configuration.throttleOnBattery)

	return errors.Join(problems...)
}

// validatedField pairs one resolved config value with its validator tag and
// the environment variable a bad value maps to, for a clear message.
type validatedField struct {
	value          any
	rule           string
	environmentVar string
}

// Validate runs every field through go-playground/validator and returns one
// clear, joined error naming the offending environment variable per problem.
func (configuration *Config) Validate() error {
	configValidator := validator.New()

	fields := []validatedField{
		{configuration.dataDirectory, "required", "HINDSIGHT_DATA_DIR"},
		{configuration.socketPath, "required", "HINDSIGHT_SOCKET_PATH"},
		{configuration.logLevel, "oneof=debug info warn error", "HINDSIGHT_LOG_LEVEL"},
		{configuration.logFormat, "oneof=json console auto", "HINDSIGHT_LOG_FORMAT"},
		{configuration.workerCount, "gte=1", "HINDSIGHT_WORKERS"},
		{configuration.ocrEngine, "oneof=auto tesseract none", "HINDSIGHT_OCR_ENGINE"},
		{configuration.maxFileSizeMegabytes, "gte=1", "HINDSIGHT_MAX_FILE_MB"},
		{int64(configuration.extractTimeout), "gt=0", "HINDSIGHT_EXTRACT_TIMEOUT_S"},
		{int64(configuration.searchTimeout), "gt=0", "HINDSIGHT_SEARCH_TIMEOUT_MS"},
	}
	var problems []error
	for _, field := range fields {
		if err := configValidator.Var(field.value, field.rule); err != nil {
			problems = append(problems, fmt.Errorf(
				"%s failed rule %q (got %v)", field.environmentVar, field.rule, field.value))
		}
	}
	return errors.Join(problems...)
}

func (configuration *Config) DataDirectory() string { return configuration.dataDirectory }

func (configuration *Config) SocketPath() string { return configuration.socketPath }

func (configuration *Config) LogLevel() string { return configuration.logLevel }

func (configuration *Config) LogFormat() string { return configuration.logFormat }

func (configuration *Config) WorkerCount() int { return configuration.workerCount }

func (configuration *Config) OCREngine() string { return configuration.ocrEngine }

func (configuration *Config) EmbeddingsEnabled() bool { return configuration.embeddingsEnabled }

func (configuration *Config) ModelPath() string { return configuration.modelPath }

func (configuration *Config) NetworkDisabled() bool { return configuration.networkDisabled }

func (configuration *Config) MaxFileSizeMegabytes() int { return configuration.maxFileSizeMegabytes }

func (configuration *Config) MaxFileSizeBytes() int64 {
	return int64(configuration.maxFileSizeMegabytes) * 1024 * 1024
}

func (configuration *Config) ExtractTimeout() time.Duration { return configuration.extractTimeout }

func (configuration *Config) SearchTimeout() time.Duration { return configuration.searchTimeout }

func (configuration *Config) ThrottleOnBattery() bool { return configuration.throttleOnBattery }

func (configuration *Config) DatabasePath() string {
	return filepath.Join(configuration.dataDirectory, "sqlite.db")
}

func (configuration *Config) BleveDirectory() string {
	return filepath.Join(configuration.dataDirectory, "bleve")
}

func (configuration *Config) VectorDirectory() string {
	return filepath.Join(configuration.dataDirectory, "vectors")
}

func (configuration *Config) ThumbnailDirectory() string {
	return filepath.Join(configuration.dataDirectory, "thumbnails")
}

func (configuration *Config) LogDirectory() string {
	return filepath.Join(configuration.dataDirectory, "logs")
}

func (configuration *Config) ModelDirectory() string {
	return filepath.Join(configuration.dataDirectory, "models")
}

func (configuration *Config) VocabularyPath() string {
	return filepath.Join(configuration.ModelDirectory(), "vocab.txt")
}
