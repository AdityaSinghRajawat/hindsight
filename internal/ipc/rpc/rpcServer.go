package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/utils"
)

func (server *Server) RegisterMethod(name string, handler MethodFunc) {
	server.methods[name] = handler
}

func (server *Server) Serve(ctx context.Context) error {
	socketPath := server.configuration.SocketPath()
	if err := os.MkdirAll(filepath.Dir(socketPath), 0700); err != nil {
		return fmt.Errorf("create socket directory: %w", err)
	}
	if err := removeStaleSocket(socketPath); err != nil {
		return err
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("listen on socket %s: %w", socketPath, err)
	}
	if err := os.Chmod(socketPath, 0600); err != nil {
		listener.Close()
		return fmt.Errorf("restrict socket permissions: %w", err)
	}

	server.mutex.Lock()
	server.listener = listener
	server.mutex.Unlock()

	for {
		connection, err := listener.Accept()
		if err != nil {
			if server.isClosed() || errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("accept connection: %w", err)
		}
		server.trackConnection(connection)
		server.connectionsWG.Add(1)
		go func() {
			defer server.connectionsWG.Done()
			defer server.forgetConnection(connection)
			server.serveConnection(ctx, connection)
		}()
	}
}

// removeStaleSocket deletes a leftover socket file only when nothing answers
// on it, so a second daemon instance fails loudly instead of stealing the path.
func removeStaleSocket(socketPath string) error {
	if _, err := os.Stat(socketPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	probe, err := net.DialTimeout("unix", socketPath, time.Second)
	if err == nil {
		probe.Close()
		return fmt.Errorf("socket %s is already in use by a running daemon", socketPath)
	}
	if err := os.Remove(socketPath); err != nil {
		return fmt.Errorf("remove stale socket %s: %w", socketPath, err)
	}
	return nil
}

func (server *Server) serveConnection(ctx context.Context, connection net.Conn) {
	defer connection.Close()
	scanner := bufio.NewScanner(connection)
	scanner.Buffer(make([]byte, 64*1024), config.GetRPCMaxLineBytes())
	encoder := json.NewEncoder(connection)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var incomingRequest request
		if err := json.Unmarshal(line, &incomingRequest); err != nil {
			encoder.Encode(protocolErrorResponse(nil, codeParseError, "invalid JSON: "+err.Error()))
			continue
		}
		if incomingRequest.JSONRPC != jsonRPCVersion || incomingRequest.Method == "" {
			encoder.Encode(
				protocolErrorResponse(
					incomingRequest.ID,
					codeInvalidRequest,
					"invalid JSON-RPC 2.0 request",
				),
			)
			continue
		}
		if err := encoder.Encode(server.handle(ctx, incomingRequest)); err != nil {
			return
		}
	}
}

// handle runs the interceptor chain for one request: recovery, request-ID and
// logger injection, per-request timeout, and request logging.
func (server *Server) handle(ctx context.Context, incomingRequest request) response {
	handlerFunc, exists := server.methods[incomingRequest.Method]
	if !exists {
		return protocolErrorResponse(
			incomingRequest.ID,
			codeMethodNotFound,
			"method not found: "+incomingRequest.Method,
		)
	}
	ctx = utils.WithRequestID(utils.WithLogger(ctx, server.logger), uuid.NewString())
	ctx, cancel := context.WithTimeout(ctx, server.requestTimeout(incomingRequest.Method))
	defer cancel()

	startTime := time.Now()
	result, customError := server.invoke(ctx, handlerFunc, incomingRequest)
	utils.LogInfoWithTimeTaken(ctx, incomingRequest.Method, startTime)

	if customError != nil {
		if errors.Is(customError.Err, context.DeadlineExceeded) {
			customError = config.NewCustomError(customError.Err, config.GetErrCodeRequestTimeout())
		}
		return errorResponse(incomingRequest, customError)
	}
	return successResponse(incomingRequest, result, time.Since(startTime))
}

// requestTimeout keeps the hard search latency ceiling on search methods while
// giving index-management methods room for large folder scans.
func (server *Server) requestTimeout(method string) time.Duration {
	if strings.HasPrefix(method, "search.") {
		return server.configuration.SearchTimeout()
	}
	return config.GetSlowRequestTimeout()
}

func (server *Server) invoke(
	ctx context.Context,
	handlerFunc MethodFunc,
	incomingRequest request,
) (result any, customError *config.CustomError) {
	defer func() {
		if recovered := recover(); recovered != nil {
			panicErr := fmt.Errorf("panic in %s: %v", incomingRequest.Method, recovered)
			utils.LogErrorWithStacktrace(ctx, panicErr)
			result = nil
			customError = config.NewCustomError(panicErr, config.GetErrCodeInternalServerError())
		}
	}()
	return handlerFunc(ctx, incomingRequest.Params)
}

func (server *Server) Shutdown(ctx context.Context) error {
	server.mutex.Lock()
	server.closed = true
	listener := server.listener
	server.mutex.Unlock()

	if listener != nil {
		listener.Close()
	}

	drained := make(chan struct{})
	go func() {
		server.connectionsWG.Wait()
		close(drained)
	}()
	select {
	case <-drained:
	case <-ctx.Done():
		server.closeAllConnections()
		<-drained
	}

	if err := os.Remove(server.configuration.SocketPath()); err != nil &&
		!errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove socket file: %w", err)
	}
	return nil
}

func (server *Server) isClosed() bool {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return server.closed
}

func (server *Server) trackConnection(connection net.Conn) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.connections[connection] = struct{}{}
}

func (server *Server) forgetConnection(connection net.Conn) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	delete(server.connections, connection)
}

func (server *Server) closeAllConnections() {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	for connection := range server.connections {
		connection.Close()
	}
}
