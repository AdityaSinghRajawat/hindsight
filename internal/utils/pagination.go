package utils

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"github.com/hindsight-app/hindsight/internal/config"
)

// ParseCursorLimitParams normalizes the limit against optional default and hard bounds.
func ParseCursorLimitParams(limit int, cursor string, bounds ...int) (int, string) {
	defaultLimit := config.PaginationLimitDefault()
	hardLimit := config.PaginationLimitMax()
	if len(bounds) > 0 && bounds[0] > 0 {
		defaultLimit = bounds[0]
	}
	if len(bounds) > 1 && bounds[1] > 0 {
		hardLimit = bounds[1]
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > hardLimit {
		limit = hardLimit
	}
	return limit, cursor
}

// PaginationCursor is the opaque, base64-encoded cursor every list API uses.
type PaginationCursor struct {
	LastID    int64
	LastScore float64
}

func NewPaginationCursor(lastID int64, lastScore float64) PaginationCursor {
	return PaginationCursor{LastID: lastID, LastScore: lastScore}
}

func (paginationCursor PaginationCursor) Encode() string {
	raw := strconv.FormatInt(paginationCursor.LastID, 10) + "|" +
		strconv.FormatFloat(paginationCursor.LastScore, 'f', -1, 64)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodePaginationCursor decodes an opaque cursor. An empty cursor is the
// first page and decodes to the zero value with no error.
func DecodePaginationCursor(encoded string) (PaginationCursor, error) {
	if encoded == "" {
		return PaginationCursor{}, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return PaginationCursor{}, fmt.Errorf("decode pagination cursor: %w", err)
	}
	lastIDPart, lastScorePart, found := strings.Cut(string(raw), "|")
	if !found {
		return PaginationCursor{}, fmt.Errorf("decode pagination cursor: missing separator")
	}
	lastID, err := strconv.ParseInt(lastIDPart, 10, 64)
	if err != nil {
		return PaginationCursor{}, fmt.Errorf("decode pagination cursor id: %w", err)
	}
	lastScore, err := strconv.ParseFloat(lastScorePart, 64)
	if err != nil {
		return PaginationCursor{}, fmt.Errorf("decode pagination cursor score: %w", err)
	}
	return PaginationCursor{LastID: lastID, LastScore: lastScore}, nil
}
