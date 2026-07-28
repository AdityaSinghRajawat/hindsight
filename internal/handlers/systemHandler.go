package handlers

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hindsight-app/hindsight/internal/config"
	customtypes "github.com/hindsight-app/hindsight/internal/customTypes"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (systemHandler *SystemHandler) Ping(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.SystemPingParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode ping params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	if err := params.Validate(); err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	return customtypes.SystemPing{Pong: true, Version: systemHandler.version}, nil
}

func (systemHandler *SystemHandler) Status(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.SystemStatusParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode status params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	if err := params.Validate(); err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	status, customErr := systemHandler.indexService.Status(ctx)
	if customErr != nil {
		return nil, customErr
	}

	return status, nil
}

func (systemHandler *SystemHandler) Shutdown(
	ctx context.Context,
	rawParams json.RawMessage,
) (any, *config.CustomError) {
	var params customtypes.SystemShutdownParams
	if err := utils.DecodeParams(rawParams, &params); err != nil {
		return nil, utils.LogAndReturnCustomError(
			ctx,
			fmt.Errorf("decode shutdown params: %w", err),
			config.GetErrCodeBadRequest(),
		)
	}

	if err := params.Validate(); err != nil {
		return nil, utils.LogAndReturnCustomError(ctx, err, config.GetErrCodeBadRequest())
	}

	utils.LogInfo(ctx, config.GetMessageShutdownInitiated())
	systemHandler.shutdownFunc()

	return customtypes.SystemShutdown{Stopping: true}, nil
}
