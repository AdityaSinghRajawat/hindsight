package stores

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	vectorstore "github.com/hindsight-app/hindsight/internal/stores/vectorstore"
)

func unitVector(dimensions int, hotIndex int) []float32 {
	vector := make([]float32, dimensions)
	vector[hotIndex] = 1
	return vector
}

func openVectorStore(t *testing.T, directory string) *vectorstore.VectorStore {
	t.Helper()
	store := vectorstore.NewVectorStore(directory)
	require.NoError(t, store.Open())
	t.Cleanup(func() { store.Close() })
	return store
}

func TestVectorUpsertQueryDelete(t *testing.T) {
	store := openVectorStore(t, filepath.Join(t.TempDir(), "vectors"))
	ctx := context.Background()

	require.NoError(t, store.UpsertChunks(ctx, []vectorstore.VectorDocument{
		{ChunkID: 1, FileID: 10, Embedding: unitVector(8, 0)},
		{ChunkID: 2, FileID: 20, Embedding: unitVector(8, 1)},
		{ChunkID: 3, FileID: 30, Embedding: unitVector(8, 2)},
	}))

	hits, err := store.Query(ctx, unitVector(8, 1), 3)
	require.NoError(t, err)
	require.NotEmpty(t, hits)
	require.Equal(t, int64(2), hits[0].ChunkID, "nearest neighbor first")
	require.Equal(t, int64(20), hits[0].FileID)
	require.InDelta(t, 1.0, hits[0].Score, 1e-5)

	require.NoError(t, store.DeleteChunks(ctx, []int64{2}))
	hits, err = store.Query(ctx, unitVector(8, 1), 3)
	require.NoError(t, err)
	for _, hit := range hits {
		require.NotEqual(t, int64(2), hit.ChunkID)
	}
}

func TestVectorQueryOnEmptyStore(t *testing.T) {
	store := openVectorStore(t, filepath.Join(t.TempDir(), "vectors"))
	hits, err := store.Query(context.Background(), unitVector(8, 0), 5)
	require.NoError(t, err)
	require.Empty(t, hits)
}

func TestVectorStorePersistsAcrossReopen(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "vectors")
	store := vectorstore.NewVectorStore(directory)
	require.NoError(t, store.Open())
	require.NoError(t, store.UpsertChunks(context.Background(), []vectorstore.VectorDocument{
		{ChunkID: 7, FileID: 70, Embedding: unitVector(8, 3)},
	}))
	require.NoError(t, store.Close())

	reopened := openVectorStore(t, directory)
	hits, err := reopened.Query(context.Background(), unitVector(8, 3), 1)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, int64(7), hits[0].ChunkID)
}

func TestVectorUpsertReplacesExistingChunk(t *testing.T) {
	store := openVectorStore(t, filepath.Join(t.TempDir(), "vectors"))
	ctx := context.Background()

	require.NoError(t, store.UpsertChunks(ctx, []vectorstore.VectorDocument{
		{ChunkID: 1, FileID: 10, Embedding: unitVector(8, 0)},
	}))
	require.NoError(t, store.UpsertChunks(ctx, []vectorstore.VectorDocument{
		{ChunkID: 1, FileID: 10, Embedding: unitVector(8, 5)},
	}))

	hits, err := store.Query(ctx, unitVector(8, 5), 1)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, int64(1), hits[0].ChunkID)
	require.InDelta(t, 1.0, hits[0].Score, 1e-5, "re-upserted vector must win")
}
