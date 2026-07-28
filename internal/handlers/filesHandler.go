package handlers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hindsight-app/hindsight/internal/config"
	customtypes "github.com/hindsight-app/hindsight/internal/customTypes"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (filesHandler *FilesHandler) Get(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.FilesGetParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode file get params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	if err := params.Validate(); err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	detail, customErr := filesHandler.fileService.Get(ctx, params.FileID)
	if customErr != nil {
		return nil, customErr
	}

	return detail, nil
}

func (filesHandler *FilesHandler) Reindex(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.FilesReindexParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode reindex params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	if err := params.Validate(); err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	result, customErr := filesHandler.fileService.Reindex(ctx, params.FileID)
	if customErr != nil {
		return nil, customErr
	}

	return result, nil
}

func (filesHandler *FilesHandler) List(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.FilesListParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode file list params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	if err := params.Validate(); err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	limit, cursor := utils.ParseCursorLimitParams(
		params.Limit,
		params.Cursor,
		config.FileListLimitDefault(),
		config.FileListLimitMax(),
	)

	fileList, customErr := filesHandler.fileService.List(
		ctx,
		params.FolderID,
		params.StatusFilter(),
		limit,
		cursor,
	)
	if customErr != nil {
		return nil, customErr
	}

	return fileList, nil
}
