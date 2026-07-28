package extractors

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/hindsight-app/hindsight/internal/utils"
)

func (ocrExtractor *OCRExtractor) Name() string { return "ocr" }

// Extract runs OCR over an image file. Absence of an OCR client is handled
// upstream: the registry simply has no extractor for the "ocr" routing key,
// which routes the file to filename-only indexing.
func (ocrExtractor *OCRExtractor) Extract(
	ctx context.Context,
	filePath string,
) (ExtractionResult, error) {
	imageBytes, err := os.ReadFile(filePath)
	if err != nil {
		return ExtractionResult{}, fmt.Errorf("read image %s: %w", filePath, err)
	}
	contentHash, err := utils.ComputeContentHash(bytes.NewReader(imageBytes))
	if err != nil {
		return ExtractionResult{}, err
	}

	text, confidence, err := ocrExtractor.ocrClient.RecognizeText(ctx, imageBytes)
	if err != nil {
		return ExtractionResult{}, fmt.Errorf("ocr %s: %w", filePath, err)
	}
	utils.LogDebug(ctx, "ocr complete",
		slog.Float64("confidence", confidence), slog.Int("text_length", len(text)))

	result := ExtractionResult{Text: sanitizeText(text), ContentHash: contentHash}
	if strings.TrimSpace(result.Text) == "" {
		result.Partial = true
		result.PartialReason = "no text recognized in image"
	}
	return result, nil
}
