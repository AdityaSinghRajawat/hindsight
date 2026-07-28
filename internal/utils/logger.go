package utils

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/hindsight-app/hindsight/internal/config"
)

type LoggerKey struct{}

type RequestIDKey struct{}

func NewLogger(level string, format string, logDirectory string) *slog.Logger {
	slogLevel := parseLogLevel(level)
	var handlers []slog.Handler

	if fileHandler := newLogFileHandler(logDirectory, slogLevel); fileHandler != nil {
		handlers = append(handlers, fileHandler)
	}

	consoleAsJSON := format == "json" || (format == "auto" && !isTerminal(os.Stderr))
	if consoleAsJSON {
		handlers = append(
			handlers,
			slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slogLevel}),
		)
	} else {
		handlers = append(handlers, slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slogLevel}))
	}

	return slog.New(newFanoutHandler(handlers...))
}

func parseLogLevel(level string) slog.Level {
	switch level {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func isTerminal(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func newLogFileHandler(logDirectory string, level slog.Level) slog.Handler {
	if logDirectory == "" {
		return nil
	}
	if err := os.MkdirAll(logDirectory, 0700); err != nil {
		return nil
	}
	writer := &rotatingFileWriter{
		path:     filepath.Join(logDirectory, config.GetLogFileName()),
		maxBytes: config.GetLogFileMaxSizeBytes(),
	}
	return slog.NewJSONHandler(writer, &slog.HandlerOptions{Level: level})
}

// rotatingFileWriter keeps the current log plus one ".old" backup, rotating
// when the current file would exceed the configured size.
type rotatingFileWriter struct {
	path     string
	maxBytes int64
	mutex    sync.Mutex
	file     *os.File
	size     int64
}

func (writer *rotatingFileWriter) Write(entry []byte) (int, error) {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	if writer.file == nil {
		if err := writer.open(); err != nil {
			return 0, err
		}
	}
	if writer.size+int64(len(entry)) > writer.maxBytes {
		if err := writer.rotate(); err != nil {
			return 0, err
		}
	}
	written, err := writer.file.Write(entry)
	writer.size += int64(written)
	return written, err
}

func (writer *rotatingFileWriter) open() error {
	file, err := os.OpenFile(writer.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return fmt.Errorf("open log file %s: %w", writer.path, err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return fmt.Errorf("stat log file %s: %w", writer.path, err)
	}
	writer.file = file
	writer.size = info.Size()
	return nil
}

func (writer *rotatingFileWriter) rotate() error {
	writer.file.Close()
	writer.file = nil
	if err := os.Rename(writer.path, writer.path+".old"); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("rotate log file %s: %w", writer.path, err)
	}
	return writer.open()
}

type fanoutHandler struct {
	handlers []slog.Handler
}

func newFanoutHandler(handlers ...slog.Handler) *fanoutHandler {
	return &fanoutHandler{handlers: handlers}
}

func (handler *fanoutHandler) Enabled(ctx context.Context, level slog.Level) bool {
	for _, nested := range handler.handlers {
		if nested.Enabled(ctx, level) {
			return true
		}
	}
	return false
}

func (handler *fanoutHandler) Handle(ctx context.Context, record slog.Record) error {
	var firstErr error
	for _, nested := range handler.handlers {
		if !nested.Enabled(ctx, record.Level) {
			continue
		}
		if err := nested.Handle(ctx, record.Clone()); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (handler *fanoutHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	nested := make([]slog.Handler, len(handler.handlers))
	for index, existing := range handler.handlers {
		nested[index] = existing.WithAttrs(attrs)
	}
	return newFanoutHandler(nested...)
}

func (handler *fanoutHandler) WithGroup(name string) slog.Handler {
	nested := make([]slog.Handler, len(handler.handlers))
	for index, existing := range handler.handlers {
		nested[index] = existing.WithGroup(name)
	}
	return newFanoutHandler(nested...)
}

func WithLogger(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, LoggerKey{}, logger)
}

func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, RequestIDKey{}, requestID)
}

func GetLogger(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(LoggerKey{}).(*slog.Logger); ok {
		return logger
	}
	return slog.New(slog.DiscardHandler)
}

func GetRequestID(ctx context.Context) string {
	if requestID, ok := ctx.Value(RequestIDKey{}).(string); ok {
		return requestID
	}
	return "unknown"
}

func LogInfo(ctx context.Context, message string, attributes ...slog.Attr) {
	GetLogger(ctx).LogAttrs(ctx, slog.LevelInfo, message,
		append(attributes, slog.String("request_id", GetRequestID(ctx)))...)
}

func LogDebug(ctx context.Context, message string, attributes ...slog.Attr) {
	GetLogger(ctx).LogAttrs(ctx, slog.LevelDebug, message,
		append(attributes, slog.String("request_id", GetRequestID(ctx)))...)
}

func LogError(ctx context.Context, err error, attributes ...slog.Attr) {
	GetLogger(ctx).LogAttrs(ctx, slog.LevelError, err.Error(),
		append(attributes, slog.String("request_id", GetRequestID(ctx)))...)
}

func LogErrorWithStacktrace(ctx context.Context, err error, attributes ...slog.Attr) {
	LogError(ctx, err, append(attributes, slog.String("stacktrace", string(debug.Stack())))...)
}

func LogInfoWithTimeTaken(ctx context.Context, message string, startTime time.Time) {
	LogInfo(ctx, fmt.Sprintf("%s - time taken: %.2f ms", message, ComputeTimeTaken(startTime)))
}

func LogWithMasking(ctx context.Context, message string, data any, extraSensitiveKeys ...string) {
	allKeys := append(extraSensitiveKeys, config.GetSensitiveLogKeys()...)
	LogInfo(ctx, message, slog.Any("data", maskAny(data, allKeys...)))
}

// LogInfoWithoutCtx exists only for bootstrap lines emitted before any
// request context is available; prefer the ctx variants everywhere else.
func LogInfoWithoutCtx(logger *slog.Logger, message string, attributes ...slog.Attr) {
	logger.LogAttrs(context.Background(), slog.LevelInfo, message, attributes...)
}

func maskAny(data any, sensitiveKeys ...string) any {
	encoded, err := json.Marshal(data)
	if err != nil {
		return "unmaskable"
	}
	var decoded any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return "unmaskable"
	}
	loweredKeys := make(map[string]struct{}, len(sensitiveKeys))
	for _, key := range sensitiveKeys {
		loweredKeys[strings.ToLower(key)] = struct{}{}
	}
	return maskValue(decoded, loweredKeys)
}

func maskValue(value any, sensitiveKeys map[string]struct{}) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, nested := range typed {
			if _, sensitive := sensitiveKeys[strings.ToLower(key)]; sensitive {
				typed[key] = "***"
				continue
			}
			typed[key] = maskValue(nested, sensitiveKeys)
		}
		return typed
	case []any:
		for index, item := range typed {
			typed[index] = maskValue(item, sensitiveKeys)
		}
		return typed
	default:
		return value
	}
}
