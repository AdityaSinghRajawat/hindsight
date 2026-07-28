package extractors

import (
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Generate decodes an image and writes a bounded-size PNG thumbnail named by
// content hash, so unchanged files never re-render and renames share the
// cached artifact.
func (thumbnailGenerator *ThumbnailGenerator) Generate(
	ctx context.Context,
	filePath string,
	contentHash string,
) (string, error) {
	thumbnailPath := filepath.Join(thumbnailGenerator.thumbnailDirectory, contentHash+".png")
	if _, err := os.Stat(thumbnailPath); err == nil {
		return thumbnailPath, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	file, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("open image %s: %w", filePath, err)
	}
	defer file.Close()

	source, _, err := image.Decode(file)
	if err != nil {
		return "", fmt.Errorf("decode image %s: %w", filePath, err)
	}

	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return "", fmt.Errorf("image %s has empty bounds", filePath)
	}
	scale := 1.0
	longestSide := max(width, height)
	if longestSide > thumbnailGenerator.maxPixels {
		scale = float64(thumbnailGenerator.maxPixels) / float64(longestSide)
	}
	targetWidth := max(1, int(float64(width)*scale))
	targetHeight := max(1, int(float64(height)*scale))

	thumbnail := image.NewRGBA(image.Rect(0, 0, targetWidth, targetHeight))
	xdraw.ApproxBiLinear.Scale(thumbnail, thumbnail.Bounds(), source, bounds, xdraw.Over, nil)

	if err := os.MkdirAll(thumbnailGenerator.thumbnailDirectory, 0700); err != nil {
		return "", fmt.Errorf("create thumbnail directory: %w", err)
	}
	output, err := os.OpenFile(thumbnailPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return "", fmt.Errorf("create thumbnail %s: %w", thumbnailPath, err)
	}
	defer output.Close()
	if err := png.Encode(output, thumbnail); err != nil {
		os.Remove(thumbnailPath)
		return "", fmt.Errorf("encode thumbnail %s: %w", thumbnailPath, err)
	}
	return thumbnailPath, nil
}
