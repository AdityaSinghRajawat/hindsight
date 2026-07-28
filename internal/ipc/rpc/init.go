package rpc

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"sync"

	"github.com/hindsight-app/hindsight/internal/config"
)

type MethodFunc func(context.Context, json.RawMessage) (any, *config.CustomError)

type Server struct {
	configuration *config.Config
	logger        *slog.Logger
	methods       map[string]MethodFunc
	listener      net.Listener
	connections   map[net.Conn]struct{}
	connectionsWG sync.WaitGroup
	mutex         sync.Mutex
	closed        bool
}

func NewServer(configuration *config.Config, logger *slog.Logger) *Server {
	return &Server{
		configuration: configuration,
		logger:        logger,
		methods:       map[string]MethodFunc{},
		connections:   map[net.Conn]struct{}{},
	}
}

type Client struct {
	socketPath string
}

func NewClient(socketPath string) *Client {
	return &Client{socketPath: socketPath}
}

type RemoteError struct {
	Code    int
	ErrCode string
	Message string
}

func NewRemoteError(code int, errCode string, message string) *RemoteError {
	return &RemoteError{Code: code, ErrCode: errCode, Message: message}
}
