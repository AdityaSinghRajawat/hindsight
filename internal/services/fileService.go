package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/hindsight-app/hindsight/internal/config"
	customtypes "github.com/hindsight-app/hindsight/internal/customTypes"
	"github.com/hindsight-app/hindsight/internal/helpers"
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/pipeline/watcher"
	fulltextstore "github.com/hindsight-app/hindsight/internal/stores/fulltextstore"
	vectorstore "github.com/hindsight-app/hindsight/internal/stores/vectorstore"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (fileService *FileService) Get(
	ctx context.Context,
	fileID int64,
) (customtypes.FileDetail, *config.CustomError) {
	file, err := fileService.fileRepository.FindByID(ctx, fileID)
	if err != nil {
		return customtypes.FileDetail{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}
	if file == nil {
		return customtypes.FileDetail{}, utils.LogAndReturnCustomError(
			ctx,
			errors.New(config.GetMessageFileNotFound()),
			config.GetErrCodeRecordNotFound(),
		)
	}

	chunks, err := fileService.fileRepository.ChunksByFileID(ctx, fileID)
	if err != nil {
		return customtypes.FileDetail{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}

	return customtypes.ToFileDetailResponse(*file, chunks), nil
}

func (fileService *FileService) List(
	ctx context.Context,
	folderID *int64,
	status *models.FileStatus,
	limit int,
	cursor string,
) (customtypes.FileList, *config.CustomError) {
	files, nextCursor, err := fileService.fileRepository.ListFiles(
		ctx,
		folderID,
		status,
		limit,
		cursor,
	)
	if errors.Is(err, config.ErrValidationFailed) {
		return customtypes.FileList{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeBadRequest(),
		)
	}
	if err != nil {
		return customtypes.FileList{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}

	return customtypes.ToFileListResponse(files, nextCursor), nil
}

// Reindex enqueues a fresh extraction for one file. The queue worker pool
// picks it up within its poll interval.
func (fileService *FileService) Reindex(
	ctx context.Context,
	fileID int64,
) (customtypes.FileReindexResult, *config.CustomError) {
	file, err := fileService.fileRepository.FindByID(ctx, fileID)
	if err != nil {
		return customtypes.FileReindexResult{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}
	if file == nil {
		return customtypes.FileReindexResult{}, utils.LogAndReturnCustomError(
			ctx,
			errors.New(config.GetMessageFileNotFound()),
			config.GetErrCodeRecordNotFound(),
		)
	}

	pending, err := fileService.queueRepository.ExistsPending(
		ctx,
		models.QueueJobKindExtract,
		file.Path,
	)
	if err != nil {
		return customtypes.FileReindexResult{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}
	if pending {
		return customtypes.FileReindexResult{Enqueued: true}, nil
	}

	if _, err := fileService.queueRepository.Enqueue(
		ctx,
		nil,
		models.NewQueueJob(models.QueueJobKindExtract, file.Path, &file.ID),
	); err != nil {
		return customtypes.FileReindexResult{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}

	return customtypes.FileReindexResult{Enqueued: true}, nil
}

func (fileService *FileService) MarkMissing(ctx context.Context, path string) error {
	if err := fileService.fileRepository.MarkMissingByPath(ctx, path); err != nil {
		return err
	}
	return nil
}

// HandleJobFailure mirrors an exhausted extract job onto the file row so the
// status view can explain the miss.
func (fileService *FileService) HandleJobFailure(
	ctx context.Context,
	job models.QueueJob,
	jobError error,
) {
	if job.Kind != models.QueueJobKindExtract {
		return
	}
	message := jobError.Error()
	file, err := fileService.fileRepository.FindByPath(ctx, job.FilePath)
	if err != nil {
		utils.LogError(ctx, err)
		return
	}

	// No row yet (extraction failed before the file was ever indexed): create a
	// failed row so the status view can explain the miss.
	if file == nil {
		folder, folderErr := fileService.folderForPath(ctx, job.FilePath)
		if folderErr != nil {
			utils.LogError(ctx, folderErr)
			return
		}

		failedFile := models.NewFile(
			folder.ID,
			job.FilePath,
			helpers.DetectMimeType(job.FilePath),
			0,
			utils.GetCurrTimeStamp(),
			models.FileStatusFailed,
		)

		failedFile.ExtractionError = &message
		if _, err := fileService.fileRepository.UpsertFile(ctx, nil, failedFile); err != nil {
			utils.LogError(ctx, err)
		}

		return
	}

	if err := fileService.fileRepository.UpdateStatus(ctx, file.ID, models.FileStatusFailed, &message); err != nil {
		utils.LogError(ctx, err)
	}
}

// ExecuteExtract extracts, dedupes, re-links and indexes one file. It is one
// of the per-kind executors the queue's dispatcher routes claimed jobs to.
func (fileService *FileService) ExecuteExtract(ctx context.Context, job models.QueueJob) error {
	info, err := os.Stat(job.FilePath)
	if err != nil {
		// Vanished before extraction: mark it missing (a no-op if never indexed).
		if markErr := fileService.fileRepository.MarkMissingByPath(ctx, job.FilePath); markErr != nil {
			return markErr
		}
		return nil
	}

	folder, err := fileService.folderForPath(ctx, job.FilePath)
	if err != nil {
		return err
	}

	mimeType := helpers.DetectMimeType(job.FilePath)
	modifiedAt := info.ModTime().UTC()

	if info.Size() > fileService.configuration.MaxFileSizeBytes() {
		partial := newFilenameOnlyFile(
			folder.ID,
			job.FilePath,
			mimeType,
			info.Size(),
			modifiedAt,
			"file exceeds the size limit",
		)

		return fileService.persistExtraction(ctx, folder, partial, "")
	}

	extractor, _, available := fileService.extractorRegistry.ExtractorForMime(mimeType)
	if !available {
		partial := newFilenameOnlyFile(
			folder.ID,
			job.FilePath,
			mimeType,
			info.Size(),
			modifiedAt,
			"no extractor for "+mimeType+"; filename-only",
		)
		return fileService.persistExtraction(ctx, folder, partial, "")
	}

	if err := fileService.markExtracting(ctx, job.FilePath); err != nil {
		return err
	}

	result, err := extractor.Extract(ctx, job.FilePath)
	if err != nil {
		return fmt.Errorf("extract %q: %w", job.FilePath, err)
	}

	// Dedupe: unchanged content needs no re-extraction; renamed files re-link.
	existing, _ := fileService.fileRepository.FindByPath(ctx, job.FilePath)
	if existing != nil && existing.ContentHash != nil &&
		*existing.ContentHash == result.ContentHash &&
		existing.Status == models.FileStatusIndexed {
		if err := fileService.fileRepository.UpdateStatus(ctx, existing.ID, models.FileStatusIndexed, nil); err != nil {
			return err
		}
		return nil
	}
	if relinked, err := fileService.tryRelink(ctx, folder, job.FilePath, result.ContentHash, modifiedAt); err != nil {
		return err
	} else if relinked {
		return nil
	}

	status := models.FileStatusIndexed
	var statusReason *string
	if result.Partial {
		status = models.FileStatusPartial
		statusReason = &result.PartialReason
	}
	extractorName := extractor.Name()
	indexed := models.NewFile(folder.ID, job.FilePath, mimeType, info.Size(), modifiedAt, status)
	indexed.ContentHash = &result.ContentHash
	indexed.ExtractionError = statusReason
	indexed.Extractor = &extractorName
	return fileService.persistExtraction(ctx, folder, indexed, result.Text)
}

// newFilenameOnlyFile builds a partial file record for cases where no text can
// be extracted (too large, or no extractor) — the filename stays searchable.
func newFilenameOnlyFile(
	folderID int64,
	path string,
	mimeType string,
	sizeBytes int64,
	modifiedAt time.Time,
	reason string,
) models.File {
	extractorName := "filename"
	file := models.NewFile(
		folderID,
		path,
		mimeType,
		sizeBytes,
		modifiedAt,
		models.FileStatusPartial,
	)
	file.ExtractionError = &reason
	file.Extractor = &extractorName
	return file
}

// persistExtraction stores an extracted file and its chunks in one transaction,
// then updates the full-text index and schedules embedding. The caller supplies
// the file with its extraction fields set; persistExtraction derives the
// thumbnail, text length, and indexed-at stamp.
func (fileService *FileService) persistExtraction(
	ctx context.Context,
	folder models.Folder,
	file models.File,
	text string,
) error {
	previousChunkIDs := fileService.previousChunkIDs(ctx, file.Path)
	file.ThumbnailPath = fileService.generateThumbnail(ctx, file)
	file.TextLength = int64(len(text))
	indexedAt := utils.GetCurrTimeStamp()
	file.IndexedAt = &indexedAt

	var savedFile models.File
	var savedChunks []models.Chunk
	err := fileService.transactionManager.WithTransaction(ctx, func(transaction *sql.Tx) error {
		saved, err := fileService.fileRepository.UpsertFile(ctx, transaction, file)
		if err != nil {
			return err
		}

		savedFile = saved

		chunks, err := fileService.fileRepository.ReplaceChunks(
			ctx,
			transaction,
			saved.ID,
			fileService.chunkExtractedText(text),
		)
		if err != nil {
			return err
		}

		savedChunks = chunks
		return nil
	})
	if err != nil {
		return fmt.Errorf("persist extraction of %q: %w", file.Path, err)
	}

	if err := fileService.indexChunks(ctx, savedFile, folder, savedChunks, previousChunkIDs); err != nil {
		return err
	}

	fileService.enqueueEmbedding(ctx, savedFile)

	return nil
}

// chunkExtractedText applies the overlapping chunking policy; empty text
// still produces one chunk so the filename remains searchable.
func (fileService *FileService) chunkExtractedText(text string) []models.Chunk {
	if fileService.textChunker != nil {
		if chunks := fileService.textChunker.ChunkText(text); len(chunks) > 0 {
			return chunks
		}
	}
	return []models.Chunk{models.NewChunk(text, 0, len(text))}
}

// enqueueEmbedding schedules the semantic pass when an embedder is ready;
// a miss here is healed by the backfill sweep (EnqueueUnembedded).
func (fileService *FileService) enqueueEmbedding(ctx context.Context, file models.File) {
	if fileService.embedder == nil || !fileService.embedder.Ready() || file.TextLength == 0 {
		return
	}

	pending, err := fileService.queueRepository.ExistsPending(
		ctx,
		models.QueueJobKindEmbed,
		file.Path,
	)
	if err != nil || pending {
		return
	}

	if _, err := fileService.queueRepository.Enqueue(
		ctx,
		nil,
		models.NewQueueJob(models.QueueJobKindEmbed, file.Path, &file.ID),
	); err != nil {
		utils.LogError(ctx, err)
	}
}

// ExecuteEmbed computes and stores vector embeddings for a file's chunks.
func (fileService *FileService) ExecuteEmbed(ctx context.Context, job models.QueueJob) error {
	if fileService.embedder == nil {
		return nil // semantic layer disabled: nothing to do
	}

	if !fileService.embedder.Ready() {
		return fmt.Errorf("embedder not ready for %q", job.FilePath)
	}

	file, err := fileService.fileRepository.FindByPath(ctx, job.FilePath)
	if err != nil {
		return err
	}

	if file == nil {
		return nil
	}
	chunks, err := fileService.fileRepository.UnembeddedChunksByFileID(ctx, file.ID)
	if err != nil {
		return err
	}

	var embeddable []models.Chunk
	var emptyChunkIDs []int64
	for _, chunk := range chunks {
		if strings.TrimSpace(chunk.Text) == "" {
			emptyChunkIDs = append(emptyChunkIDs, chunk.ID)
			continue
		}
		embeddable = append(embeddable, chunk)
	}

	if len(embeddable) > 0 {
		texts := make([]string, len(embeddable))
		for index, chunk := range embeddable {
			texts[index] = chunk.Text
		}

		vectors, err := fileService.embedder.EmbedBatch(ctx, texts)
		if err != nil {
			return fmt.Errorf("embed %q: %w", job.FilePath, err)
		}
		if len(vectors) != len(embeddable) {
			return fmt.Errorf(
				"embed %q: got %d vectors for %d chunks",
				job.FilePath,
				len(vectors),
				len(embeddable),
			)
		}

		documents := make([]vectorstore.VectorDocument, len(embeddable))
		embeddedChunkIDs := make([]int64, len(embeddable))
		for index, chunk := range embeddable {
			documents[index] = vectorstore.VectorDocument{
				ChunkID:   chunk.ID,
				FileID:    file.ID,
				Embedding: vectors[index],
			}
			embeddedChunkIDs[index] = chunk.ID
		}

		if err := fileService.vectorStore.UpsertChunks(ctx, documents); err != nil {
			return err
		}

		emptyChunkIDs = append(emptyChunkIDs, embeddedChunkIDs...)
	}

	if err := fileService.fileRepository.MarkChunksEmbedded(ctx, emptyChunkIDs); err != nil {
		return err
	}

	return nil
}

// HandleFileEvent is the watcher's decision point: written files re-enter the
// extraction queue, vanished files are marked missing (kept with a badge and
// re-linkable by content hash — never purged here).
func (fileService *FileService) HandleFileEvent(ctx context.Context, event watcher.FileEvent) {
	switch event.Kind {
	case watcher.FileEventKindWritten:
		if _, err := os.Stat(event.Path); err != nil {
			return // vanished between event and handling; the remove event follows
		}

		pending, err := fileService.queueRepository.ExistsPending(
			ctx,
			models.QueueJobKindExtract,
			event.Path,
		)
		if err != nil || pending {
			return
		}

		if _, err := fileService.queueRepository.Enqueue(ctx, nil,
			models.NewQueueJob(models.QueueJobKindExtract, event.Path, nil)); err != nil {
			utils.LogError(ctx, err)
		}
	case watcher.FileEventKindRemoved:
		if err := fileService.fileRepository.MarkMissingByPath(ctx, event.Path); err != nil {
			utils.LogError(ctx, err)
		}
	}
}

// EnqueueUnembedded backfills embed jobs for every file still holding
// unembedded chunks — run at startup and after the model download completes.
func (fileService *FileService) EnqueueUnembedded(ctx context.Context) (int, error) {
	if fileService.embedder == nil || !fileService.embedder.Ready() {
		return 0, nil
	}
	files, err := fileService.fileRepository.FilesWithUnembeddedChunks(ctx)
	if err != nil {
		return 0, err
	}

	enqueued := 0
	for _, file := range files {
		pending, err := fileService.queueRepository.ExistsPending(
			ctx,
			models.QueueJobKindEmbed,
			file.Path,
		)
		if err != nil {
			return enqueued, err
		}
		if pending {
			continue
		}

		if _, err := fileService.queueRepository.Enqueue(
			ctx,
			nil,
			models.NewQueueJob(models.QueueJobKindEmbed, file.Path, &file.ID),
		); err != nil {
			return enqueued, err
		}

		enqueued++
	}

	return enqueued, nil
}

// generateThumbnail renders a preview for image files; failures degrade to a
// result without a thumbnail, never to a failed file.
func (fileService *FileService) generateThumbnail(
	ctx context.Context,
	file models.File,
) *string {
	if fileService.thumbnailGenerator == nil || file.ContentHash == nil {
		return nil
	}

	category, _ := helpers.ClassifyMime(file.MimeType)
	if category != models.FileTypeCategoryImage {
		return nil
	}

	thumbnailPath, err := fileService.thumbnailGenerator.Generate(
		ctx,
		file.Path,
		*file.ContentHash,
	)
	if err != nil {
		utils.LogDebug(ctx, "thumbnail generation failed", slog.String("error", err.Error()))
		return nil
	}

	return &thumbnailPath
}

// indexChunks updates the full-text index after the SQLite commit and removes
// documents for chunks that no longer exist.
func (fileService *FileService) indexChunks(
	ctx context.Context,
	file models.File,
	folder models.Folder,
	chunks []models.Chunk,
	previousChunkIDs []int64,
) error {
	category, _ := helpers.ClassifyMime(file.MimeType)
	documents := make([]fulltextstore.ChunkDocument, len(chunks))
	liveChunkIDs := map[int64]bool{}
	for index, chunk := range chunks {
		documents[index] = fulltextstore.ChunkDocument{
			ChunkID:    chunk.ID,
			FileID:     file.ID,
			Text:       chunk.Text,
			Filename:   filepath.Base(file.Path),
			Category:   string(category),
			Folder:     folder.Path,
			ModifiedAt: file.FileSystemModifiedAt.UnixMilli(),
		}
		liveChunkIDs[chunk.ID] = true
	}

	var staleChunkIDs []int64
	for _, chunkID := range previousChunkIDs {
		if !liveChunkIDs[chunkID] {
			staleChunkIDs = append(staleChunkIDs, chunkID)
		}
	}
	if err := fileService.fullTextStore.DeleteChunks(staleChunkIDs); err != nil {
		return fmt.Errorf("remove stale chunks of %q from index: %w", file.Path, err)
	}

	if err := fileService.fullTextStore.IndexChunks(documents); err != nil {
		message := err.Error()
		if markErr := fileService.fileRepository.UpdateStatus(ctx, file.ID, models.FileStatusFailed, &message); markErr != nil {
			utils.LogError(ctx, markErr)
		}

		return fmt.Errorf("index chunks of %q: %w", file.Path, err)
	}

	utils.LogWithMasking(ctx, "file indexed", map[string]any{
		"path":   file.Path,
		"status": string(file.Status),
	})

	return nil
}

// tryRelink turns a rename/move into a metadata update instead of a
// re-extraction by matching the content hash of a file marked missing.
func (fileService *FileService) tryRelink(
	ctx context.Context,
	folder models.Folder,
	newPath string,
	contentHash string,
	modifiedAt time.Time,
) (bool, error) {
	missing, err := fileService.fileRepository.FindMissingByContentHash(ctx, contentHash)
	if err != nil {
		return false, err
	}
	if missing == nil {
		return false, nil
	}

	// UpdatePath must land first so the row re-read below sees the new path.
	if err := fileService.fileRepository.UpdatePath(ctx, missing.ID, newPath, folder.ID, modifiedAt); err != nil {
		return false, err
	}

	var (
		chunks   []models.Chunk
		relinked *models.File
	)

	group, groupCtx := errgroup.WithContext(ctx)

	group.Go(func() (err error) {
		chunks, err = fileService.fileRepository.ChunksByFileID(groupCtx, missing.ID)
		return err
	})
	group.Go(func() (err error) {
		relinked, err = fileService.fileRepository.FindByID(groupCtx, missing.ID)
		return err
	})
	if err := group.Wait(); err != nil {
		return false, err
	}
	if relinked == nil {
		return false, nil
	}

	if err := fileService.indexChunks(ctx, *relinked, folder, chunks, nil); err != nil {
		return false, err
	}

	utils.LogWithMasking(ctx, "file re-linked after move", map[string]any{"path": newPath})

	return true, nil
}

// ExecuteRemove purges a file and its chunks from the stores.
func (fileService *FileService) ExecuteRemove(ctx context.Context, job models.QueueJob) error {
	var removed *models.File
	err := fileService.transactionManager.WithTransaction(ctx, func(transaction *sql.Tx) error {
		file, err := fileService.fileRepository.SoftDeleteFileByPath(ctx, transaction, job.FilePath)
		if err != nil {
			return err
		}
		removed = file
		return nil
	})
	if err != nil {
		return err
	}
	if removed == nil {
		return nil
	}

	chunkIDs, err := fileService.fileRepository.ChunkIDsByFileIDs(ctx, []int64{removed.ID})
	if err != nil {
		return err
	}

	purgeGroup, purgeCtx := errgroup.WithContext(ctx)

	purgeGroup.Go(func() error {
		return fileService.fullTextStore.DeleteChunks(chunkIDs)
	})
	purgeGroup.Go(func() error {
		return fileService.vectorStore.DeleteChunks(purgeCtx, chunkIDs)
	})

	if err := purgeGroup.Wait(); err != nil {
		return err
	}
	return nil
}

// markExtracting flips an existing row to extracting for status visibility.
// Brand-new paths deliberately get no placeholder row: the path must stay
// free so a rename can re-link the original row onto it (UNIQUE(path)); the
// queue depth already accounts for the in-flight work.
func (fileService *FileService) markExtracting(ctx context.Context, path string) error {
	existing, err := fileService.fileRepository.FindByPath(ctx, path)
	if err != nil {
		return err
	}
	if existing == nil {
		return nil
	}

	if err := fileService.fileRepository.UpdateStatus(ctx, existing.ID, models.FileStatusExtracting, nil); err != nil {
		return err
	}
	return nil
}

// folderForPath resolves the deepest watched folder containing the path.
func (fileService *FileService) folderForPath(
	ctx context.Context,
	path string,
) (models.Folder, error) {
	folders, err := fileService.fileRepository.ListFolders(ctx)
	if err != nil {
		return models.Folder{}, err
	}

	var best models.Folder
	bestLength := -1
	for _, folder := range folders {
		prefix := folder.Path + string(filepath.Separator)
		if (path == folder.Path || strings.HasPrefix(path, prefix)) &&
			len(folder.Path) > bestLength {
			best = folder
			bestLength = len(folder.Path)
		}
	}

	if bestLength < 0 {
		return models.Folder{}, fmt.Errorf(
			"no watched folder contains %q: %w",
			path,
			config.ErrRecordNotFound,
		)
	}

	return best, nil
}

func (fileService *FileService) previousChunkIDs(ctx context.Context, path string) []int64 {
	existing, err := fileService.fileRepository.FindByPath(ctx, path)
	if err != nil || existing == nil {
		return nil
	}

	chunkIDs, err := fileService.fileRepository.ChunkIDsByFileIDs(ctx, []int64{existing.ID})
	if err != nil {
		utils.LogError(ctx, err)
		return nil
	}

	return chunkIDs
}
