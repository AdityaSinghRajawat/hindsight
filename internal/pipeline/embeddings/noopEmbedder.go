package embeddings

import (
	"context"
	"encoding/binary"
	"math"

	"golang.org/x/crypto/blake2b"
)

func (noopEmbedder *NoopEmbedder) Ready() bool { return true }

// EmbedBatch produces deterministic, L2-normalized vectors derived from a
// content hash: identical text always maps to the identical vector, so
// exact-duplicate semantics (store round-trips, self-similarity ≈ 1.0) hold
// in tests and degraded runs without a model.
func (noopEmbedder *NoopEmbedder) EmbedBatch(
	ctx context.Context,
	texts []string,
) ([][]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	vectors := make([][]float32, len(texts))
	for index, text := range texts {
		vectors[index] = noopEmbedder.deterministicVector(text)
	}
	return vectors, nil
}

func (noopEmbedder *NoopEmbedder) deterministicVector(text string) []float32 {
	vector := make([]float32, noopEmbedder.dimensions)
	seed := blake2b.Sum256([]byte(text))
	var sumOfSquares float64
	for index := range vector {
		var block [8]byte
		copy(block[:], seed[(index*8)%len(seed):])
		binary.LittleEndian.PutUint32(
			block[:4],
			binary.LittleEndian.Uint32(block[:4])+uint32(index),
		)
		component := float32(int32(binary.LittleEndian.Uint32(block[:4]))) / float32(math.MaxInt32)
		vector[index] = component
		sumOfSquares += float64(component) * float64(component)
	}
	norm := float32(math.Sqrt(sumOfSquares))
	if norm == 0 {
		vector[0] = 1
		return vector
	}
	for index := range vector {
		vector[index] /= norm
	}
	return vector
}
