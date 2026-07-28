package helpers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	apphelpers "github.com/hindsight-app/hindsight/internal/helpers"
	"github.com/hindsight-app/hindsight/internal/models"
)

func TestClassifyMimeRouting(t *testing.T) {
	cases := []struct {
		mimeType   string
		category   models.FileTypeCategory
		routingKey string
	}{
		{"image/png", models.FileTypeCategoryImage, apphelpers.RoutingKeyOCR},
		{"image/jpeg", models.FileTypeCategoryImage, apphelpers.RoutingKeyOCR},
		{"image/webp", models.FileTypeCategoryImage, apphelpers.RoutingKeyOCR},
		{"image/heic", models.FileTypeCategoryImage, apphelpers.RoutingKeyOCR},
		{"application/pdf", models.FileTypeCategoryPDF, apphelpers.RoutingKeyPDF},
		{"text/plain", models.FileTypeCategoryText, apphelpers.RoutingKeyText},
		{"text/markdown", models.FileTypeCategoryText, apphelpers.RoutingKeyText},
		{"text/csv; charset=utf-8", models.FileTypeCategoryText, apphelpers.RoutingKeyText},
		{"application/json", models.FileTypeCategoryText, apphelpers.RoutingKeyText},
		{"image/x-icon", models.FileTypeCategoryImage, apphelpers.RoutingKeyNone},
		{"application/zip", models.FileTypeCategoryOther, apphelpers.RoutingKeyNone},
	}
	for _, testCase := range cases {
		category, routingKey := apphelpers.ClassifyMime(testCase.mimeType)
		require.Equal(t, testCase.category, category, testCase.mimeType)
		require.Equal(t, testCase.routingKey, routingKey, testCase.mimeType)
	}
}

func TestDetectMimeType(t *testing.T) {
	require.Equal(t, "image/png", apphelpers.DetectMimeType("/tmp/Screenshot 2026-07-04.png"))
	require.Equal(t, "image/heic", apphelpers.DetectMimeType("/tmp/photo.HEIC"))
	require.Equal(t, "text/markdown", apphelpers.DetectMimeType("/tmp/notes.md"))
	require.Equal(t, "text/csv", apphelpers.DetectMimeType("/tmp/expenses.csv"))
	require.Equal(t, "application/pdf", apphelpers.DetectMimeType("/tmp/invoice(3).pdf"))
	require.Equal(t, "application/octet-stream", apphelpers.DetectMimeType("/tmp/mystery"))
}

func TestBuildSnippetHighlightsAndEscapes(t *testing.T) {
	text := "the router <sticker> shows the wifi password clearly"
	start := strings.Index(text, "wifi")
	snippet := apphelpers.BuildSnippet(text,
		[]apphelpers.MatchSpan{{Start: start, End: start + len("wifi password")}}, 200)

	require.Contains(t, snippet, "<mark>wifi password</mark>")
	require.Contains(t, snippet, "&lt;sticker&gt;", "non-match HTML must be escaped")
	require.NotContains(t, snippet, "<sticker>")
}

func TestBuildSnippetTruncatesAroundFirstMatch(t *testing.T) {
	text := strings.Repeat("padding ", 100) + "NEEDLE" + strings.Repeat(" trailing", 100)
	start := strings.Index(text, "NEEDLE")
	snippet := apphelpers.BuildSnippet(text,
		[]apphelpers.MatchSpan{{Start: start, End: start + len("NEEDLE")}}, 120)

	require.Contains(t, snippet, "<mark>NEEDLE</mark>")
	require.True(t, strings.HasPrefix(snippet, "…"))
	require.True(t, strings.HasSuffix(snippet, "…"))
	require.Less(t, len(snippet), 260, "window plus markup must stay near the cap")
}

func TestBuildSnippetWithoutSpans(t *testing.T) {
	snippet := apphelpers.BuildSnippet("short text", nil, 240)
	require.Equal(t, "short text", snippet)

	require.Empty(t, apphelpers.BuildSnippet("", nil, 240))
	require.Empty(t, apphelpers.BuildSnippet("text", nil, 0))
}

func TestBuildSnippetClampsOutOfRangeSpans(t *testing.T) {
	snippet := apphelpers.BuildSnippet("tiny", []apphelpers.MatchSpan{{Start: -5, End: 99}}, 240)
	require.Equal(t, "<mark>tiny</mark>", snippet)
}
