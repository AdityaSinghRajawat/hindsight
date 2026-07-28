package embeddings

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	appembeddings "github.com/hindsight-app/hindsight/internal/pipeline/embeddings"
)

func TestChunkTextEmptyAndShortInputs(t *testing.T) {
	chunker := appembeddings.NewTextChunker(500, 80)

	require.Nil(t, chunker.ChunkText(""))
	require.Nil(t, chunker.ChunkText("   \n\t  "))

	chunks := chunker.ChunkText("just a few words here")
	require.Len(t, chunks, 1)
	require.Equal(t, "just a few words here", chunks[0].Text)
	require.Equal(t, 0, chunks[0].CharStart)
	require.Equal(t, len("just a few words here"), chunks[0].CharEnd)
}

func TestChunkTextOverlappingWindows(t *testing.T) {
	words := make([]string, 1200)
	for index := range words {
		words[index] = "word"
	}
	text := strings.Join(words, " ")

	chunker := appembeddings.NewTextChunker(500, 80)
	chunks := chunker.ChunkText(text)

	// step = 420: windows at 0, 420, 840 → 3 chunks cover 1200 words
	require.Len(t, chunks, 3)
	for index, chunk := range chunks {
		require.Equal(t, text[chunk.CharStart:chunk.CharEnd], chunk.Text, "offsets must map into the original text")
		if index > 0 {
			require.Less(t, chunk.CharStart, chunks[index-1].CharEnd, "windows must overlap")
		}
	}
	require.Equal(t, 0, chunks[0].CharStart)
	require.Equal(t, len(text), chunks[len(chunks)-1].CharEnd)
}

func TestChunkTextPreservesUnicodeOffsets(t *testing.T) {
	text := "café résumé naïve — twenty-göteborg words"
	chunker := appembeddings.NewTextChunker(3, 1)
	chunks := chunker.ChunkText(text)
	require.NotEmpty(t, chunks)
	for _, chunk := range chunks {
		require.Equal(t, text[chunk.CharStart:chunk.CharEnd], chunk.Text)
	}
}

func TestNoopEmbedderDeterministicNormalizedVectors(t *testing.T) {
	embedder := appembeddings.NewNoopEmbedder(384)
	require.True(t, embedder.Ready())

	first, err := embedder.EmbedBatch(context.Background(), []string{"wifi password", "wifi password", "tax return"})
	require.NoError(t, err)
	require.Len(t, first, 3)
	require.Equal(t, first[0], first[1], "identical text must embed identically")
	require.NotEqual(t, first[0], first[2], "different text must embed differently")

	var sumOfSquares float64
	for _, component := range first[0] {
		sumOfSquares += float64(component) * float64(component)
	}
	require.InDelta(t, 1.0, math.Sqrt(sumOfSquares), 1e-4, "vectors must be L2-normalized")
}

func TestEmbedInBatchesSplitsWork(t *testing.T) {
	embedder := appembeddings.NewNoopEmbedder(16)
	texts := make([]string, 75)
	for index := range texts {
		texts[index] = strings.Repeat("x", index+1)
	}
	vectors, err := appembeddings.EmbedInBatches(context.Background(), embedder, texts, 32)
	require.NoError(t, err)
	require.Len(t, vectors, 75)

	direct, err := embedder.EmbedBatch(context.Background(), texts[:1])
	require.NoError(t, err)
	require.Equal(t, direct[0], vectors[0], "batching must not change results")
}
