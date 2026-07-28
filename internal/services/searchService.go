package services

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/hindsight-app/hindsight/internal/config"
	customtypes "github.com/hindsight-app/hindsight/internal/customTypes"
	"github.com/hindsight-app/hindsight/internal/helpers"
	"github.com/hindsight-app/hindsight/internal/models"
	fulltextstore "github.com/hindsight-app/hindsight/internal/stores/fulltextstore"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (searchService *SearchService) Query(
	ctx context.Context,
	request customtypes.SearchRequest,
) (customtypes.SearchResponse, *config.CustomError) {
	startTime := time.Now()
	defer utils.LogInfoWithTimeTaken(ctx, "search query", startTime)

	ctx, cancel := context.WithTimeout(ctx, searchService.configuration.SearchTimeout())
	defer cancel()

	// Keyword-path failure errors; semantic-path failure only degrades.
	group, groupCtx := errgroup.WithContext(ctx)

	var keywordHits, semanticHits []rankedChunk
	semanticDegraded := false

	group.Go(func() (err error) {
		keywordHits, err = searchService.keywordSearch(groupCtx, request)
		return
	})

	group.Go(func() error {
		hits, err := searchService.semanticSearch(groupCtx, request)
		if err != nil {
			semanticDegraded = true
			utils.LogWithMasking(groupCtx, "semantic search degraded", map[string]any{
				"query": request.Query,
				"error": err.Error(),
			})
			return nil
		}
		semanticHits = hits
		return nil
	})

	if err := group.Wait(); err != nil {
		return customtypes.SearchResponse{}, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("search fan-out: %w", err),
			config.GetErrCodeInternalServerError(),
		)
	}

	fused := fuseWithReciprocalRank(
		config.ReciprocalRankFusionConstant(),
		keywordHits,
		semanticHits,
	)
	boosted := applyBoosts(fused)
	response, err := searchService.paginateAndHydrate(ctx, boosted, request)
	if errors.Is(err, config.ErrValidationFailed) {
		return customtypes.SearchResponse{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeBadRequest(),
		)
	}
	if err != nil {
		return customtypes.SearchResponse{}, utils.LogAndReturnCustomError(
			ctx,
			err,
			config.GetErrCodeInternalServerError(),
		)
	}

	response.Degraded.Semantic = semanticDegraded

	searchService.logSearch(ctx, request.Query, len(response.Results), time.Since(startTime))

	return response, nil
}

// semanticSearch embeds the query (LRU-cached per keystroke burst), fetches
// nearest chunks from the vector store, and applies the request filters that
// Bleve applied natively on the keyword branch.
func (searchService *SearchService) semanticSearch(
	ctx context.Context,
	request customtypes.SearchRequest,
) ([]rankedChunk, error) {
	if searchService.embedder == nil {
		return nil, fmt.Errorf("semantic search disabled")
	}

	if !searchService.embedder.Ready() {
		return nil, fmt.Errorf("embedding model not ready")
	}

	queryEmbedding, err := searchService.queryEmbedding(ctx, request.Query)
	if err != nil {
		return nil, err
	}

	hits, err := searchService.vectorStore.Query(ctx, queryEmbedding, config.SearchCandidateLimit())
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return nil, nil
	}

	fileIDs := make([]int64, len(hits))
	for index, hit := range hits {
		fileIDs[index] = hit.FileID
	}

	files, err := searchService.fileRepository.FindByIDs(ctx, fileIDs)
	if err != nil {
		return nil, err
	}

	ranked := make([]rankedChunk, 0, len(hits))
	for _, hit := range hits {
		file, exists := files[hit.FileID]
		if !exists || !matchesFilters(file, request) {
			continue
		}

		ranked = append(ranked, rankedChunk{
			chunkID:    hit.ChunkID,
			fileID:     hit.FileID,
			score:      hit.Score,
			modifiedAt: file.FileSystemModifiedAt.UnixMilli(),
		})
	}

	return ranked, nil
}

// matchesFilters re-applies the type/folder/time filters on the semantic
// branch, mirroring what Bleve enforced on the keyword branch.
func matchesFilters(file models.File, request customtypes.SearchRequest) bool {
	if len(request.Types) > 0 {
		category, _ := helpers.ClassifyMime(file.MimeType)
		matched := false
		for _, fileType := range request.Types {
			if fileType == category {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}

	if len(request.Folders) > 0 {
		matched := false
		for _, folder := range request.Folders {
			if file.Path == folder ||
				strings.HasPrefix(file.Path, folder+string(filepath.Separator)) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}

	if request.After != nil && file.FileSystemModifiedAt.Before(*request.After) {
		return false
	}

	if request.Before != nil && file.FileSystemModifiedAt.After(*request.Before) {
		return false
	}

	return true
}

func (searchService *SearchService) queryEmbedding(
	ctx context.Context,
	query string,
) ([]float32, error) {
	if cached, exists := searchService.queryEmbeddingCache.Get(query); exists {
		return cached, nil
	}

	vectors, err := searchService.embedder.EmbedBatch(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("embed query: %w", err)
	}
	if len(vectors) != 1 {
		return nil, fmt.Errorf("embed query: expected 1 vector, got %d", len(vectors))
	}

	searchService.queryEmbeddingCache.Set(query, vectors[0])

	return vectors[0], nil
}

func (searchService *SearchService) keywordSearch(
	ctx context.Context,
	request customtypes.SearchRequest,
) ([]rankedChunk, error) {
	filters := fulltextstore.SearchFilters{}
	for _, fileType := range request.Types {
		filters.Categories = append(filters.Categories, string(fileType))
	}

	filters.Folders = append(filters.Folders, request.Folders...)
	if request.After != nil {
		value := request.After.UnixMilli()
		filters.AfterMillis = &value
	}
	if request.Before != nil {
		value := request.Before.UnixMilli()
		filters.BeforeMillis = &value
	}

	hits, err := searchService.fullTextStore.Search(
		ctx,
		request.Query,
		filters,
		config.SearchCandidateLimit(),
	)
	if err != nil {
		return nil, fmt.Errorf("keyword search: %w", err)
	}

	ranked := make([]rankedChunk, len(hits))
	for index, hit := range hits {
		ranked[index] = rankedChunk{
			chunkID:          hit.ChunkID,
			fileID:           hit.FileID,
			score:            hit.Score,
			modifiedAt:       hit.ModifiedAt,
			textFragmentHTML: hit.TextFragmentHTML,
		}
	}

	return ranked, nil
}

// fuseWithReciprocalRank merges ranked lists with RRF: each chunk scores
// Σ 1/(k + rank) across the lists it appears in.
func fuseWithReciprocalRank(fusionConstant int, rankedLists ...[]rankedChunk) []rankedChunk {
	fusedByChunkID := map[int64]rankedChunk{}
	for _, rankedList := range rankedLists {
		for rank, chunk := range rankedList {
			fusionScore := 1.0 / float64(fusionConstant+rank+1)
			existing, exists := fusedByChunkID[chunk.chunkID]
			if !exists {
				chunk.score = fusionScore
				fusedByChunkID[chunk.chunkID] = chunk
				continue
			}

			existing.score += fusionScore
			if existing.textFragmentHTML == "" {
				existing.textFragmentHTML = chunk.textFragmentHTML
			}

			fusedByChunkID[chunk.chunkID] = existing
		}
	}

	fused := make([]rankedChunk, 0, len(fusedByChunkID))
	for _, chunk := range fusedByChunkID {
		fused = append(fused, chunk)
	}

	sortRankedChunks(fused)

	return fused
}

func applyBoosts(chunks []rankedChunk) []rankedChunk {
	recencyThreshold := time.Now().Add(-config.RecencyBoostWindow()).UnixMilli()
	for index, chunk := range chunks {
		if chunk.modifiedAt >= recencyThreshold {
			chunks[index].score *= config.RecencyBoostMultiplier()
		}
	}
	sortRankedChunks(chunks)
	return chunks
}

func sortRankedChunks(chunks []rankedChunk) {
	sort.SliceStable(chunks, func(left, right int) bool {
		if chunks[left].score != chunks[right].score {
			return chunks[left].score > chunks[right].score
		}
		return chunks[left].chunkID < chunks[right].chunkID
	})
}

func (searchService *SearchService) paginateAndHydrate(
	ctx context.Context,
	fused []rankedChunk,
	request customtypes.SearchRequest,
) (customtypes.SearchResponse, error) {
	total := len(fused)

	if request.Cursor != "" {
		cursor, err := utils.DecodePaginationCursor(request.Cursor)
		if err != nil {
			return customtypes.SearchResponse{}, fmt.Errorf(
				"%s: %w",
				config.GetMessageInvalidCursor(),
				config.ErrValidationFailed,
			)
		}
		position := 0
		for index, chunk := range fused {
			if chunk.score < cursor.LastScore ||
				(chunk.score == cursor.LastScore && chunk.chunkID > cursor.LastID) {
				position = index
				break
			}
			position = index + 1
		}
		fused = fused[position:]
	}

	var nextCursor *string
	if len(fused) > request.Limit {
		last := fused[request.Limit-1]
		encoded := utils.NewPaginationCursor(last.chunkID, last.score).Encode()
		nextCursor = &encoded
		fused = fused[:request.Limit]
	}

	results, err := searchService.hydrate(ctx, fused)
	if err != nil {
		return customtypes.SearchResponse{}, err
	}

	return customtypes.SearchResponse{
		Results:    results,
		NextCursor: nextCursor,
		Total:      total,
		Degraded:   customtypes.SearchDegraded{Semantic: false},
	}, nil
}

func (searchService *SearchService) hydrate(
	ctx context.Context,
	chunks []rankedChunk,
) ([]customtypes.SearchResult, error) {
	chunkIDs := make([]int64, len(chunks))
	fileIDs := make([]int64, len(chunks))
	for index, chunk := range chunks {
		chunkIDs[index] = chunk.chunkID
		fileIDs[index] = chunk.fileID
	}

	var (
		chunkRows map[int64]models.Chunk
		fileRows  map[int64]models.File
	)

	// The chunk and file lookups key off different IDs; fetch them concurrently.
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() (err error) {
		chunkRows, err = searchService.fileRepository.FindChunksByIDs(groupCtx, chunkIDs)
		return err
	})
	group.Go(func() (err error) {
		fileRows, err = searchService.fileRepository.FindByIDs(groupCtx, fileIDs)
		return err
	})
	if err := group.Wait(); err != nil {
		return nil, err
	}

	results := make([]customtypes.SearchResult, 0, len(chunks))
	for _, chunk := range chunks {
		file, fileExists := fileRows[chunk.fileID]
		chunkRow, chunkExists := chunkRows[chunk.chunkID]
		if !fileExists || !chunkExists {
			continue // index briefly ahead of / behind SQLite; skip the orphan
		}
		snippet := chunk.textFragmentHTML
		if snippet == "" {
			snippet = helpers.BuildSnippet(chunkRow.Text, nil, config.SnippetMaxCharacterCount())
		}

		results = append(results, customtypes.SearchResult{
			FileID:        file.ID,
			ChunkID:       chunkRow.ID,
			Path:          file.Path,
			Filename:      filepath.Base(file.Path),
			MimeType:      file.MimeType,
			Score:         chunk.score,
			SnippetHTML:   snippet,
			ThumbnailPath: file.ThumbnailPath,
			ModifiedAt:    file.FileSystemModifiedAt.UnixMilli(),
		})
	}
	return results, nil
}

// logSearch records the query in the local search_log only when the user has
// explicitly enabled it; the log line itself masks the query text.
func (searchService *SearchService) logSearch(
	ctx context.Context,
	query string,
	resultCount int,
	duration time.Duration,
) {
	utils.LogWithMasking(ctx, "search served", map[string]any{
		"query":        query,
		"result_count": resultCount,
	})

	enabled, err := searchService.settingsRepository.Get(
		ctx,
		config.SettingKeySearchLoggingEnabled(),
	)
	if err != nil {
		utils.LogError(ctx, err)
		return
	}
	if enabled != "true" {
		return
	}

	if err := searchService.settingsRepository.InsertSearchLog(ctx, query, resultCount, duration.Milliseconds()); err != nil {
		utils.LogError(ctx, err)
	}
}
