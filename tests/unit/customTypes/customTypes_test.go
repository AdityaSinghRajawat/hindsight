package customtypes

import (
	"testing"

	"github.com/stretchr/testify/require"

	customtypes "github.com/hindsight-app/hindsight/internal/customTypes"
	"github.com/hindsight-app/hindsight/internal/models"
)

func TestSearchQueryParamsToSearchRequest(t *testing.T) {
	after := int64(1000)
	params := customtypes.SearchQueryParams{
		Query: "quarterly report",
		Types: []models.FileTypeCategory{models.FileTypeCategoryPDF},
		After: &after,
		Limit: 20,
	}
	request, err := params.ToSearchRequest()
	require.NoError(t, err)
	require.Equal(t, "quarterly report", request.Query)
	require.Equal(t, 20, request.Limit)
	require.NotNil(t, request.After)
	require.Equal(t, int64(1000), request.After.UnixMilli())

	// Empty query fails required; an unknown type fails the dive/oneof tag.
	_, err = (&customtypes.SearchQueryParams{Query: ""}).ToSearchRequest()
	require.Error(t, err)
	_, err = (&customtypes.SearchQueryParams{
		Query: "q",
		Types: []models.FileTypeCategory{"spreadsheet"},
	}).ToSearchRequest()
	require.Error(t, err)
}
