package rpc

import (
	"encoding/json"
	"time"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/utils"
)

const jsonRPCVersion = "2.0"

// JSON-RPC 2.0 reserved codes, used only for protocol-level failures (§8).
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type response struct {
	JSONRPC string               `json:"jsonrpc"`
	ID      any                  `json:"id"`
	Result  any                  `json:"result,omitempty"`
	Error   *utils.ResponseError `json:"error,omitempty"`
}

func successResponse(incomingRequest request, result any, duration time.Duration) response {
	shaped := utils.ShapeSuccessResult(result, duration)
	return response{JSONRPC: jsonRPCVersion, ID: incomingRequest.ID, Result: shaped}
}

func errorResponse(incomingRequest request, customError *config.CustomError) response {
	shaped := utils.ShapeErrorObject(customError)
	return response{JSONRPC: jsonRPCVersion, ID: incomingRequest.ID, Error: &shaped}
}

func protocolErrorResponse(id any, code int, message string) response {
	return response{
		JSONRPC: jsonRPCVersion,
		ID:      id,
		Error:   &utils.ResponseError{Code: code, ErrCode: "PROTOCOL_ERROR", Message: message},
	}
}
