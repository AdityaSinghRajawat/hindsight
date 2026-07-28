package handlers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hindsight-app/hindsight/internal/config"
	customtypes "github.com/hindsight-app/hindsight/internal/customTypes"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (indexHandler *IndexHandler) AddFolder(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.IndexAddFolderParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode addFolder params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	folderModel, err := params.ToFolderModel()
	if err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	result, customErr := indexHandler.indexService.AddFolder(ctx, folderModel)
	if customErr != nil {
		return nil, customErr
	}

	return result, nil
}

func (indexHandler *IndexHandler) RemoveFolder(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.IndexRemoveFolderParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode removeFolder params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	if err := params.Validate(); err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	result, customErr := indexHandler.indexService.RemoveFolder(ctx, params.Path)
	if customErr != nil {
		return nil, customErr
	}

	return result, nil
}

func (indexHandler *IndexHandler) ListFolders(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.IndexListFoldersParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode listFolders params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	if err := params.Validate(); err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	folderList, customErr := indexHandler.indexService.ListFolders(ctx)
	if customErr != nil {
		return nil, customErr
	}

	return folderList, nil
}

func (indexHandler *IndexHandler) Rescan(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.IndexRescanParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode rescan params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	if err := params.Validate(); err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	result, customErr := indexHandler.indexService.Rescan(ctx, params.Path)
	if customErr != nil {
		return nil, customErr
	}

	return result, nil
}
