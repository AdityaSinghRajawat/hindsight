//go:build (linux || windows) && cgo && !noocr

package integrations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/integrations/tesseract"
)

func TestTesseractClientConstructs(t *testing.T) {
	client, err := tesseract.NewTesseractClient()
	require.NoError(t, err)

	_, _, err = client.RecognizeText(context.Background(), []byte("not an image"))
	require.Error(t, err, "garbage bytes must be rejected, not crash")
}
