package stores

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	fulltextstore "github.com/hindsight-app/hindsight/internal/stores/fulltextstore"
)

func openFullTextStore(t *testing.T) *fulltextstore.FullTextStore {
	t.Helper()
	store := fulltextstore.NewFullTextStore(filepath.Join(t.TempDir(), "bleve"))
	require.NoError(t, store.Open())
	t.Cleanup(func() { store.Close() })
	return store
}

func seedDocuments(t *testing.T, store *fulltextstore.FullTextStore) {
	t.Helper()
	require.NoError(t, store.IndexChunks([]fulltextstore.ChunkDocument{
		{ChunkID: 1, FileID: 10, Text: "Network HomeNet Pass hunter2 wifi password on the router sticker",
			Filename: "IMG_2231.png", Category: "image", Folder: "/watched/screens", ModifiedAt: 1000},
		{ChunkID: 2, FileID: 20, Text: "loan pre-approval letter from the bank for the apartment",
			Filename: "document(7).pdf", Category: "pdf", Folder: "/watched/downloads", ModifiedAt: 2000},
		{ChunkID: 3, FileID: 30, Text: "nginx 502 upstream timed out reading response header",
			Filename: "error.log", Category: "text", Folder: "/watched/downloads", ModifiedAt: 3000},
	}))
}

func TestSearchMatchesContentWithHighlights(t *testing.T) {
	store := openFullTextStore(t)
	seedDocuments(t, store)

	hits, err := store.Search(context.Background(), "wifi password", fulltextstore.SearchFilters{}, 10)
	require.NoError(t, err)
	require.NotEmpty(t, hits)
	require.Equal(t, int64(1), hits[0].ChunkID)
	require.Equal(t, int64(10), hits[0].FileID)
	require.Contains(t, hits[0].TextFragmentHTML, "<mark>")
}

func TestSearchMatchesFilename(t *testing.T) {
	store := openFullTextStore(t)
	seedDocuments(t, store)

	hits, err := store.Search(context.Background(), "error.log", fulltextstore.SearchFilters{}, 10)
	require.NoError(t, err)
	require.NotEmpty(t, hits)
	require.Equal(t, int64(3), hits[0].ChunkID)
}

func TestSearchCategoryFilter(t *testing.T) {
	store := openFullTextStore(t)
	seedDocuments(t, store)

	hits, err := store.Search(context.Background(), "upstream wifi loan",
		fulltextstore.SearchFilters{Categories: []string{"pdf"}}, 10)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, int64(2), hits[0].ChunkID)
}

func TestSearchFolderFilter(t *testing.T) {
	store := openFullTextStore(t)
	seedDocuments(t, store)

	hits, err := store.Search(context.Background(), "wifi loan upstream",
		fulltextstore.SearchFilters{Folders: []string{"/watched/downloads"}}, 10)
	require.NoError(t, err)
	require.Len(t, hits, 2)
	for _, hit := range hits {
		require.NotEqual(t, int64(1), hit.ChunkID, "screens folder must be filtered out")
	}
}

func TestSearchTimeRangeFilter(t *testing.T) {
	store := openFullTextStore(t)
	seedDocuments(t, store)

	after := int64(1500)
	before := int64(2500)
	hits, err := store.Search(context.Background(), "wifi loan upstream",
		fulltextstore.SearchFilters{AfterMillis: &after, BeforeMillis: &before}, 10)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, int64(2), hits[0].ChunkID)
}

func TestDeleteChunksRemovesFromIndex(t *testing.T) {
	store := openFullTextStore(t)
	seedDocuments(t, store)

	require.NoError(t, store.DeleteChunks([]int64{1}))
	hits, err := store.Search(context.Background(), "wifi password", fulltextstore.SearchFilters{}, 10)
	require.NoError(t, err)
	for _, hit := range hits {
		require.NotEqual(t, int64(1), hit.ChunkID)
	}
}

func TestReopenPersistsDocuments(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "bleve")
	store := fulltextstore.NewFullTextStore(directory)
	require.NoError(t, store.Open())
	require.NoError(t, store.IndexChunks([]fulltextstore.ChunkDocument{
		{ChunkID: 7, FileID: 70, Text: "persistent document", Filename: "p.txt",
			Category: "text", Folder: "/w", ModifiedAt: 1},
	}))
	require.NoError(t, store.Close())

	reopened := fulltextstore.NewFullTextStore(directory)
	require.NoError(t, reopened.Open())
	t.Cleanup(func() { reopened.Close() })
	hits, err := reopened.Search(context.Background(), "persistent", fulltextstore.SearchFilters{}, 10)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, int64(7), hits[0].ChunkID)
}
