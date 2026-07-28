//go:build (linux || windows) && cgo && !noocr

package tesseract

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/otiai10/gosseract/v2"

	"github.com/hindsight-app/hindsight/internal/utils"
)

type recognitionOutcome struct {
	text string
	err  error
}

// RecognizeText runs Tesseract OCR on encoded image bytes — the same result
// shape as the Vision client. Tesseract exposes no useful aggregate
// confidence through this path, so a fixed mid confidence is reported.
func (tesseractClient *TesseractClient) RecognizeText(
	ctx context.Context,
	imageBytes []byte,
) (string, float64, error) {
	startTime := time.Now()
	defer utils.LogInfoWithTimeTaken(ctx, "tesseract ocr", startTime)

	if len(imageBytes) == 0 {
		return "", 0, errors.New("empty image data")
	}

	outcomeChannel := make(chan recognitionOutcome, 1)
	go func() {
		client := gosseract.NewClient()
		defer client.Close()
		if err := client.SetImageFromBytes(imageBytes); err != nil {
			outcomeChannel <- recognitionOutcome{err: fmt.Errorf("set image: %w", err)}
			return
		}
		text, err := client.Text()
		outcomeChannel <- recognitionOutcome{text: text, err: err}
	}()

	select {
	case outcome := <-outcomeChannel:
		if outcome.err != nil {
			return "", 0, fmt.Errorf("tesseract ocr: %w", outcome.err)
		}
		return outcome.text, 0.5, nil
	case <-ctx.Done():
		return "", 0, fmt.Errorf("tesseract ocr: %w", ctx.Err())
	}
}

func (tesseractClient *TesseractClient) Close(ctx context.Context) error { return nil }
