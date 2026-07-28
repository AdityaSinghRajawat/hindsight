package helpers

import (
	"mime"
	"path/filepath"
	"strings"

	"github.com/hindsight-app/hindsight/internal/models"
)

// Extractor routing keys consumed by the pipeline extractor registry.
const (
	RoutingKeyText = "text"
	RoutingKeyPDF  = "pdf"
	RoutingKeyOCR  = "ocr"
	RoutingKeyNone = ""
)

var extensionMimeOverrides = map[string]string{
	".heic":     "image/heic",
	".webp":     "image/webp",
	".md":       "text/markdown",
	".markdown": "text/markdown",
	".csv":      "text/csv",
	".log":      "text/plain",
	".txt":      "text/plain",
}

func DetectMimeType(path string) string {
	extension := strings.ToLower(filepath.Ext(path))
	if override, exists := extensionMimeOverrides[extension]; exists {
		return override
	}
	detected := mime.TypeByExtension(extension)
	if detected == "" {
		return "application/octet-stream"
	}
	if base, _, err := mime.ParseMediaType(detected); err == nil {
		return base
	}
	return detected
}

func ClassifyMime(mimeType string) (models.FileTypeCategory, string) {
	normalized := strings.ToLower(mimeType)
	if base, _, err := mime.ParseMediaType(normalized); err == nil {
		normalized = base
	}
	switch {
	case normalized == "application/pdf":
		return models.FileTypeCategoryPDF, RoutingKeyPDF
	case normalized == "image/png", normalized == "image/jpeg", normalized == "image/webp",
		normalized == "image/heic", normalized == "image/heif", normalized == "image/tiff":
		return models.FileTypeCategoryImage, RoutingKeyOCR
	case strings.HasPrefix(normalized, "text/"):
		return models.FileTypeCategoryText, RoutingKeyText
	case normalized == "application/json", normalized == "application/xml":
		return models.FileTypeCategoryText, RoutingKeyText
	case strings.HasPrefix(normalized, "image/"):
		return models.FileTypeCategoryImage, RoutingKeyNone
	default:
		return models.FileTypeCategoryOther, RoutingKeyNone
	}
}
