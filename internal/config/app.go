package config

import "time"

// applicationConstants holds every fixed, non-environment tunable behind one
// private instance, reachable only through the getters below.
type applicationConstants struct {
	// Extraction & chunking
	chunkTokenCount         int
	chunkOverlapTokenCount  int
	scannedPDFTextThreshold int
	scannedPDFOCRPageLimit  int

	// Search & ranking
	reciprocalRankFusionConstant int
	snippetMaxCharacterCount     int
	searchResultLimitDefault     int
	searchResultLimitMax         int
	searchCandidateLimit         int
	recencyBoostWindow           time.Duration
	recencyBoostMultiplier       float64
	imageTypeBoostMultiplier     float64
	queryEmbeddingCacheSize      int
	thumbnailMaxPixels           int

	// Queue
	queueMaxAttempts      int
	queueBackoffBaseDelay time.Duration
	queueDonePruneAfter   time.Duration
	queueIdlePollInterval time.Duration

	// Watcher
	debounceWindow time.Duration

	// Scheduler
	reconciliationInterval    time.Duration
	queuePruneInterval        time.Duration
	scheduledJobTimeout       time.Duration
	schedulerJitterFraction   float64
	schedulerFirstRunDelayCap time.Duration

	// Lifecycle & RPC
	shutdownDrainTimeout time.Duration
	slowRequestTimeout   time.Duration
	rpcMaxLineBytes      int
	sqliteBusyTimeout    time.Duration

	// File listing & settings
	fileListLimitDefault           int
	fileListLimitMax               int
	settingKeySearchLoggingEnabled string

	// Generic pagination fallbacks (used when a caller does not override)
	paginationLimitDefault int
	paginationLimitMax     int

	// Logging
	sensitiveLogKeys    []string
	logFileName         string
	logFileMaxSizeBytes int64

	// Embedding model & ONNX runtime
	modelDownloadURL         string
	modelChecksumSHA256      string
	vocabularyDownloadURL    string
	vocabularyChecksumSHA256 string
	embeddingDimensions      int
	embeddingMaxTokenCount   int
	embeddingBatchSize       int
	onnxIdleUnloadAfter      time.Duration
	onnxLibrarySearchPaths   []string

	// Application
	applicationVersion string
}

var appConstants = applicationConstants{
	// Extraction & chunking
	chunkTokenCount:         500,
	chunkOverlapTokenCount:  80,
	scannedPDFTextThreshold: 50,
	scannedPDFOCRPageLimit:  10,

	// Search & ranking
	reciprocalRankFusionConstant: 60,
	snippetMaxCharacterCount:     240,
	searchResultLimitDefault:     20,
	searchResultLimitMax:         50,
	searchCandidateLimit:         100,
	recencyBoostWindow:           30 * 24 * time.Hour,
	recencyBoostMultiplier:       1.15,
	imageTypeBoostMultiplier:     1.05,
	queryEmbeddingCacheSize:      128,
	thumbnailMaxPixels:           512,

	// Queue
	queueMaxAttempts:      3,
	queueBackoffBaseDelay: 30 * time.Second,
	queueDonePruneAfter:   7 * 24 * time.Hour,
	queueIdlePollInterval: time.Second,

	// Watcher
	debounceWindow: 750 * time.Millisecond,

	// Scheduler
	reconciliationInterval:    6 * time.Hour,
	queuePruneInterval:        24 * time.Hour,
	scheduledJobTimeout:       10 * time.Minute,
	schedulerJitterFraction:   0.1,
	schedulerFirstRunDelayCap: 15 * time.Second,

	// Lifecycle & RPC
	shutdownDrainTimeout: 10 * time.Second,
	slowRequestTimeout:   2 * time.Minute,
	rpcMaxLineBytes:      10 * 1024 * 1024,
	sqliteBusyTimeout:    5 * time.Second,

	// File listing & settings
	fileListLimitDefault:           50,
	fileListLimitMax:               200,
	settingKeySearchLoggingEnabled: "search_logging_enabled",

	// Generic pagination fallbacks (used when a caller does not override)
	paginationLimitDefault: 20,
	paginationLimitMax:     100,

	// Logging
	sensitiveLogKeys:    []string{"query", "snippet", "text", "path"},
	logFileName:         "hindsightd.log",
	logFileMaxSizeBytes: 10 * 1024 * 1024,

	// Embedding model & ONNX runtime
	modelDownloadURL:         "https://huggingface.co/sentence-transformers/all-MiniLM-L6-v2/resolve/main/onnx/model.onnx",
	modelChecksumSHA256:      "6fd5d72fe4589f189f8ebc006442dbb529bb7ce38f8082112682524616046452",
	vocabularyDownloadURL:    "https://huggingface.co/sentence-transformers/all-MiniLM-L6-v2/resolve/main/vocab.txt",
	vocabularyChecksumSHA256: "07eced375cec144d27c900241f3e339478dec958f92fddbc551f295c992038a3",
	embeddingDimensions:      384,
	embeddingMaxTokenCount:   256,
	embeddingBatchSize:       32,
	onnxIdleUnloadAfter:      5 * time.Minute,
	onnxLibrarySearchPaths: []string{
		"libonnxruntime.dylib",
		"libonnxruntime.so",
		"onnxruntime.dll",
		"/opt/homebrew/lib/libonnxruntime.dylib",
		"/usr/local/lib/libonnxruntime.dylib",
		"/usr/lib/libonnxruntime.so",
		"/usr/local/lib/libonnxruntime.so",
	},

	// Application
	applicationVersion: "0.1.0",
}

func ChunkTokenCount() int { return appConstants.chunkTokenCount }

func ChunkOverlapTokenCount() int { return appConstants.chunkOverlapTokenCount }

func GetScannedPDFTextThreshold() int { return appConstants.scannedPDFTextThreshold }

func GetScannedPDFOCRPageLimit() int { return appConstants.scannedPDFOCRPageLimit }

func ReciprocalRankFusionConstant() int { return appConstants.reciprocalRankFusionConstant }

func SnippetMaxCharacterCount() int { return appConstants.snippetMaxCharacterCount }

func SearchResultLimitDefault() int { return appConstants.searchResultLimitDefault }

func SearchResultLimitMax() int { return appConstants.searchResultLimitMax }

func SearchCandidateLimit() int { return appConstants.searchCandidateLimit }

func RecencyBoostWindow() time.Duration { return appConstants.recencyBoostWindow }

func RecencyBoostMultiplier() float64 { return appConstants.recencyBoostMultiplier }

func ImageTypeBoostMultiplier() float64 { return appConstants.imageTypeBoostMultiplier }

func QueryEmbeddingCacheSize() int { return appConstants.queryEmbeddingCacheSize }

func ThumbnailMaxPixels() int { return appConstants.thumbnailMaxPixels }

func QueueMaxAttempts() int { return appConstants.queueMaxAttempts }

func QueueBackoffBaseDelay() time.Duration { return appConstants.queueBackoffBaseDelay }

func QueueDonePruneAfter() time.Duration { return appConstants.queueDonePruneAfter }

func QueueIdlePollInterval() time.Duration { return appConstants.queueIdlePollInterval }

func DebounceWindow() time.Duration { return appConstants.debounceWindow }

func ReconciliationInterval() time.Duration { return appConstants.reconciliationInterval }

func GetQueuePruneInterval() time.Duration { return appConstants.queuePruneInterval }

func GetScheduledJobTimeout() time.Duration { return appConstants.scheduledJobTimeout }

func GetSchedulerJitterFraction() float64 { return appConstants.schedulerJitterFraction }

func GetSchedulerFirstRunDelayCap() time.Duration { return appConstants.schedulerFirstRunDelayCap }

func ShutdownDrainTimeout() time.Duration { return appConstants.shutdownDrainTimeout }

func GetSlowRequestTimeout() time.Duration { return appConstants.slowRequestTimeout }

func GetRPCMaxLineBytes() int { return appConstants.rpcMaxLineBytes }

func GetSqliteBusyTimeout() time.Duration { return appConstants.sqliteBusyTimeout }

func FileListLimitDefault() int { return appConstants.fileListLimitDefault }

func FileListLimitMax() int { return appConstants.fileListLimitMax }

func PaginationLimitDefault() int { return appConstants.paginationLimitDefault }

func PaginationLimitMax() int { return appConstants.paginationLimitMax }

func SettingKeySearchLoggingEnabled() string { return appConstants.settingKeySearchLoggingEnabled }

func GetSensitiveLogKeys() []string {
	return append([]string(nil), appConstants.sensitiveLogKeys...)
}

func GetLogFileName() string { return appConstants.logFileName }

func GetLogFileMaxSizeBytes() int64 { return appConstants.logFileMaxSizeBytes }

func GetModelDownloadURL() string { return appConstants.modelDownloadURL }

func GetModelChecksumSHA256() string { return appConstants.modelChecksumSHA256 }

func GetVocabularyDownloadURL() string { return appConstants.vocabularyDownloadURL }

func GetVocabularyChecksumSHA256() string { return appConstants.vocabularyChecksumSHA256 }

func GetEmbeddingDimensions() int { return appConstants.embeddingDimensions }

func GetEmbeddingMaxTokenCount() int { return appConstants.embeddingMaxTokenCount }

func GetEmbeddingBatchSize() int { return appConstants.embeddingBatchSize }

func GetOnnxIdleUnloadAfter() time.Duration { return appConstants.onnxIdleUnloadAfter }

func GetOnnxLibrarySearchPaths() []string {
	return append([]string(nil), appConstants.onnxLibrarySearchPaths...)
}

func GetApplicationVersion() string { return appConstants.applicationVersion }
