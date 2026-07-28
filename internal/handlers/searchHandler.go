package handlers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hindsight-app/hindsight/internal/config"
	customtypes "github.com/hindsight-app/hindsight/internal/customTypes"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (searchHandler *SearchHandler) Query(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.SearchQueryParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode search params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	request, err := params.ToSearchRequest()
	if err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	response, customErr := searchHandler.searchService.Query(ctx, request)
	if customErr != nil {
		return nil, customErr
	}

	return response, nil
}
