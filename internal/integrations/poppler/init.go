package poppler

import (
	"fmt"
	"os/exec"
)

type PdfToTextClient struct {
	pdfToTextPath string
	pdfToPpmPath  string
}

// NewPdfToTextClient locates the poppler binaries; an error means PDFs fall
// back to the pure-Go extraction path.
func NewPdfToTextClient() (*PdfToTextClient, error) {
	pdfToTextPath, err := exec.LookPath("pdftotext")
	if err != nil {
		return nil, fmt.Errorf("pdftotext not found: %w", err)
	}
	pdfToPpmPath, err := exec.LookPath("pdftoppm")
	if err != nil {
		pdfToPpmPath = "" // text extraction still works; scanned-PDF OCR routing will not
	}
	return &PdfToTextClient{pdfToTextPath: pdfToTextPath, pdfToPpmPath: pdfToPpmPath}, nil
}
