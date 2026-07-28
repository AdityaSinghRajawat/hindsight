package services

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/config"
	customtypes "github.com/hindsight-app/hindsight/internal/customTypes"
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/pipeline/embeddings"
	"github.com/hindsight-app/hindsight/internal/pipeline/extractors"
	"github.com/hindsight-app/hindsight/internal/pipeline/queue"
	"github.com/hindsight-app/hindsight/internal/pipeline/scanner"
	"github.com/hindsight-app/hindsight/internal/pipeline/watcher"
	"github.com/hindsight-app/hindsight/internal/repositories"
	appservices "github.com/hindsight-app/hindsight/internal/services"
	fulltextstore "github.com/hindsight-app/hindsight/internal/stores/fulltextstore"
	sqlitestore "github.com/hindsight-app/hindsight/internal/stores/sqlitestore"
	vectorstore "github.com/hindsight-app/hindsight/internal/stores/vectorstore"
	"github.com/hindsight-app/hindsight/internal/utils"
)

// testEngine wires the real Phase 1 stack: stores, repositories, extractors,
// queue, scanner, and services — everything except the RPC transport.
type testEngine struct {
	configuration      *config.Config
	fileService        *appservices.FileService
	indexService       *appservices.IndexService
	searchService      *appservices.SearchService
	persistentQueue    *queue.PersistentQueue
	fileRepository     *repositories.FileRepository
	queueRepository    *repositories.QueueRepository
	settingsRepository *repositories.SettingsRepository
	fullTextStore      *fulltextstore.FullTextStore
	vectorStore        *vectorstore.VectorStore
	cancelPipeline     context.CancelFunc
}

func startEngine(t *testing.T) *testEngine {
	t.Helper()
	dataDirectory := t.TempDir()
	t.Setenv("HINDSIGHT_DATA_DIR", dataDirectory)
	t.Setenv("HINDSIGHT_WORKERS", "2")
	configuration, err := config.Load()
	require.NoError(t, err)

	ctx := context.Background()
	sqliteStore := sqlitestore.NewSqliteStore(configuration.DatabasePath())
	require.NoError(t, sqliteStore.Open(ctx))
	require.NoError(t, sqliteStore.Migrate(ctx))
	fullTextStore := fulltextstore.NewFullTextStore(configuration.BleveDirectory())
	require.NoError(t, fullTextStore.Open())
	vectorStore := vectorstore.NewVectorStore(configuration.VectorDirectory())
	require.NoError(t, vectorStore.Open())

	database := sqliteStore.Database()
	fileRepository := repositories.NewFileRepository(database)
	queueRepository := repositories.NewQueueRepository(database)
	settingsRepository := repositories.NewSettingsRepository(database)
	transactionManager := repositories.NewTransactionManager(database)

	registry := extractors.NewRegistry()
	registry.Register("text", extractors.NewTextExtractor(configuration.MaxFileSizeBytes()))

	thumbnailGenerator := extractors.NewThumbnailGenerator(configuration.ThumbnailDirectory(), config.ThumbnailMaxPixels())
	textChunker := embeddings.NewTextChunker(config.ChunkTokenCount(), config.ChunkOverlapTokenCount())
	embedder := embeddings.NewNoopEmbedder(config.GetEmbeddingDimensions())
	fileService := appservices.NewFileService(configuration, fileRepository, queueRepository, transactionManager,
		fullTextStore, vectorStore, registry, thumbnailGenerator, textChunker, embedder)
	queryEmbeddingCache := utils.NewCache[[]float32](config.QueryEmbeddingCacheSize())
	searchService := appservices.NewSearchService(configuration, fileRepository, settingsRepository,
		fullTextStore, vectorStore, embedder, queryEmbeddingCache)

	logger := utils.NewLogger("error", "console", "")
	persistentQueue := queue.NewPersistentQueue(configuration, logger, queueRepository, fileService)
	folderScanner := scanner.NewReconciliationScanner(fileRepository, persistentQueue)
	indexService := appservices.NewIndexService(configuration, fileRepository, queueRepository, transactionManager,
		fullTextStore, vectorStore, folderScanner, noopFolderWatcher{}, time.Now())

	pipelineCtx, cancelPipeline := context.WithCancel(ctx)
	persistentQueue.Start(pipelineCtx)
	t.Cleanup(func() {
		cancelPipeline()
		persistentQueue.Drain()
		fullTextStore.Close()
		sqliteStore.Close()
	})

	return &testEngine{
		configuration:      configuration,
		fileService:        fileService,
		indexService:       indexService,
		searchService:      searchService,
		persistentQueue:    persistentQueue,
		fileRepository:     fileRepository,
		queueRepository:    queueRepository,
		settingsRepository: settingsRepository,
		fullTextStore:      fullTextStore,
		vectorStore:        vectorStore,
		cancelPipeline:     cancelPipeline,
	}
}

func (engine *testEngine) waitForQueueDrain(t *testing.T) {
	t.Helper()
	require.Eventually(t, func() bool {
		counts, err := engine.queueRepository.CountByStatus(context.Background())
		require.NoError(t, err)
		return counts[models.QueueJobStatusReady] == 0 && counts[models.QueueJobStatusClaimed] == 0
	}, 15*time.Second, 25*time.Millisecond, "queue never drained")
}

func writeCorpusFolder(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	files := map[string]string{
		"router.txt":   "Network: HomeNet_5G Pass: hunter2 — the wifi password lives on the router sticker",
		"mortgage.md":  "# Letter\nYour loan pre-approval from Meridian Bank is confirmed.",
		"nginx.log":    "nginx 502 bad gateway upstream timed out while reading response header",
		"shopping.txt": "milk eggs bread coffee",
	}
	for name, content := range files {
		require.NoError(t, os.WriteFile(filepath.Join(folder, name), []byte(content), 0644))
	}
	return folder
}

func TestAddFolderIndexesAndSearchFinds(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	result, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	require.Equal(t, 4, result.Discovered)
	require.NotZero(t, result.FolderID)
	engine.waitForQueueDrain(t)

	response, customErr := engine.searchService.Query(ctx, customtypes.SearchRequest{Query: "wifi password", Limit: 20})
	require.Nil(t, customErr)
	require.NotEmpty(t, response.Results)
	require.Equal(t, filepath.Join(corpus, "router.txt"), response.Results[0].Path)
	require.Contains(t, response.Results[0].SnippetHTML, "<mark>")
	require.False(t, response.Degraded.Semantic)

	response, customErr = engine.searchService.Query(ctx, customtypes.SearchRequest{Query: "loan pre-approval", Limit: 20})
	require.Nil(t, customErr)
	require.NotEmpty(t, response.Results)
	require.Equal(t, filepath.Join(corpus, "mortgage.md"), response.Results[0].Path)
}

func TestAddFolderValidation(t *testing.T) {
	engine := startEngine(t)
	ctx := context.Background()

	// The absolute-path rule is owned by the request DTO (ToFolderModel validates).
	_, err := (&customtypes.IndexAddFolderParams{Path: "relative/path"}).ToFolderModel()
	require.Error(t, err)

	// A nonexistent absolute path fails the service's filesystem check.
	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder("/definitely/not/a/real/folder-xyz"))
	require.Equal(t, config.GetErrCodeRecordNotFound(), customErr.ErrCode)

	corpus := writeCorpusFolder(t)
	_, customErr = engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	_, customErr = engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Equal(t, config.GetErrCodeConflict(), customErr.ErrCode)
}

func TestStatusReflectsIndexProgress(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	status, customErr := engine.indexService.Status(ctx)
	require.Nil(t, customErr)
	require.Equal(t, 4, status.FilesIndexed)
	require.Equal(t, 0, status.FilesPending)
	require.Equal(t, 0, status.FilesFailed)
	require.Equal(t, 0, status.QueueDepth)
	require.Len(t, status.Folders, 1)
	require.Equal(t, 4, status.Folders[0].FileCount)
	require.Equal(t, 2, status.Workers)
}

func TestRescanPicksUpNewAndChangedFiles(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	require.NoError(t, os.WriteFile(filepath.Join(corpus, "new.txt"),
		[]byte("a brand new parking permit document"), 0644))
	// mtime-based change detection needs a distinct timestamp
	changed := filepath.Join(corpus, "shopping.txt")
	require.NoError(t, os.WriteFile(changed, []byte("milk eggs bread coffee and now also parmesan"), 0644))
	future := time.Now().Add(2 * time.Second)
	require.NoError(t, os.Chtimes(changed, future, future))

	result, customErr := engine.indexService.Rescan(ctx, corpus)
	require.Nil(t, customErr)
	require.Equal(t, 2, result.Enqueued, "one new + one changed file")
	engine.waitForQueueDrain(t)

	response, customErr := engine.searchService.Query(ctx, customtypes.SearchRequest{Query: "parking permit", Limit: 20})
	require.Nil(t, customErr)
	require.NotEmpty(t, response.Results)
	require.Equal(t, filepath.Join(corpus, "new.txt"), response.Results[0].Path)
}

func TestDeletedFileIsMarkedMissingOnRescan(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	removed := filepath.Join(corpus, "shopping.txt")
	require.NoError(t, os.Remove(removed))
	_, customErr = engine.indexService.Rescan(ctx, corpus)
	require.Nil(t, customErr)

	fileList, customErr := engine.fileService.List(ctx, nil, nil, 100, "")
	require.Nil(t, customErr)
	var found bool
	for _, file := range fileList.Files {
		if file.Path == removed {
			found = true
			require.Equal(t, models.FileStatusMissing, file.Status)
		}
	}
	require.True(t, found)
}

func TestRemoveFolderPurgesIndex(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	result, customErr := engine.indexService.RemoveFolder(ctx, corpus)
	require.Nil(t, customErr)
	require.Equal(t, int64(4), result.RemovedFiles)

	response, customErr := engine.searchService.Query(ctx, customtypes.SearchRequest{Query: "wifi password", Limit: 20})
	require.Nil(t, customErr)
	require.Empty(t, response.Results, "removed folder must vanish from search")

	status, customErr := engine.indexService.Status(ctx)
	require.Nil(t, customErr)
	require.Zero(t, status.FilesIndexed)
	require.Empty(t, status.Folders)
}

func TestUnsupportedTypeGetsFilenameOnlyPartialIndexing(t *testing.T) {
	engine := startEngine(t)
	corpus := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(corpus, "vacation-photos.zip"), []byte("PK\x03\x04binary"), 0644))
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	fileList, customErr := engine.fileService.List(ctx, nil, nil, 10, "")
	require.Nil(t, customErr)
	require.Len(t, fileList.Files, 1)
	require.Equal(t, models.FileStatusPartial, fileList.Files[0].Status, "no extractor → partial, never failed")

	response, customErr := engine.searchService.Query(ctx, customtypes.SearchRequest{Query: "vacation", Limit: 20})
	require.Nil(t, customErr)
	require.NotEmpty(t, response.Results, "filename-only degradation must still match the filename")
}

func TestUnchangedContentSkipsReextraction(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	before, customErr := engine.fileService.List(ctx, nil, nil, 100, "")
	require.Nil(t, customErr)

	// touch mtime without changing content: scanner re-enqueues, executor skips by hash
	touched := filepath.Join(corpus, "router.txt")
	future := time.Now().Add(2 * time.Second)
	require.NoError(t, os.Chtimes(touched, future, future))
	result, customErr := engine.indexService.Rescan(ctx, corpus)
	require.Nil(t, customErr)
	require.Equal(t, 1, result.Enqueued)
	engine.waitForQueueDrain(t)

	after, customErr := engine.fileService.List(ctx, nil, nil, 100, "")
	require.Nil(t, customErr)
	require.Equal(t, len(before.Files), len(after.Files))
	response, customErr := engine.searchService.Query(ctx, customtypes.SearchRequest{Query: "wifi password", Limit: 20})
	require.Nil(t, customErr)
	require.NotEmpty(t, response.Results)
}

func TestSearchPagination(t *testing.T) {
	engine := startEngine(t)
	corpus := t.TempDir()
	for index := 0; index < 8; index++ {
		name := filepath.Join(corpus, "note"+string(rune('a'+index))+".txt")
		require.NoError(t, os.WriteFile(name, []byte("pagination fixture document number"), 0644))
	}
	ctx := context.Background()
	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	first, customErr := engine.searchService.Query(ctx, customtypes.SearchRequest{Query: "pagination fixture", Limit: 3})
	require.Nil(t, customErr)
	require.Len(t, first.Results, 3)
	require.NotNil(t, first.NextCursor)
	require.Equal(t, 8, first.Total)

	second, customErr := engine.searchService.Query(ctx, customtypes.SearchRequest{
		Query: "pagination fixture", Limit: 3, Cursor: *first.NextCursor,
	})
	require.Nil(t, customErr)
	require.Len(t, second.Results, 3)
	for _, firstResult := range first.Results {
		for _, secondResult := range second.Results {
			require.NotEqual(t, firstResult.ChunkID, secondResult.ChunkID, "pages must not overlap")
		}
	}
}

// unreadyEmbedder simulates a missing/undownloaded model.
// noopFolderWatcher satisfies the injected FolderWatcher dependency in tests,
// which exercise correctness through the reconciliation scan rather than live
// fsnotify events.
type noopFolderWatcher struct{}

func (noopFolderWatcher) Watch(context.Context, string) error   { return nil }
func (noopFolderWatcher) Unwatch(context.Context, string) error { return nil }

type unreadyEmbedder struct{}

func (unreadyEmbedder) Ready() bool { return false }

func (unreadyEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	return nil, context.Canceled
}

func TestSemanticBranchContributesAndFlagsHealthy(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t) // drains extract jobs, which enqueue embed jobs
	engine.waitForQueueDrain(t)

	// The noop embedder maps identical text to identical vectors, so querying
	// with a chunk's exact text guarantees a semantic top hit.
	exactText := "nginx 502 bad gateway upstream timed out while reading response header"
	response, customErr := engine.searchService.Query(ctx, customtypes.SearchRequest{Query: exactText, Limit: 20})
	require.Nil(t, customErr)
	require.False(t, response.Degraded.Semantic, "healthy semantic path must not be flagged degraded")
	require.NotEmpty(t, response.Results)
	require.Equal(t, filepath.Join(corpus, "nginx.log"), response.Results[0].Path)
}

func TestUnreadySemanticPathDegradesInsteadOfFailing(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	degradedSearch := appservices.NewSearchService(engine.configuration, engine.fileRepository,
		engine.settingsRepository, engine.fullTextStore, engine.vectorStore, unreadyEmbedder{},
		utils.NewCache[[]float32](config.QueryEmbeddingCacheSize()))
	response, customErr := degradedSearch.Query(ctx, customtypes.SearchRequest{Query: "wifi password", Limit: 20})
	require.Nil(t, customErr, "keyword results must still be served")
	require.True(t, response.Degraded.Semantic)
	require.NotEmpty(t, response.Results, "BM25 branch keeps working")
}

func TestRescanAllFoldersAndPruneQueue(t *testing.T) {
	engine := startEngine(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(writeCorpusFolder(t)))
	require.Nil(t, customErr)
	_, customErr = engine.indexService.AddFolder(ctx, models.NewFolder(writeCorpusFolder(t)))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	require.NoError(t, engine.indexService.RescanAllFolders(ctx))
	engine.waitForQueueDrain(t)

	pruned, err := engine.indexService.PruneQueue(ctx)
	require.NoError(t, err)
	require.Zero(t, pruned, "fresh done jobs are younger than the prune window")
}

func TestHandleFileEventDrivesIndexAndMissing(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	droppedPath := filepath.Join(corpus, "dropped.txt")
	require.NoError(t, os.WriteFile(droppedPath, []byte("dropped voucher for the ferry crossing"), 0644))
	engine.fileService.HandleFileEvent(ctx, watcher.FileEvent{Path: droppedPath, Kind: watcher.FileEventKindWritten})
	engine.waitForQueueDrain(t)

	response, customErr := engine.searchService.Query(ctx, customtypes.SearchRequest{Query: "ferry crossing voucher", Limit: 20})
	require.Nil(t, customErr)
	require.NotEmpty(t, response.Results)
	require.Equal(t, droppedPath, response.Results[0].Path)

	require.NoError(t, os.Remove(droppedPath))
	engine.fileService.HandleFileEvent(ctx, watcher.FileEvent{Path: droppedPath, Kind: watcher.FileEventKindRemoved})
	file, err := engine.fileRepository.FindByPath(ctx, droppedPath)
	require.NoError(t, err)
	require.Equal(t, models.FileStatusMissing, file.Status)
}

func TestRenameRelinksByContentHash(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	oldPath := filepath.Join(corpus, "mortgage.md")
	newPath := filepath.Join(corpus, "renamed-letter.md")
	original, err := engine.fileRepository.FindByPath(ctx, oldPath)
	require.NoError(t, err)

	require.NoError(t, os.Rename(oldPath, newPath))
	engine.fileService.HandleFileEvent(ctx, watcher.FileEvent{Path: oldPath, Kind: watcher.FileEventKindRemoved})
	engine.fileService.HandleFileEvent(ctx, watcher.FileEvent{Path: newPath, Kind: watcher.FileEventKindWritten})
	engine.waitForQueueDrain(t)

	relinked, err := engine.fileRepository.FindByPath(ctx, newPath)
	require.NoError(t, err)
	require.Equal(t, original.ID, relinked.ID, "rename must re-link the existing row, not create a new one")
	require.Equal(t, models.FileStatusIndexed, relinked.Status)
}

func TestRemoveJobPurgesFile(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	target := filepath.Join(corpus, "shopping.txt")
	_, err := engine.queueRepository.Enqueue(ctx, nil, models.QueueJob{
		Kind: models.QueueJobKindRemove, FilePath: target,
	})
	require.NoError(t, err)
	engine.waitForQueueDrain(t)

	purged, err := engine.fileRepository.FindByPath(ctx, target)
	require.NoError(t, err)
	require.Nil(t, purged, "remove job must soft-delete the file")
}

func TestMarkMissingAndJobFailureMirroring(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	target := filepath.Join(corpus, "nginx.log")
	require.NoError(t, engine.fileService.MarkMissing(ctx, target))
	file, err := engine.fileRepository.FindByPath(ctx, target)
	require.NoError(t, err)
	require.Equal(t, models.FileStatusMissing, file.Status)

	// An exhausted extract job mirrors its error onto the file row.
	engine.fileService.HandleJobFailure(ctx, models.QueueJob{
		Kind: models.QueueJobKindExtract, FilePath: target,
	}, context.DeadlineExceeded)
	file, err = engine.fileRepository.FindByPath(ctx, target)
	require.NoError(t, err)
	require.Equal(t, models.FileStatusFailed, file.Status)
	require.NotNil(t, file.ExtractionError)

	// A failure for a file that never got a row creates a failed row so the
	// status view can explain the miss.
	ghostPath := filepath.Join(corpus, "ghost.txt")
	engine.fileService.HandleJobFailure(ctx, models.QueueJob{
		Kind: models.QueueJobKindExtract, FilePath: ghostPath,
	}, context.DeadlineExceeded)
	ghost, err := engine.fileRepository.FindByPath(ctx, ghostPath)
	require.NoError(t, err)
	require.Equal(t, models.FileStatusFailed, ghost.Status)
}

func TestEnqueueUnembeddedBackfill(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	addResult, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	// Everything embedded already → backfill finds nothing.
	enqueued, err := engine.fileService.EnqueueUnembedded(ctx)
	require.NoError(t, err)
	require.Zero(t, enqueued)

	// Simulate a file indexed while the embedder was unavailable.
	staleFile, err := engine.fileRepository.UpsertFile(ctx, nil, models.File{
		FolderID: addResult.FolderID, Path: filepath.Join(corpus, "unembedded.txt"),
		SizeBytes: 10, MimeType: "text/plain", FileSystemModifiedAt: time.UnixMilli(1).UTC(),
		Status: models.FileStatusIndexed,
	})
	require.NoError(t, err)
	_, err = engine.fileRepository.ReplaceChunks(ctx, nil, staleFile.ID, []models.Chunk{
		{Text: "left behind without a vector", CharStart: 0, CharEnd: 28},
	})
	require.NoError(t, err)

	enqueued, err = engine.fileService.EnqueueUnembedded(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, enqueued)
	engine.waitForQueueDrain(t)

	remaining, err := engine.fileRepository.FilesWithUnembeddedChunks(ctx)
	require.NoError(t, err)
	require.Empty(t, remaining, "backfill must embed everything it enqueued")
}

func TestSearchFiltersApplyToBothBranches(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	otherCorpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	_, customErr = engine.indexService.AddFolder(ctx, models.NewFolder(otherCorpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)
	engine.waitForQueueDrain(t)

	response, customErr := engine.searchService.Query(ctx, customtypes.SearchRequest{
		Query: "wifi password", Limit: 20,
		Types:   []models.FileTypeCategory{models.FileTypeCategoryText},
		Folders: []string{corpus},
	})
	require.Nil(t, customErr)
	for _, result := range response.Results {
		require.True(t, strings.HasPrefix(result.Path, corpus), "folder filter must hold: %s", result.Path)
	}

	response, customErr = engine.searchService.Query(ctx, customtypes.SearchRequest{
		Query: "wifi password", Limit: 20,
		Types: []models.FileTypeCategory{models.FileTypeCategoryPDF},
	})
	require.Nil(t, customErr)
	require.Empty(t, response.Results, "type filter must exclude text files")

	past := time.UnixMilli(1).UTC()
	response, customErr = engine.searchService.Query(ctx, customtypes.SearchRequest{
		Query: "wifi password", Limit: 20, Before: &past,
	})
	require.Nil(t, customErr)
	require.Empty(t, response.Results, "time filter must exclude fresh files")
}

func TestFileGetAndReindex(t *testing.T) {
	engine := startEngine(t)
	corpus := writeCorpusFolder(t)
	ctx := context.Background()

	_, customErr := engine.indexService.AddFolder(ctx, models.NewFolder(corpus))
	require.Nil(t, customErr)
	engine.waitForQueueDrain(t)

	fileList, customErr := engine.fileService.List(ctx, nil, nil, 100, "")
	require.Nil(t, customErr)
	require.NotEmpty(t, fileList.Files)

	detail, customErr := engine.fileService.Get(ctx, fileList.Files[0].ID)
	require.Nil(t, customErr)
	require.Equal(t, fileList.Files[0].Path, detail.File.Path)
	require.NotEmpty(t, detail.Chunks)

	reindexResult, customErr := engine.fileService.Reindex(ctx, detail.File.ID)
	require.Nil(t, customErr)
	require.True(t, reindexResult.Enqueued)
	engine.waitForQueueDrain(t)

	_, customErr = engine.fileService.Get(ctx, 999999)
	require.Equal(t, config.GetErrCodeRecordNotFound(), customErr.ErrCode)
}
