package extractors

import "context"

type ExtractionResult struct {
	Text          string
	ContentHash   string
	Partial       bool
	PartialReason string
}

type Extractor interface {
	Name() string
	Extract(ctx context.Context, filePath string) (ExtractionResult, error)
}

// OCRClient is the engine boundary consumed by ocrExtractor and pdfExtractor;
// implementations are VisionClient (darwin) and TesseractClient
// (linux/windows). Plain returns keep integrations free of pipeline imports.
type OCRClient interface {
	RecognizeText(
		ctx context.Context,
		imageBytes []byte,
	) (text string, confidence float64, err error)
}

// PDFTextEngine is the poppler boundary consumed by pdfExtractor.
type PDFTextEngine interface {
	ExtractText(ctx context.Context, pdfPath string) (string, error)
	RenderPageImages(ctx context.Context, pdfPath string, maxPages int) ([][]byte, error)
}

type Registry struct {
	extractorsByRoutingKey map[string]Extractor
}

func NewRegistry() *Registry {
	return &Registry{extractorsByRoutingKey: map[string]Extractor{}}
}

type TextExtractor struct {
	maxFileSizeBytes int64
}

func NewTextExtractor(maxFileSizeBytes int64) *TextExtractor {
	return &TextExtractor{maxFileSizeBytes: maxFileSizeBytes}
}

type OCRExtractor struct {
	ocrClient        OCRClient
	maxFileSizeBytes int64
}

func NewOCRExtractor(ocrClient OCRClient, maxFileSizeBytes int64) *OCRExtractor {
	return &OCRExtractor{ocrClient: ocrClient, maxFileSizeBytes: maxFileSizeBytes}
}

type PDFExtractor struct {
	pdfTextEngine    PDFTextEngine
	ocrClient        OCRClient
	maxFileSizeBytes int64
}

func NewPDFExtractor(
	pdfTextEngine PDFTextEngine,
	ocrClient OCRClient,
	maxFileSizeBytes int64,
) *PDFExtractor {
	return &PDFExtractor{
		pdfTextEngine:    pdfTextEngine,
		ocrClient:        ocrClient,
		maxFileSizeBytes: maxFileSizeBytes,
	}
}

type ThumbnailGenerator struct {
	thumbnailDirectory string
	maxPixels          int
}

func NewThumbnailGenerator(thumbnailDirectory string, maxPixels int) *ThumbnailGenerator {
	return &ThumbnailGenerator{thumbnailDirectory: thumbnailDirectory, maxPixels: maxPixels}
}
