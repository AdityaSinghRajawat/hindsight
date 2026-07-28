//go:build (linux || windows) && cgo && !noocr

package tesseract

type TesseractClient struct{}

func NewTesseractClient() (*TesseractClient, error) {
	return &TesseractClient{}, nil
}
