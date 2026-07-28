package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (remoteError *RemoteError) Error() string {
	return fmt.Sprintf("%s (%s)", remoteError.Message, remoteError.ErrCode)
}

type clientResponse struct {
	JSONRPC string               `json:"jsonrpc"`
	ID      any                  `json:"id"`
	Result  json.RawMessage      `json:"result"`
	Error   *utils.ResponseError `json:"error"`
}

type clientResult struct {
	Ok   bool            `json:"ok"`
	Data json.RawMessage `json:"data"`
	Meta json.RawMessage `json:"meta"`
}

// Call performs one JSON-RPC request over the daemon socket and returns the
// envelope's data payload.
func (client *Client) Call(
	ctx context.Context,
	method string,
	params any,
) (json.RawMessage, error) {
	dialer := net.Dialer{}
	connection, err := dialer.DialContext(ctx, "unix", client.socketPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", config.GetMessageDaemonNotRunning(), err)
	}
	defer connection.Close()
	if deadline, hasDeadline := ctx.Deadline(); hasDeadline {
		connection.SetDeadline(deadline)
	}

	encodedParams, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("encode params for %s: %w", method, err)
	}
	requestEnvelope := request{
		JSONRPC: jsonRPCVersion,
		ID:      1,
		Method:  method,
		Params:  encodedParams,
	}
	if err := json.NewEncoder(connection).Encode(requestEnvelope); err != nil {
		return nil, fmt.Errorf("send request %s: %w", method, err)
	}

	line, err := bufio.NewReaderSize(connection, config.GetRPCMaxLineBytes()).ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("read response for %s: %w", method, err)
	}
	var responseEnvelope clientResponse
	if err := json.Unmarshal(line, &responseEnvelope); err != nil {
		return nil, fmt.Errorf("decode response for %s: %w", method, err)
	}
	if responseEnvelope.Error != nil {
		return nil, NewRemoteError(
			responseEnvelope.Error.Code,
			responseEnvelope.Error.ErrCode,
			responseEnvelope.Error.Message,
		)
	}
	var result clientResult
	if err := json.Unmarshal(responseEnvelope.Result, &result); err != nil {
		return nil, fmt.Errorf("decode result for %s: %w", method, err)
	}
	return result.Data, nil
}
