package poppler

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/hindsight-app/hindsight/internal/utils"
)

func (pdfToTextClient *PdfToTextClient) ExtractText(
	ctx context.Context,
	pdfPath string,
) (string, error) {
	startTime := time.Now()
	defer utils.LogInfoWithTimeTaken(ctx, "poppler pdftotext", startTime)

	var stdout, stderr bytes.Buffer
	command := exec.CommandContext(
		ctx,
		pdfToTextClient.pdfToTextPath,
		"-enc",
		"UTF-8",
		pdfPath,
		"-",
	)
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("pdftotext %s: %w (stderr: %s)", pdfPath, err, stderr.String())
	}
	return stdout.String(), nil
}

// RenderPageImages rasterizes the first maxPages pages to PNG bytes for the
// scanned-PDF OCR route.
func (pdfToTextClient *PdfToTextClient) RenderPageImages(
	ctx context.Context,
	pdfPath string,
	maxPages int,
) ([][]byte, error) {
	if pdfToTextClient.pdfToPpmPath == "" {
		return nil, fmt.Errorf("pdftoppm not available for %s", pdfPath)
	}
	startTime := time.Now()
	defer utils.LogInfoWithTimeTaken(ctx, "poppler pdftoppm", startTime)

	outputDirectory, err := os.MkdirTemp("", "hindsight-pdf")
	if err != nil {
		return nil, fmt.Errorf("create render directory: %w", err)
	}
	defer os.RemoveAll(outputDirectory)

	prefix := filepath.Join(outputDirectory, "page")
	var stderr bytes.Buffer
	command := exec.CommandContext(ctx, pdfToTextClient.pdfToPpmPath,
		"-png", "-r", "150", "-f", "1", "-l", strconv.Itoa(maxPages), pdfPath, prefix)
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("pdftoppm %s: %w (stderr: %s)", pdfPath, err, stderr.String())
	}

	pageFiles, err := filepath.Glob(prefix + "*.png")
	if err != nil {
		return nil, fmt.Errorf("list rendered pages: %w", err)
	}
	sort.Strings(pageFiles)
	pages := make([][]byte, 0, len(pageFiles))
	for _, pageFile := range pageFiles {
		pageBytes, err := os.ReadFile(pageFile)
		if err != nil {
			return nil, fmt.Errorf("read rendered page %s: %w", pageFile, err)
		}
		pages = append(pages, pageBytes)
	}
	return pages, nil
}
