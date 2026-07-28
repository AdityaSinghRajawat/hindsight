package extractors

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/hindsight-app/hindsight/internal/utils"
)

func (textExtractor *TextExtractor) Name() string { return "text" }

// Extract reads plain text/Markdown/CSV content. The whole file is hashed even
// when the indexed text is truncated at the size cap, so dedupe stays correct.
func (textExtractor *TextExtractor) Extract(
	ctx context.Context,
	filePath string,
) (ExtractionResult, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return ExtractionResult{}, fmt.Errorf("open text file %s: %w", filePath, err)
	}
	defer file.Close()

	var textBuffer bytes.Buffer
	limitedText := &cappedWriter{destination: &textBuffer, capacity: textExtractor.maxFileSizeBytes}
	source := io.TeeReader(contextReader{ctx: ctx, reader: file}, limitedText)
	contentHash, err := utils.ComputeContentHash(source)
	if err != nil {
		return ExtractionResult{}, fmt.Errorf("read text file %s: %w", filePath, err)
	}

	result := ExtractionResult{
		Text:        sanitizeText(textBuffer.String()),
		ContentHash: contentHash,
	}
	if limitedText.truncated {
		result.Partial = true
		result.PartialReason = "text truncated at size limit"
	}
	return result, nil
}

func sanitizeText(text string) string {
	valid := strings.ToValidUTF8(text, "")
	return strings.ReplaceAll(valid, "\x00", "")
}

// cappedWriter keeps the first capacity bytes and records whether input
// overflowed, letting the full stream still flow to the hasher.
type cappedWriter struct {
	destination *bytes.Buffer
	capacity    int64
	written     int64
	truncated   bool
}

func (writer *cappedWriter) Write(data []byte) (int, error) {
	remaining := writer.capacity - writer.written
	if remaining <= 0 {
		writer.truncated = true
		return len(data), nil
	}
	if int64(len(data)) > remaining {
		writer.destination.Write(data[:remaining])
		writer.written += remaining
		writer.truncated = true
		return len(data), nil
	}
	writer.destination.Write(data)
	writer.written += int64(len(data))
	return len(data), nil
}

// contextReader aborts long reads when the per-file timeout fires.
type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (contextReader contextReader) Read(buffer []byte) (int, error) {
	if err := contextReader.ctx.Err(); err != nil {
		return 0, err
	}
	return contextReader.reader.Read(buffer)
}
