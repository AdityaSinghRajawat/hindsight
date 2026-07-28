package extractors

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	appextractors "github.com/hindsight-app/hindsight/internal/pipeline/extractors"
)

// fakeOCRClient satisfies extractors.OCRClient for engine-free unit tests.
type fakeOCRClient struct {
	text       string
	confidence float64
	err        error
	calls      int
}

func (fake *fakeOCRClient) RecognizeText(ctx context.Context, imageBytes []byte) (string, float64, error) {
	fake.calls++
	return fake.text, fake.confidence, fake.err
}

type fakePDFTextEngine struct {
	text       string
	textErr    error
	pageImages [][]byte
	renderErr  error
}

func (fake *fakePDFTextEngine) ExtractText(ctx context.Context, pdfPath string) (string, error) {
	return fake.text, fake.textErr
}

func (fake *fakePDFTextEngine) RenderPageImages(ctx context.Context, pdfPath string, maxPages int) ([][]byte, error) {
	return fake.pageImages, fake.renderErr
}

func writeTemporaryFile(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, content, 0644))
	return path
}

func TestOCRExtractorRecognizesText(t *testing.T) {
	fake := &fakeOCRClient{text: "Network: HomeNet Pass: hunter2", confidence: 0.93}
	extractor := appextractors.NewOCRExtractor(fake, 1024*1024)
	path := writeTemporaryFile(t, "screenshot.png", []byte("fake-image-bytes"))

	result, err := extractor.Extract(context.Background(), path)
	require.NoError(t, err)
	require.Equal(t, "Network: HomeNet Pass: hunter2", result.Text)
	require.False(t, result.Partial)
	require.Len(t, result.ContentHash, 64)
	require.Equal(t, 1, fake.calls)
}

func TestOCRExtractorEmptyTextIsPartial(t *testing.T) {
	fake := &fakeOCRClient{text: "  \n "}
	extractor := appextractors.NewOCRExtractor(fake, 1024*1024)
	path := writeTemporaryFile(t, "blank.png", []byte("fake-image-bytes"))

	result, err := extractor.Extract(context.Background(), path)
	require.NoError(t, err)
	require.True(t, result.Partial)
	require.Contains(t, result.PartialReason, "no text recognized")
}

func TestOCRExtractorEngineErrorPropagates(t *testing.T) {
	fake := &fakeOCRClient{err: errors.New("engine exploded")}
	extractor := appextractors.NewOCRExtractor(fake, 1024*1024)
	path := writeTemporaryFile(t, "bad.png", []byte("fake-image-bytes"))

	_, err := extractor.Extract(context.Background(), path)
	require.Error(t, err)
	require.Contains(t, err.Error(), "engine exploded")
}

// buildMinimalPDF hand-assembles a valid one-page PDF with a computed xref so
// tests need no PDF-writing dependency.
func buildMinimalPDF(text string) []byte {
	var buffer bytes.Buffer
	content := fmt.Sprintf("BT /F1 24 Tf 72 712 Td (%s) Tj ET", text)
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	buffer.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects)+1)
	for index, object := range objects {
		offsets[index+1] = buffer.Len()
		fmt.Fprintf(&buffer, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xrefOffset := buffer.Len()
	fmt.Fprintf(&buffer, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for index := 1; index <= len(objects); index++ {
		fmt.Fprintf(&buffer, "%010d 00000 n \n", offsets[index])
	}
	fmt.Fprintf(&buffer, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		len(objects)+1, xrefOffset)
	return buffer.Bytes()
}

func TestPDFExtractorUsesEngineText(t *testing.T) {
	engine := &fakePDFTextEngine{text: strings.Repeat("meaningful pdf paragraph text ", 5)}
	extractor := appextractors.NewPDFExtractor(engine, nil, 1024*1024)
	path := writeTemporaryFile(t, "doc.pdf", buildMinimalPDF("ignored"))

	result, err := extractor.Extract(context.Background(), path)
	require.NoError(t, err)
	require.Contains(t, result.Text, "meaningful pdf paragraph")
	require.False(t, result.Partial)
}

func TestPDFExtractorPureGoFallback(t *testing.T) {
	pdfBytes := buildMinimalPDF("Meridian Bank loan pre-approval letter enclosed here")
	path := writeTemporaryFile(t, "letter.pdf", pdfBytes)
	extractor := appextractors.NewPDFExtractor(nil, nil, 1024*1024)

	result, err := extractor.Extract(context.Background(), path)
	require.NoError(t, err)
	require.Contains(t, result.Text, "pre-approval")
}

func TestPDFExtractorScannedRoutesToOCR(t *testing.T) {
	engine := &fakePDFTextEngine{
		text:       "", // parseable but no text layer → scanned
		pageImages: [][]byte{[]byte("page-1"), []byte("page-2")},
	}
	ocr := &fakeOCRClient{text: "scanned receipt total $42.17", confidence: 0.8}
	extractor := appextractors.NewPDFExtractor(engine, ocr, 1024*1024)
	path := writeTemporaryFile(t, "scan.pdf", buildMinimalPDF("x"))

	result, err := extractor.Extract(context.Background(), path)
	require.NoError(t, err)
	require.Contains(t, result.Text, "scanned receipt")
	require.Equal(t, 2, ocr.calls, "every rendered page goes through OCR")
	require.False(t, result.Partial)
}

func TestPDFExtractorScannedWithoutOCRIsPartial(t *testing.T) {
	engine := &fakePDFTextEngine{text: ""}
	extractor := appextractors.NewPDFExtractor(engine, nil, 1024*1024)
	path := writeTemporaryFile(t, "scan.pdf", buildMinimalPDF("x"))

	result, err := extractor.Extract(context.Background(), path)
	require.NoError(t, err)
	require.True(t, result.Partial)
	require.Contains(t, result.PartialReason, "ocr unavailable")
}

func TestPDFExtractorCorruptDocumentErrors(t *testing.T) {
	path := writeTemporaryFile(t, "corrupt.pdf", []byte("%PDF-1.4 this is not a real pdf at all"))
	extractor := appextractors.NewPDFExtractor(nil, nil, 1024*1024)

	_, err := extractor.Extract(context.Background(), path)
	require.Error(t, err, "unparseable pdf must error so it lands failed, not partial")
}

func TestThumbnailGeneratorResizesAndCaches(t *testing.T) {
	source := image.NewRGBA(image.Rect(0, 0, 1024, 640))
	for x := 0; x < 1024; x++ {
		for y := 0; y < 640; y++ {
			source.Set(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 128, A: 255})
		}
	}
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, source))
	imagePath := writeTemporaryFile(t, "big.png", encoded.Bytes())

	thumbnailDirectory := t.TempDir()
	generator := appextractors.NewThumbnailGenerator(thumbnailDirectory, 512)

	thumbnailPath, err := generator.Generate(context.Background(), imagePath, "cafebabe")
	require.NoError(t, err)
	require.Equal(t, filepath.Join(thumbnailDirectory, "cafebabe.png"), thumbnailPath)

	thumbnailFile, err := os.Open(thumbnailPath)
	require.NoError(t, err)
	defer thumbnailFile.Close()
	decoded, err := png.Decode(thumbnailFile)
	require.NoError(t, err)
	require.LessOrEqual(t, decoded.Bounds().Dx(), 512)
	require.LessOrEqual(t, decoded.Bounds().Dy(), 512)
	require.Equal(t, 512, decoded.Bounds().Dx(), "longest side scales to the cap")

	cachedPath, err := generator.Generate(context.Background(), imagePath, "cafebabe")
	require.NoError(t, err)
	require.Equal(t, thumbnailPath, cachedPath)
}

func TestThumbnailGeneratorRejectsNonImages(t *testing.T) {
	path := writeTemporaryFile(t, "not-image.png", []byte("plainly not a png"))
	generator := appextractors.NewThumbnailGenerator(t.TempDir(), 512)
	_, err := generator.Generate(context.Background(), path, "hash")
	require.Error(t, err)
}
