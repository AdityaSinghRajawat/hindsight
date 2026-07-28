//go:build !((linux || windows) && cgo && !noocr)

package tesseract

import (
	"context"
	"errors"
)

// TesseractClient's real implementation requires linux/windows + CGO; this
// variant lets every platform compile and reports unavailability at
// construction so image files degrade to filename-only indexing.
type TesseractClient struct{}

func NewTesseractClient() (*TesseractClient, error) {
	return nil, errors.New("tesseract requires linux or windows with CGO enabled")
}

func (tesseractClient *TesseractClient) RecognizeText(
	ctx context.Context,
	imageBytes []byte,
) (string, float64, error) {
	return "", 0, errors.New("tesseract is not available on this platform")
}

func (tesseractClient *TesseractClient) Close(ctx context.Context) error { return nil }
