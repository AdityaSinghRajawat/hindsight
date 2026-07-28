package embeddings

import (
	"context"

	onnxruntime "github.com/hindsight-app/hindsight/internal/integrations/onnxRuntime"
)

// Embedder turns text into vectors; OnnxEmbedder is the production
// implementation, NoopEmbedder the deterministic test/degraded one.
type Embedder interface {
	Ready() bool
	EmbedBatch(ctx context.Context, texts []string) ([][]float32, error)
}

type TextChunker struct {
	chunkTokenCount   int
	overlapTokenCount int
}

func NewTextChunker(chunkTokenCount int, overlapTokenCount int) *TextChunker {
	return &TextChunker{chunkTokenCount: chunkTokenCount, overlapTokenCount: overlapTokenCount}
}

type NoopEmbedder struct {
	dimensions int
}

func NewNoopEmbedder(dimensions int) *NoopEmbedder {
	return &NoopEmbedder{dimensions: dimensions}
}

type OnnxEmbedder struct {
	session *onnxruntime.EmbeddingSession
}

func NewOnnxEmbedder(session *onnxruntime.EmbeddingSession) *OnnxEmbedder {
	return &OnnxEmbedder{session: session}
}
