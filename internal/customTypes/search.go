package customtypes

import (
	"fmt"
	"time"

	"github.com/go-playground/validator/v10"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/utils"
)

type SearchQueryParams struct {
	Query   string                    `json:"query"   validate:"required,max=512"`
	Types   []models.FileTypeCategory `json:"types"   validate:"omitempty,dive,oneof=IMAGE PDF TEXT OTHER"`
	Folders []string                  `json:"folders"`
	After   *int64                    `json:"after"`
	Before  *int64                    `json:"before"`
	Limit   int                       `json:"limit"   validate:"gte=0"`
	Cursor  string                    `json:"cursor"`
}

func (params *SearchQueryParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}
	return nil
}

func (params *SearchQueryParams) ToSearchRequest() (SearchRequest, error) {
	if err := params.Validate(); err != nil {
		return SearchRequest{}, err
	}

	limit, cursor := utils.ParseCursorLimitParams(
		params.Limit,
		params.Cursor,
		config.SearchResultLimitDefault(),
		config.SearchResultLimitMax(),
	)

	return SearchRequest{
		Query:   params.Query,
		Types:   params.Types,
		Folders: params.Folders,
		After:   millisPointerToTime(params.After),
		Before:  millisPointerToTime(params.Before),
		Limit:   limit,
		Cursor:  cursor,
	}, nil
}

func millisPointerToTime(value *int64) *time.Time {
	if value == nil {
		return nil
	}
	converted := time.UnixMilli(*value).UTC()
	return &converted
}

type SearchRequest struct {
	Query   string
	Types   []models.FileTypeCategory
	Folders []string
	After   *time.Time
	Before  *time.Time
	Limit   int
	Cursor  string
}

type SearchResult struct {
	FileID        int64   `json:"fileId"`
	ChunkID       int64   `json:"chunkId"`
	Path          string  `json:"path"`
	Filename      string  `json:"filename"`
	MimeType      string  `json:"mimeType"`
	Score         float64 `json:"score"`
	SnippetHTML   string  `json:"snippetHtml"`
	ThumbnailPath *string `json:"thumbnailPath"`
	ModifiedAt    int64   `json:"modifiedAt"`
}

type SearchDegraded struct {
	Semantic bool `json:"semantic"`
}

type SearchResponse struct {
	Results    []SearchResult `json:"results"`
	NextCursor *string        `json:"nextCursor"`
	Total      int            `json:"total"`
	Degraded   SearchDegraded `json:"degraded"`
}
