//go:build darwin && cgo

package applevision

/*
#cgo LDFLAGS: -framework Foundation -framework Vision -framework CoreGraphics -framework ImageIO
#include <stdlib.h>
#include "visionBridge.h"
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unsafe"

	"github.com/hindsight-app/hindsight/internal/utils"
)

type recognitionOutcome struct {
	text       string
	confidence float64
	err        error
}

// RecognizeText runs Apple Vision OCR on encoded image bytes. The Vision call
// itself is not cancellable, so it runs in its own goroutine and the context
// deadline abandons the wait rather than the work.
func (visionClient *VisionClient) RecognizeText(
	ctx context.Context,
	imageBytes []byte,
) (string, float64, error) {
	startTime := time.Now()
	defer utils.LogInfoWithTimeTaken(ctx, "vision ocr", startTime)

	if len(imageBytes) == 0 {
		return "", 0, errors.New("empty image data")
	}

	outcomeChannel := make(chan recognitionOutcome, 1)
	go func() {
		outcomeChannel <- recognizeWithBridge(imageBytes)
	}()

	select {
	case outcome := <-outcomeChannel:
		return outcome.text, outcome.confidence, outcome.err
	case <-ctx.Done():
		return "", 0, fmt.Errorf("vision ocr: %w", ctx.Err())
	}
}

func recognizeWithBridge(imageBytes []byte) recognitionOutcome {
	var averageConfidence C.double
	var errorMessage *C.char

	recognized := C.hindsightRecognizeText(
		(*C.uchar)(unsafe.Pointer(&imageBytes[0])),
		C.ulong(len(imageBytes)),
		&averageConfidence,
		&errorMessage,
	)
	if recognized == nil {
		message := "vision recognition failed"
		if errorMessage != nil {
			message = C.GoString(errorMessage)
			C.free(unsafe.Pointer(errorMessage))
		}
		return recognitionOutcome{err: errors.New(message)}
	}
	defer C.free(unsafe.Pointer(recognized))
	return recognitionOutcome{
		text:       C.GoString(recognized),
		confidence: float64(averageConfidence),
	}
}

func (visionClient *VisionClient) Close(ctx context.Context) error { return nil }
