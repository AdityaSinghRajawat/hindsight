package utils

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	"github.com/hindsight-app/hindsight/internal/config"
)

type ResponseMeta struct {
	DurationMs int64 `json:"durationMs"`
}

type ResponseResult struct {
	Ok   bool         `json:"ok"`
	Data any          `json:"data"`
	Meta ResponseMeta `json:"meta"`
}

type ResponseError struct {
	Code    int    `json:"code"`
	ErrCode string `json:"errCode"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func ShapeSuccessResult(data any, duration time.Duration) ResponseResult {
	return ResponseResult{
		Ok:   true,
		Data: data,
		Meta: ResponseMeta{DurationMs: duration.Milliseconds()},
	}
}

func ShapeErrorObject(customError *config.CustomError) ResponseError {
	return ResponseError{
		Code:    CustomErrorCodeToRPCCode(customError.ErrCode),
		ErrCode: string(customError.ErrCode),
		Message: customError.Error(),
	}
}

func CustomErrorCodeToRPCCode(errCode config.CustomErrorCode) int {
	mapping := map[config.CustomErrorCode]int{
		config.GetErrCodeBadRequest():      1001,
		config.GetErrCodeRecordNotFound():  1002,
		config.GetErrCodeConflict():        1003,
		config.GetErrCodeUnavailable():     1004,
		config.GetErrCodePayloadTooLarge(): 1005,
		config.GetErrCodeRequestTimeout():  1006,
	}
	if rpcCode, exists := mapping[errCode]; exists {
		return rpcCode
	}
	return 1000 // internal
}

func LogAndReturnCustomError(
	ctx context.Context,
	err error,
	errCode config.CustomErrorCode,
) *config.CustomError {
	LogError(ctx, err)
	return config.NewCustomError(err, errCode)
}

// DecodeParams rejects unknown fields so client typos fail loudly instead of
// silently. Absent or empty params decode as an empty object.
func DecodeParams(rawParams json.RawMessage, target any) error {
	trimmed := bytes.TrimSpace(rawParams)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		trimmed = []byte("{}")
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
