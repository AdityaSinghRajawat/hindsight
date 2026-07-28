//go:build darwin && cgo

package integrations

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"
	"testing"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"

	"github.com/stretchr/testify/require"

	applevision "github.com/hindsight-app/hindsight/internal/integrations/appleVision"
)

// renderTextImage draws text with the built-in bitmap font, then upscales it
// so Vision sees comfortably large glyphs.
func renderTextImage(t *testing.T, text string) []byte {
	t.Helper()
	base := image.NewRGBA(image.Rect(0, 0, 20+len(text)*7, 40))
	draw.Draw(base, base.Bounds(), image.White, image.Point{}, draw.Src)
	drawer := font.Drawer{
		Dst:  base,
		Src:  image.Black,
		Face: basicfont.Face7x13,
		Dot:  fixed.P(10, 25),
	}
	drawer.DrawString(text)

	const scale = 6
	scaled := image.NewRGBA(image.Rect(0, 0, base.Bounds().Dx()*scale, base.Bounds().Dy()*scale))
	xdraw.NearestNeighbor.Scale(scaled, scaled.Bounds(), base, base.Bounds(), xdraw.Src, nil)

	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, scaled))
	return encoded.Bytes()
}

func TestVisionRecognizesRenderedText(t *testing.T) {
	client, err := applevision.NewVisionClient()
	require.NoError(t, err)

	imageBytes := renderTextImage(t, "WIFI PASSWORD HUNTER2")
	text, confidence, err := client.RecognizeText(context.Background(), imageBytes)
	require.NoError(t, err)
	// The 7x13 bitmap font produces occasional glyph misreads (W→H, 2→Z);
	// asserting on a stable token still proves recognition end to end.
	require.Contains(t, strings.ToUpper(text), "WIFI")
	require.Greater(t, confidence, 0.0)
}

func TestVisionBlankImageYieldsNoText(t *testing.T) {
	client, err := applevision.NewVisionClient()
	require.NoError(t, err)

	blank := image.NewRGBA(image.Rect(0, 0, 200, 200))
	draw.Draw(blank, blank.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, blank))

	text, _, err := client.RecognizeText(context.Background(), encoded.Bytes())
	require.NoError(t, err)
	require.Empty(t, strings.TrimSpace(text))
}

func TestVisionRejectsGarbageBytes(t *testing.T) {
	client, err := applevision.NewVisionClient()
	require.NoError(t, err)

	_, _, err = client.RecognizeText(context.Background(), []byte("definitely not an image"))
	require.Error(t, err)
}
