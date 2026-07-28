package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/handlers"
	applevision "github.com/hindsight-app/hindsight/internal/integrations/appleVision"
	modeldownload "github.com/hindsight-app/hindsight/internal/integrations/modelDownload"
	onnxruntime "github.com/hindsight-app/hindsight/internal/integrations/onnxRuntime"
	"github.com/hindsight-app/hindsight/internal/integrations/poppler"
	"github.com/hindsight-app/hindsight/internal/integrations/tesseract"
	"github.com/hindsight-app/hindsight/internal/ipc/rpc"
	"github.com/hindsight-app/hindsight/internal/pipeline/embeddings"
	"github.com/hindsight-app/hindsight/internal/pipeline/extractors"
	"github.com/hindsight-app/hindsight/internal/pipeline/queue"
	"github.com/hindsight-app/hindsight/internal/pipeline/scanner"
	"github.com/hindsight-app/hindsight/internal/pipeline/watcher"
	"github.com/hindsight-app/hindsight/internal/repositories"
	"github.com/hindsight-app/hindsight/internal/scheduler"
	"github.com/hindsight-app/hindsight/internal/services"
	fulltextstore "github.com/hindsight-app/hindsight/internal/stores/fulltextstore"
	sqlitestore "github.com/hindsight-app/hindsight/internal/stores/sqlitestore"
	vectorstore "github.com/hindsight-app/hindsight/internal/stores/vectorstore"
	"github.com/hindsight-app/hindsight/internal/utils"
)

type App struct {
	configuration      *config.Config
	logger             *slog.Logger
	sqliteStore        *sqlitestore.SqliteStore
	fullTextStore      *fulltextstore.FullTextStore
	vectorStore        *vectorstore.VectorStore
	fileRepository     *repositories.FileRepository
	queueRepository    *repositories.QueueRepository
	settingsRepository *repositories.SettingsRepository
	transactionManager *repositories.TransactionManager
	ocrClient          extractors.OCRClient
	pdfTextEngine      extractors.PDFTextEngine
	modelDownloader    *modeldownload.ModelDownloader
	embeddingSession   *onnxruntime.EmbeddingSession
	embedder           services.Embedder
	textChunker        *embeddings.TextChunker
	extractorRegistry  *extractors.Registry
	thumbnailGenerator *extractors.ThumbnailGenerator
	fileService        *services.FileService
	indexService       *services.IndexService
	searchService      *services.SearchService
	persistentQueue    *queue.PersistentQueue
	folderScanner      *scanner.ReconciliationScanner
	fileSystemWatcher  *watcher.FileSystemWatcher
	cronManager        *scheduler.CronManager
	systemHandler      *handlers.SystemHandler
	indexHandler       *handlers.IndexHandler
	searchHandler      *handlers.SearchHandler
	filesHandler       *handlers.FilesHandler
	rpcServer          *rpc.Server
	shutdownRequested  chan struct{}
	shutdownOnce       sync.Once
}

func NewApp(configuration *config.Config) (*App, error) {
	app := &App{
		configuration:     configuration,
		shutdownRequested: make(chan struct{}),
	}
	if err := app.initDataDirectory(); err != nil {
		return nil, fmt.Errorf("init data directory: %w", err)
	}
	app.initLogger()
	if err := app.initStores(); err != nil {
		return nil, fmt.Errorf("init stores: %w", err)
	}
	app.initIntegrations()
	app.initRepositories()
	app.initServices()
	app.initPipeline()
	app.loadScheduledJobs()
	app.loadRPCServer()
	return app, nil
}

func (app *App) initDataDirectory() error {
	return os.MkdirAll(app.configuration.DataDirectory(), 0700)
}

func (app *App) initLogger() {
	app.logger = utils.NewLogger(
		app.configuration.LogLevel(),
		app.configuration.LogFormat(),
		app.configuration.LogDirectory(),
	)
}

func (app *App) initStores() error {
	ctx := context.Background()
	app.sqliteStore = sqlitestore.NewSqliteStore(app.configuration.DatabasePath())
	if err := app.sqliteStore.Open(ctx); err != nil {
		return fmt.Errorf("open sqlite store: %w", err)
	}
	if err := app.sqliteStore.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate sqlite store: %w", err)
	}
	app.fullTextStore = fulltextstore.NewFullTextStore(app.configuration.BleveDirectory())
	if err := app.fullTextStore.Open(); err != nil {
		return fmt.Errorf("open full-text store: %w", err)
	}
	app.vectorStore = vectorstore.NewVectorStore(app.configuration.VectorDirectory())
	if err := app.vectorStore.Open(); err != nil {
		return fmt.Errorf("open vector store: %w", err)
	}
	return nil
}

// initIntegrations selects the platform OCR engine per configuration and
// locates the poppler binaries; every miss degrades quality, never startup.
func (app *App) initIntegrations() {
	app.ocrClient = app.selectOCRClient()
	if popplerClient, err := poppler.NewPdfToTextClient(); err == nil {
		app.pdfTextEngine = popplerClient
	} else {
		utils.LogInfoWithoutCtx(app.logger, "poppler unavailable; using pure-go pdf extraction",
			slog.String("reason", err.Error()))
	}
	if app.configuration.EmbeddingsEnabled() {
		app.modelDownloader = modeldownload.NewModelDownloader(app.configuration)
		app.embeddingSession = onnxruntime.NewEmbeddingSession(
			app.configuration.ModelPath(), app.configuration.VocabularyPath())
		app.embedder = embeddings.NewOnnxEmbedder(app.embeddingSession)
	}
}

func (app *App) selectOCRClient() extractors.OCRClient {
	switch app.configuration.OCREngine() {
	case "none":
		return nil
	case "tesseract":
		client, err := tesseract.NewTesseractClient()
		if err != nil {
			utils.LogInfoWithoutCtx(
				app.logger,
				"tesseract unavailable; images index by filename only",
				slog.String("reason", err.Error()),
			)
			return nil
		}
		return client
	default: // auto: vision on darwin, tesseract elsewhere
		if runtime.GOOS == "darwin" {
			if client, err := applevision.NewVisionClient(); err == nil {
				return client
			}
		}
		if client, err := tesseract.NewTesseractClient(); err == nil {
			return client
		}
		utils.LogInfoWithoutCtx(
			app.logger,
			"no ocr engine available; images index by filename only",
		)
		return nil
	}
}

func (app *App) initRepositories() {
	database := app.sqliteStore.Database()
	app.fileRepository = repositories.NewFileRepository(database)
	app.queueRepository = repositories.NewQueueRepository(database)
	app.settingsRepository = repositories.NewSettingsRepository(database)
	app.transactionManager = repositories.NewTransactionManager(database)
}

func (app *App) initServices() {
	maxFileSizeBytes := app.configuration.MaxFileSizeBytes()
	app.extractorRegistry = extractors.NewRegistry()
	app.extractorRegistry.Register("text", extractors.NewTextExtractor(maxFileSizeBytes))
	app.extractorRegistry.Register("pdf",
		extractors.NewPDFExtractor(app.pdfTextEngine, app.ocrClient, maxFileSizeBytes))
	if app.ocrClient != nil {
		app.extractorRegistry.Register("ocr",
			extractors.NewOCRExtractor(app.ocrClient, maxFileSizeBytes))
	}
	app.thumbnailGenerator = extractors.NewThumbnailGenerator(
		app.configuration.ThumbnailDirectory(), config.ThumbnailMaxPixels())
	app.textChunker = embeddings.NewTextChunker(
		config.ChunkTokenCount(), config.ChunkOverlapTokenCount())

	app.fileService = services.NewFileService(
		app.configuration, app.fileRepository, app.queueRepository, app.transactionManager,
		app.fullTextStore, app.vectorStore, app.extractorRegistry,
		app.thumbnailGenerator, app.textChunker, app.embedder)

	queryEmbeddingCache := utils.NewCache[[]float32](config.QueryEmbeddingCacheSize())
	app.searchService = services.NewSearchService(
		app.configuration, app.fileRepository, app.settingsRepository,
		app.fullTextStore, app.vectorStore, app.embedder, queryEmbeddingCache)
}

func (app *App) initPipeline() {
	app.persistentQueue = queue.NewPersistentQueue(
		app.configuration,
		app.logger,
		app.queueRepository,
		app.fileService,
	)
	app.folderScanner = scanner.NewReconciliationScanner(app.fileRepository, app.persistentQueue)
	app.fileSystemWatcher = watcher.NewFileSystemWatcher(app.fileService)
	app.indexService = services.NewIndexService(
		app.configuration,
		app.fileRepository,
		app.queueRepository,
		app.transactionManager,
		app.fullTextStore,
		app.vectorStore,
		app.folderScanner,
		app.fileSystemWatcher,
		time.Now(),
	)
}

func (app *App) loadScheduledJobs() {
	app.cronManager = scheduler.NewCronManager(app.indexService, app.logger)
}

func (app *App) loadRPCServer() {
	app.systemHandler = handlers.NewSystemHandler(
		config.GetApplicationVersion(), app.indexService, app.requestShutdown)
	app.indexHandler = handlers.NewIndexHandler(app.indexService)
	app.searchHandler = handlers.NewSearchHandler(app.searchService)
	app.filesHandler = handlers.NewFilesHandler(app.fileService)

	app.rpcServer = rpc.NewServer(app.configuration, app.logger)
	app.rpcServer.RegisterMethod("system.ping", app.systemHandler.Ping)
	app.rpcServer.RegisterMethod("system.status", app.systemHandler.Status)
	app.rpcServer.RegisterMethod("system.shutdown", app.systemHandler.Shutdown)
	app.rpcServer.RegisterMethod("index.addFolder", app.indexHandler.AddFolder)
	app.rpcServer.RegisterMethod("index.removeFolder", app.indexHandler.RemoveFolder)
	app.rpcServer.RegisterMethod("index.listFolders", app.indexHandler.ListFolders)
	app.rpcServer.RegisterMethod("index.rescan", app.indexHandler.Rescan)
	app.rpcServer.RegisterMethod("search.query", app.searchHandler.Query)
	app.rpcServer.RegisterMethod("files.get", app.filesHandler.Get)
	app.rpcServer.RegisterMethod("files.reindex", app.filesHandler.Reindex)
	app.rpcServer.RegisterMethod("files.list", app.filesHandler.List)
}

// prepareEmbeddings runs the optional first-run model download off the
// startup path, then backfills embed jobs for chunks indexed while the
// semantic layer was unavailable. Every failure degrades to BM25-only.
func (app *App) prepareEmbeddings(ctx context.Context) {
	if app.modelDownloader == nil || app.embedder == nil {
		return
	}
	if err := app.modelDownloader.EnsureModelFiles(ctx); err != nil {
		utils.LogInfoWithoutCtx(app.logger, "semantic search unavailable",
			slog.String("reason", err.Error()))
		return
	}
	if !app.embedder.Ready() {
		utils.LogInfoWithoutCtx(app.logger, "semantic search unavailable",
			slog.String("reason", "onnx runtime could not be initialized"))
		return
	}
	enqueued, err := app.fileService.EnqueueUnembedded(utils.WithLogger(ctx, app.logger))
	if err != nil {
		utils.LogInfoWithoutCtx(
			app.logger,
			"embedding backfill failed",
			slog.String("error", err.Error()),
		)
		return
	}
	if enqueued > 0 {
		utils.LogInfoWithoutCtx(
			app.logger,
			"embedding backfill enqueued",
			slog.Int("files", enqueued),
		)
	}
}

func (app *App) requestShutdown() {
	app.shutdownOnce.Do(func() { close(app.shutdownRequested) })
}

func (app *App) Start(ctx context.Context) error {
	defer app.sqliteStore.Close()
	defer app.fullTextStore.Close()

	if err := app.sqliteStore.Ping(ctx); err != nil {
		return fmt.Errorf("sqlite connectivity check: %w", err)
	}

	pipelineCtx, cancelPipeline := context.WithCancel(ctx)
	defer cancelPipeline()
	app.persistentQueue.Start(pipelineCtx)
	defer app.persistentQueue.Drain()

	startupCtx := utils.WithLogger(pipelineCtx, app.logger)
	if err := app.indexService.WatchAllFolders(startupCtx); err != nil {
		return fmt.Errorf("register folder watches: %w", err)
	}
	if err := app.fileSystemWatcher.Start(startupCtx); err != nil {
		return fmt.Errorf("start filesystem watcher: %w", err)
	}
	defer app.fileSystemWatcher.Stop()

	app.cronManager.StartJobs(pipelineCtx)
	defer app.cronManager.StopJobs()

	go app.prepareEmbeddings(pipelineCtx)

	utils.LogInfoWithoutCtx(app.logger, "starting rpc server",
		slog.String("socket", app.configuration.SocketPath()))

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- app.rpcServer.Serve(ctx)
	}()

	stop := func() error {
		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			config.ShutdownDrainTimeout(),
		)
		defer cancel()
		cancelPipeline()
		return app.rpcServer.Shutdown(shutdownCtx)
	}

	select {
	case err := <-serveErr:
		return err
	case <-app.shutdownRequested:
		return stop()
	case <-ctx.Done():
		return stop()
	}
}
