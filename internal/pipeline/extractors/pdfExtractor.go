package extractors

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	dslipakpdf "github.com/dslipak/pdf"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (pdfExtractor *PDFExtractor) Name() string { return "pdf" }

// Extract routes a PDF through poppler when available, the pure-Go reader as
// fallback, and — when both produce (near-)empty text — the scanned-PDF OCR
// path over rendered page images.
func (pdfExtractor *PDFExtractor) Extract(
	ctx context.Context,
	filePath string,
) (ExtractionResult, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return ExtractionResult{}, fmt.Errorf("open pdf %s: %w", filePath, err)
	}
	contentHash, err := utils.ComputeContentHash(file)
	file.Close()
	if err != nil {
		return ExtractionResult{}, err
	}
	result := ExtractionResult{ContentHash: contentHash}

	text, parseErr := pdfExtractor.extractTextLayer(ctx, filePath)
	if parseErr != nil {
		// Unparseable by every engine: a corrupt document must land failed
		// (after queue retries), not silently partial.
		return ExtractionResult{}, fmt.Errorf("parse pdf %s: %w", filePath, parseErr)
	}
	if len(strings.TrimSpace(text)) >= config.GetScannedPDFTextThreshold() {
		result.Text = sanitizeText(text)
		return result, nil
	}

	// A text layer this thin usually means a scanned document.
	ocrText, ocrErr := pdfExtractor.extractViaOCR(ctx, filePath)
	switch {
	case ocrErr == nil && strings.TrimSpace(ocrText) != "":
		result.Text = sanitizeText(ocrText)
		return result, nil
	case strings.TrimSpace(text) != "":
		result.Text = sanitizeText(text)
		result.Partial = true
		result.PartialReason = "sparse text layer; scanned-page ocr unavailable"
		return result, nil
	default:
		result.Partial = true
		result.PartialReason = "no extractable text; scanned-page ocr unavailable"
		return result, nil
	}
}

// extractTextLayer returns an error only when no engine can parse the
// document at all; a parseable document with no text returns ("", nil) and
// routes to the scanned-PDF path.
func (pdfExtractor *PDFExtractor) extractTextLayer(
	ctx context.Context,
	filePath string,
) (string, error) {
	if pdfExtractor.pdfTextEngine != nil {
		text, err := pdfExtractor.pdfTextEngine.ExtractText(ctx, filePath)
		if err == nil {
			return text, nil
		}
		utils.LogDebug(ctx, "poppler extraction failed; trying pure-go reader",
			slog.String("error", err.Error()))
	}
	text, err := extractWithPureGoReader(filePath)
	if err != nil {
		return "", err
	}
	return text, nil
}

// extractWithPureGoReader guards against the panics the rsc/pdf-derived
// parser raises on malformed documents.
func extractWithPureGoReader(filePath string) (text string, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			text = ""
			err = fmt.Errorf("pure-go pdf reader panicked: %v", recovered)
		}
	}()
	reader, err := dslipakpdf.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("open pdf: %w", err)
	}
	plainText, err := reader.GetPlainText()
	if err != nil {
		return "", fmt.Errorf("read pdf text: %w", err)
	}
	raw, err := io.ReadAll(plainText)
	if err != nil {
		return "", fmt.Errorf("read pdf text stream: %w", err)
	}
	return string(raw), nil
}

func (pdfExtractor *PDFExtractor) extractViaOCR(
	ctx context.Context,
	filePath string,
) (string, error) {
	if pdfExtractor.pdfTextEngine == nil || pdfExtractor.ocrClient == nil {
		return "", fmt.Errorf("scanned-pdf ocr unavailable for %s", filePath)
	}
	pages, err := pdfExtractor.pdfTextEngine.RenderPageImages(
		ctx,
		filePath,
		config.GetScannedPDFOCRPageLimit(),
	)
	if err != nil {
		return "", err
	}
	var pageTexts []string
	for _, pageImage := range pages {
		pageText, _, err := pdfExtractor.ocrClient.RecognizeText(ctx, pageImage)
		if err != nil {
			return "", fmt.Errorf("ocr pdf page: %w", err)
		}
		pageTexts = append(pageTexts, pageText)
	}
	return strings.Join(pageTexts, "\n"), nil
}
