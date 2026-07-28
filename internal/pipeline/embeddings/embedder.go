package embeddings

import (
	"context"
	"fmt"
)

// EmbedInBatches feeds texts through an Embedder in bounded batches so a
// large file never produces one oversized model invocation.
func EmbedInBatches(ctx context.Context, embedder Embedder, texts []string, batchSize int) ([][]float32, error) {
	if batchSize < 1 {
		batchSize = 1
	}
	vectors := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += batchSize {
		end := min(start+batchSize, len(texts))
		batch, err := embedder.EmbedBatch(ctx, texts[start:end])
		if err != nil {
			return nil, fmt.Errorf("embed batch %d..%d: %w", start, end, err)
		}
		vectors = append(vectors, batch...)
	}
	return vectors, nil
}
