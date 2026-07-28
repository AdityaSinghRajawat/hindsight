package services

import (
	"context"
	"time"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/pipeline/extractors"
	"github.com/hindsight-app/hindsight/internal/repositories"
	fulltextstore "github.com/hindsight-app/hindsight/internal/stores/fulltextstore"
	vectorstore "github.com/hindsight-app/hindsight/internal/stores/vectorstore"
	"github.com/hindsight-app/hindsight/internal/utils"
)

// FolderScanner is the pipeline capability indexService consumes for rescans.
type FolderScanner interface {
	ScanFolder(ctx context.Context, folder models.Folder) (discovered int, enqueued int, err error)
}

// FolderWatcher keeps live fsnotify coverage in sync with the watched-folder
// set; implemented by pipeline/watcher.FileSystemWatcher and always injected.
type FolderWatcher interface {
	Watch(ctx context.Context, root string) error
	Unwatch(ctx context.Context, root string) error
}

// ExtractorRegistry routes MIME types to extractors; implemented by
// pipeline/extractors.Registry.
type ExtractorRegistry interface {
	ExtractorForMime(mimeType string) (extractors.Extractor, models.FileTypeCategory, bool)
}

// ThumbnailGenerator renders the cached preview artifact for image results;
// implemented by pipeline/extractors.ThumbnailGenerator. A nil generator
// simply produces results without thumbnails.
type ThumbnailGenerator interface {
	Generate(ctx context.Context, filePath string, contentHash string) (string, error)
}

// Embedder is the semantic capability services consume; implemented by
// pipeline/embeddings (OnnxEmbedder in production, NoopEmbedder in tests).
// A nil or unready embedder degrades search to BM25-only.
type Embedder interface {
	Ready() bool
	EmbedBatch(ctx context.Context, texts []string) ([][]float32, error)
}

// TextChunker splits extracted text into overlapping searchable units;
// implemented by pipeline/embeddings.TextChunker.
type TextChunker interface {
	ChunkText(text string) []models.Chunk
}

type IndexService struct {
	configuration      *config.Config
	fileRepository     *repositories.FileRepository
	queueRepository    *repositories.QueueRepository
	transactionManager *repositories.TransactionManager
	fullTextStore      *fulltextstore.FullTextStore
	vectorStore        *vectorstore.VectorStore
	folderScanner      FolderScanner
	folderWatcher      FolderWatcher
	startTime          time.Time
}

func NewIndexService(
	configuration *config.Config,
	fileRepository *repositories.FileRepository,
	queueRepository *repositories.QueueRepository,
	transactionManager *repositories.TransactionManager,
	fullTextStore *fulltextstore.FullTextStore,
	vectorStore *vectorstore.VectorStore,
	folderScanner FolderScanner,
	folderWatcher FolderWatcher,
	startTime time.Time,
) *IndexService {
	return &IndexService{
		configuration:      configuration,
		fileRepository:     fileRepository,
		queueRepository:    queueRepository,
		transactionManager: transactionManager,
		fullTextStore:      fullTextStore,
		vectorStore:        vectorStore,
		folderScanner:      folderScanner,
		folderWatcher:      folderWatcher,
		startTime:          startTime,
	}
}

type SearchService struct {
	configuration       *config.Config
	fileRepository      *repositories.FileRepository
	settingsRepository  *repositories.SettingsRepository
	fullTextStore       *fulltextstore.FullTextStore
	vectorStore         *vectorstore.VectorStore
	embedder            Embedder
	queryEmbeddingCache *utils.Cache[[]float32]
}

func NewSearchService(
	configuration *config.Config,
	fileRepository *repositories.FileRepository,
	settingsRepository *repositories.SettingsRepository,
	fullTextStore *fulltextstore.FullTextStore,
	vectorStore *vectorstore.VectorStore,
	embedder Embedder,
	queryEmbeddingCache *utils.Cache[[]float32],
) *SearchService {
	return &SearchService{
		configuration:       configuration,
		fileRepository:      fileRepository,
		settingsRepository:  settingsRepository,
		fullTextStore:       fullTextStore,
		vectorStore:         vectorStore,
		embedder:            embedder,
		queryEmbeddingCache: queryEmbeddingCache,
	}
}

// rankedChunk is one candidate in the search-ranking pipeline (fusion, boosts,
// pagination) before it is hydrated into a customtypes.SearchResult.
type rankedChunk struct {
	chunkID          int64
	fileID           int64
	score            float64
	modifiedAt       int64
	textFragmentHTML string
}

type FileService struct {
	configuration      *config.Config
	fileRepository     *repositories.FileRepository
	queueRepository    *repositories.QueueRepository
	transactionManager *repositories.TransactionManager
	fullTextStore      *fulltextstore.FullTextStore
	vectorStore        *vectorstore.VectorStore
	extractorRegistry  ExtractorRegistry
	thumbnailGenerator ThumbnailGenerator
	textChunker        TextChunker
	embedder           Embedder
}

func NewFileService(
	configuration *config.Config,
	fileRepository *repositories.FileRepository,
	queueRepository *repositories.QueueRepository,
	transactionManager *repositories.TransactionManager,
	fullTextStore *fulltextstore.FullTextStore,
	vectorStore *vectorstore.VectorStore,
	extractorRegistry ExtractorRegistry,
	thumbnailGenerator ThumbnailGenerator,
	textChunker TextChunker,
	embedder Embedder,
) *FileService {
	return &FileService{
		configuration:      configuration,
		fileRepository:     fileRepository,
		queueRepository:    queueRepository,
		transactionManager: transactionManager,
		fullTextStore:      fullTextStore,
		vectorStore:        vectorStore,
		extractorRegistry:  extractorRegistry,
		thumbnailGenerator: thumbnailGenerator,
		textChunker:        textChunker,
		embedder:           embedder,
	}
}
