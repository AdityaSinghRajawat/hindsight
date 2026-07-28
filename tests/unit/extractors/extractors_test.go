package extractors

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/models"
	appextractors "github.com/hindsight-app/hindsight/internal/pipeline/extractors"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func corpusTextDirectory(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Join(filepath.Dir(thisFile), "..", "..", "testingData", "corpusText")
}

func TestTextExtractorReadsRealCorpusFiles(t *testing.T) {
	extractor := appextractors.NewTextExtractor(1024 * 1024)
	ctx := context.Background()

	result, err := extractor.Extract(ctx, filepath.Join(corpusTextDirectory(t), "routerSticker.txt"))
	require.NoError(t, err)
	require.Contains(t, result.Text, "wifi password")
	require.False(t, result.Partial)
	require.Len(t, result.ContentHash, 64)

	markdown, err := extractor.Extract(ctx, filepath.Join(corpusTextDirectory(t), "mortgageLetter.md"))
	require.NoError(t, err)
	require.Contains(t, markdown.Text, "loan pre-approval")
}

func TestTextExtractorHashMatchesUtilsHash(t *testing.T) {
	path := filepath.Join(corpusTextDirectory(t), "nginxError.log")
	extractor := appextractors.NewTextExtractor(1024 * 1024)
	result, err := extractor.Extract(context.Background(), path)
	require.NoError(t, err)

	file, err := os.Open(path)
	require.NoError(t, err)
	defer file.Close()
	expected, err := utils.ComputeContentHash(file)
	require.NoError(t, err)
	require.Equal(t, expected, result.ContentHash, "extractor hash must match the canonical content hash")
}

func TestTextExtractorTruncatesOversizedFilesButHashesFully(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "big.txt")
	content := strings.Repeat("0123456789", 100) // 1000 bytes
	require.NoError(t, os.WriteFile(path, []byte(content), 0644))

	extractor := appextractors.NewTextExtractor(100)
	result, err := extractor.Extract(context.Background(), path)
	require.NoError(t, err)
	require.True(t, result.Partial)
	require.Len(t, result.Text, 100)

	full, err := utils.ComputeContentHash(strings.NewReader(content))
	require.NoError(t, err)
	require.Equal(t, full, result.ContentHash, "hash must cover the whole file, not the truncated text")
}

func TestTextExtractorSanitizesBinaryGarbage(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "mixed.txt")
	require.NoError(t, os.WriteFile(path, []byte("hello\x00world\xff\xfe!"), 0644))

	extractor := appextractors.NewTextExtractor(1024)
	result, err := extractor.Extract(context.Background(), path)
	require.NoError(t, err)
	require.NotContains(t, result.Text, "\x00")
	require.True(t, strings.Contains(result.Text, "hello") && strings.Contains(result.Text, "world"))
}

func TestTextExtractorHonorsCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	extractor := appextractors.NewTextExtractor(1024)
	_, err := extractor.Extract(ctx, filepath.Join(corpusTextDirectory(t), "routerSticker.txt"))
	require.Error(t, err)
}

func TestRegistryRoutesByMime(t *testing.T) {
	registry := appextractors.NewRegistry()
	textExtractor := appextractors.NewTextExtractor(1024)
	registry.Register("text", textExtractor)

	extractor, category, available := registry.ExtractorForMime("text/plain")
	require.True(t, available)
	require.Equal(t, models.FileTypeCategoryText, category)
	require.Equal(t, "text", extractor.Name())

	_, category, available = registry.ExtractorForMime("image/png")
	require.False(t, available, "no OCR extractor registered yet")
	require.Equal(t, models.FileTypeCategoryImage, category)

	_, _, available = registry.ExtractorForMime("application/zip")
	require.False(t, available)
}
