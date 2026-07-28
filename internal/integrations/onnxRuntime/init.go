//go:build cgo

package onnxruntime

import (
	"sync"
	"time"

	ort "github.com/yalue/onnxruntime_go"
)

type EmbeddingSession struct {
	modelPath      string
	vocabularyPath string

	mutex          sync.Mutex
	initializeOnce sync.Once
	initializeErr  error
	session        *ort.DynamicAdvancedSession
	tokenizer      *wordPieceTokenizer
	idleTimer      *time.Timer
}

func NewEmbeddingSession(modelPath string, vocabularyPath string) *EmbeddingSession {
	return &EmbeddingSession{modelPath: modelPath, vocabularyPath: vocabularyPath}
}
