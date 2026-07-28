package vectorstore

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"

	chromem "github.com/philippgille/chromem-go"
)

const documentIDPrefix = "chunk:"

// disabledEmbeddingFunc guards the no-network invariant: documents always
// arrive with precomputed embeddings and queries use QueryEmbedding, so
// chromem must never be able to call out for one.
func disabledEmbeddingFunc(ctx context.Context, text string) ([]float32, error) {
	return nil, errors.New("implicit embedding is disabled; vectors must be precomputed")
}

func (vectorStore *VectorStore) Open() error {
	database, err := chromem.NewPersistentDB(vectorStore.directory, false)
	if err != nil {
		return fmt.Errorf("open vector store %s: %w", vectorStore.directory, err)
	}
	collection, err := database.GetOrCreateCollection("chunks", nil, disabledEmbeddingFunc)
	if err != nil {
		return fmt.Errorf("open vector collection: %w", err)
	}
	vectorStore.database = database
	vectorStore.collection = collection
	return nil
}

func (vectorStore *VectorStore) Close() error {
	vectorStore.database = nil
	vectorStore.collection = nil
	return nil
}

func (vectorStore *VectorStore) UpsertChunks(
	ctx context.Context,
	documents []VectorDocument,
) error {
	if len(documents) == 0 {
		return nil
	}
	chromemDocuments := make([]chromem.Document, len(documents))
	for index, document := range documents {
		chromemDocuments[index] = chromem.Document{
			ID:        documentIDPrefix + strconv.FormatInt(document.ChunkID, 10),
			Embedding: document.Embedding,
			Metadata:  map[string]string{"fileId": strconv.FormatInt(document.FileID, 10)},
			Content:   " ", // chromem requires non-empty content; text lives in SQLite/Bleve
		}
	}
	if err := vectorStore.collection.AddDocuments(ctx, chromemDocuments, runtime.NumCPU()); err != nil {
		return fmt.Errorf("upsert %d vectors: %w", len(documents), err)
	}
	return nil
}

func (vectorStore *VectorStore) DeleteChunks(ctx context.Context, chunkIDs []int64) error {
	if len(chunkIDs) == 0 {
		return nil
	}
	documentIDs := make([]string, len(chunkIDs))
	for index, chunkID := range chunkIDs {
		documentIDs[index] = documentIDPrefix + strconv.FormatInt(chunkID, 10)
	}
	if err := vectorStore.collection.Delete(ctx, nil, nil, documentIDs...); err != nil {
		return fmt.Errorf("delete %d vectors: %w", len(chunkIDs), err)
	}
	return nil
}

func (vectorStore *VectorStore) Query(
	ctx context.Context,
	embedding []float32,
	limit int,
) ([]VectorHit, error) {
	count := vectorStore.collection.Count()
	if count == 0 {
		return nil, nil
	}
	results, err := vectorStore.collection.QueryEmbedding(
		ctx,
		embedding,
		min(limit, count),
		nil,
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("vector query: %w", err)
	}
	hits := make([]VectorHit, 0, len(results))
	for _, result := range results {
		chunkID, err := strconv.ParseInt(strings.TrimPrefix(result.ID, documentIDPrefix), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse vector document id %q: %w", result.ID, err)
		}
		hit := VectorHit{ChunkID: chunkID, Score: float64(result.Similarity)}
		if fileID, parseErr := strconv.ParseInt(result.Metadata["fileId"], 10, 64); parseErr == nil {
			hit.FileID = fileID
		}
		hits = append(hits, hit)
	}
	// chromem orders equal similarities nondeterministically; a stable
	// tiebreak keeps ranks — and therefore RRF scores and cursor pagination —
	// consistent across repeated queries.
	sort.SliceStable(hits, func(left, right int) bool {
		if hits[left].Score != hits[right].Score {
			return hits[left].Score > hits[right].Score
		}
		return hits[left].ChunkID < hits[right].ChunkID
	})
	return hits, nil
}
