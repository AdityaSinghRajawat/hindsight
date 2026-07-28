package config

import "errors"

type CustomErrorCode string

type CustomError struct {
	Err     error           `json:"error"`
	ErrCode CustomErrorCode `json:"errCode"`
}

func NewCustomError(err error, errCode CustomErrorCode) *CustomError {
	return &CustomError{Err: err, ErrCode: errCode}
}

func (customError *CustomError) Error() string { return customError.Err.Error() }

func (customError *CustomError) Unwrap() error { return customError.Err }

type sharedErrCodes struct {
	errCodeBadRequest          CustomErrorCode
	errCodeInternalServerError CustomErrorCode
	errCodeRecordNotFound      CustomErrorCode
	errCodeConflict            CustomErrorCode
	errCodeUnavailable         CustomErrorCode
	errCodePayloadTooLarge     CustomErrorCode
	errCodeRequestTimeout      CustomErrorCode
}

var errCodeRegistry = sharedErrCodes{
	errCodeBadRequest:          "BAD_REQUEST",
	errCodeInternalServerError: "INTERNAL_SERVER_ERROR",
	errCodeRecordNotFound:      "RECORD_NOT_FOUND",
	errCodeConflict:            "CONFLICT",
	errCodeUnavailable:         "SERVICE_UNAVAILABLE",
	errCodePayloadTooLarge:     "PAYLOAD_TOO_LARGE",
	errCodeRequestTimeout:      "REQUEST_TIMEOUT",
}

func GetErrCodeBadRequest() CustomErrorCode { return errCodeRegistry.errCodeBadRequest }

func GetErrCodeInternalServerError() CustomErrorCode {
	return errCodeRegistry.errCodeInternalServerError
}

func GetErrCodeRecordNotFound() CustomErrorCode { return errCodeRegistry.errCodeRecordNotFound }

func GetErrCodeConflict() CustomErrorCode { return errCodeRegistry.errCodeConflict }

func GetErrCodeUnavailable() CustomErrorCode { return errCodeRegistry.errCodeUnavailable }

func GetErrCodePayloadTooLarge() CustomErrorCode { return errCodeRegistry.errCodePayloadTooLarge }

func GetErrCodeRequestTimeout() CustomErrorCode { return errCodeRegistry.errCodeRequestTimeout }

var (
	ErrRecordNotFound   = errors.New("record not found")
	ErrValidationFailed = errors.New("validation failed")
	ErrAlreadyExists    = errors.New("record already exists")
)
