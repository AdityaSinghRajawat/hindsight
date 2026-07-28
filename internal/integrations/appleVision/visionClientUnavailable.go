//go:build !(darwin && cgo)

package applevision

import (
	"context"
	"errors"
)

// VisionClient's real implementation requires darwin + CGO; this variant lets
// every platform compile and reports unavailability at construction, which
// routes image files to filename-only indexing (real degradation, not a stub
// that pretends to work).
type VisionClient struct{}

func NewVisionClient() (*VisionClient, error) {
	return nil, errors.New("apple vision requires macOS with CGO enabled")
}

func (visionClient *VisionClient) RecognizeText(
	ctx context.Context,
	imageBytes []byte,
) (string, float64, error) {
	return "", 0, errors.New("apple vision is not available on this platform")
}

func (visionClient *VisionClient) Close(ctx context.Context) error { return nil }
