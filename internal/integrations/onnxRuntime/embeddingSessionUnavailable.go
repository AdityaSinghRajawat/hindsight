//go:build !cgo

package onnxruntime

import (
	"context"
	"errors"
)

// EmbeddingSession's real implementation requires CGO; this variant keeps
// CGO_ENABLED=0 builds functional (BM25 + filename indexing) with the
// semantic path reported as unavailable.
type EmbeddingSession struct{}

func NewEmbeddingSession(modelPath string, vocabularyPath string) *EmbeddingSession {
	return &EmbeddingSession{}
}

func (embeddingSession *EmbeddingSession) Available() bool { return false }

func (embeddingSession *EmbeddingSession) EmbedBatch(
	ctx context.Context,
	texts []string,
) ([][]float32, error) {
	return nil, errors.New("onnx runtime requires a CGO-enabled build")
}

func (embeddingSession *EmbeddingSession) Close(ctx context.Context) error { return nil }
