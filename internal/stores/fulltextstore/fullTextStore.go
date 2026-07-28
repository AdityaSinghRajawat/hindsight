package fulltextstore

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	bleve "github.com/blevesearch/bleve/v2"
	"github.com/blevesearch/bleve/v2/mapping"
	"github.com/blevesearch/bleve/v2/search/query"
)

const documentIDPrefix = "chunk:"

func (fullTextStore *FullTextStore) Open() error {
	index, err := bleve.Open(fullTextStore.indexPath)
	if err == nil {
		fullTextStore.index = index
		return nil
	}
	if !errors.Is(err, bleve.ErrorIndexPathDoesNotExist) {
		return fmt.Errorf("open bleve index %s: %w", fullTextStore.indexPath, err)
	}
	index, err = bleve.New(fullTextStore.indexPath, buildIndexMapping())
	if err != nil {
		return fmt.Errorf("create bleve index %s: %w", fullTextStore.indexPath, err)
	}
	fullTextStore.index = index
	return nil
}

func (fullTextStore *FullTextStore) Close() error {
	if fullTextStore.index == nil {
		return nil
	}
	if err := fullTextStore.index.Close(); err != nil {
		return fmt.Errorf("close bleve index: %w", err)
	}
	fullTextStore.index = nil
	return nil
}

func buildIndexMapping() mapping.IndexMapping {
	textField := bleve.NewTextFieldMapping()
	textField.Store = true
	textField.IncludeTermVectors = true

	filenameField := bleve.NewTextFieldMapping()
	filenameField.Store = true
	filenameField.IncludeTermVectors = true

	keywordField := bleve.NewKeywordFieldMapping()
	keywordField.Store = true

	numericField := bleve.NewNumericFieldMapping()
	numericField.Store = true

	chunkMapping := bleve.NewDocumentMapping()
	chunkMapping.AddFieldMappingsAt("text", textField)
	chunkMapping.AddFieldMappingsAt("filename", filenameField)
	chunkMapping.AddFieldMappingsAt("category", keywordField)
	chunkMapping.AddFieldMappingsAt("folder", keywordField)
	chunkMapping.AddFieldMappingsAt("fileId", numericField)
	chunkMapping.AddFieldMappingsAt("modifiedAt", numericField)

	indexMapping := bleve.NewIndexMapping()
	indexMapping.DefaultMapping = chunkMapping
	return indexMapping
}

func (fullTextStore *FullTextStore) IndexChunks(documents []ChunkDocument) error {
	if len(documents) == 0 {
		return nil
	}
	batch := fullTextStore.index.NewBatch()
	for _, document := range documents {
		documentID := documentIDPrefix + strconv.FormatInt(document.ChunkID, 10)
		if err := batch.Index(documentID, map[string]any{
			"text":       document.Text,
			"filename":   document.Filename,
			"category":   document.Category,
			"folder":     document.Folder,
			"fileId":     float64(document.FileID),
			"modifiedAt": float64(document.ModifiedAt),
		}); err != nil {
			return fmt.Errorf("stage chunk %d for indexing: %w", document.ChunkID, err)
		}
	}
	if err := fullTextStore.index.Batch(batch); err != nil {
		return fmt.Errorf("index chunk batch: %w", err)
	}
	return nil
}

func (fullTextStore *FullTextStore) DeleteChunks(chunkIDs []int64) error {
	if len(chunkIDs) == 0 {
		return nil
	}
	batch := fullTextStore.index.NewBatch()
	for _, chunkID := range chunkIDs {
		batch.Delete(documentIDPrefix + strconv.FormatInt(chunkID, 10))
	}
	if err := fullTextStore.index.Batch(batch); err != nil {
		return fmt.Errorf("delete chunk batch: %w", err)
	}
	return nil
}

func (fullTextStore *FullTextStore) Search(
	ctx context.Context,
	queryText string,
	filters SearchFilters,
	limit int,
) ([]Hit, error) {
	textQuery := bleve.NewMatchQuery(queryText)
	textQuery.SetField("text")
	filenameQuery := bleve.NewMatchQuery(queryText)
	filenameQuery.SetField("filename")
	matchEither := bleve.NewDisjunctionQuery(textQuery, filenameQuery)

	fullQuery := applyFilters(matchEither, filters)

	searchRequest := bleve.NewSearchRequestOptions(fullQuery, limit, 0, false)
	searchRequest.Fields = []string{"fileId", "modifiedAt"}
	searchRequest.Highlight = bleve.NewHighlightWithStyle("html")
	searchRequest.Highlight.AddField("text")
	searchRequest.SortBy([]string{"-_score", "_id"})

	searchResult, err := fullTextStore.index.SearchInContext(ctx, searchRequest)
	if err != nil {
		return nil, fmt.Errorf("bleve search: %w", err)
	}

	hits := make([]Hit, 0, len(searchResult.Hits))
	for _, documentMatch := range searchResult.Hits {
		chunkID, err := strconv.ParseInt(
			strings.TrimPrefix(documentMatch.ID, documentIDPrefix),
			10,
			64,
		)
		if err != nil {
			return nil, fmt.Errorf("parse chunk document id %q: %w", documentMatch.ID, err)
		}
		hit := Hit{ChunkID: chunkID, Score: documentMatch.Score}
		if fileID, ok := documentMatch.Fields["fileId"].(float64); ok {
			hit.FileID = int64(fileID)
		}
		if modifiedAt, ok := documentMatch.Fields["modifiedAt"].(float64); ok {
			hit.ModifiedAt = int64(modifiedAt)
		}
		if fragments, ok := documentMatch.Fragments["text"]; ok && len(fragments) > 0 {
			hit.TextFragmentHTML = fragments[0]
		}
		hits = append(hits, hit)
	}
	return hits, nil
}

func applyFilters(base query.Query, filters SearchFilters) query.Query {
	clauses := []query.Query{base}

	if len(filters.Categories) > 0 {
		categoryQueries := make([]query.Query, 0, len(filters.Categories))
		for _, category := range filters.Categories {
			termQuery := bleve.NewTermQuery(category)
			termQuery.SetField("category")
			categoryQueries = append(categoryQueries, termQuery)
		}
		clauses = append(clauses, bleve.NewDisjunctionQuery(categoryQueries...))
	}
	if len(filters.Folders) > 0 {
		folderQueries := make([]query.Query, 0, len(filters.Folders))
		for _, folder := range filters.Folders {
			termQuery := bleve.NewTermQuery(folder)
			termQuery.SetField("folder")
			folderQueries = append(folderQueries, termQuery)
		}
		clauses = append(clauses, bleve.NewDisjunctionQuery(folderQueries...))
	}
	if filters.AfterMillis != nil || filters.BeforeMillis != nil {
		var minimum, maximum *float64
		if filters.AfterMillis != nil {
			value := float64(*filters.AfterMillis)
			minimum = &value
		}
		if filters.BeforeMillis != nil {
			value := float64(*filters.BeforeMillis)
			maximum = &value
		}
		rangeQuery := bleve.NewNumericRangeQuery(minimum, maximum)
		rangeQuery.SetField("modifiedAt")
		clauses = append(clauses, rangeQuery)
	}

	if len(clauses) == 1 {
		return base
	}
	return bleve.NewConjunctionQuery(clauses...)
}
