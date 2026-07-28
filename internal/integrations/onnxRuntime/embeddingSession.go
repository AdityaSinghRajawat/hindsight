//go:build cgo

package onnxruntime

import (
	"context"
	"fmt"
	"math"
	"os"
	"time"

	ort "github.com/yalue/onnxruntime_go"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/utils"
)

// Available reports whether the model can be loaded; the first call pays the
// initialization cost (lazy load per §6.5).
func (embeddingSession *EmbeddingSession) Available() bool {
	return embeddingSession.initialize() == nil
}

func (embeddingSession *EmbeddingSession) initialize() error {
	embeddingSession.initializeOnce.Do(func() {
		embeddingSession.initializeErr = embeddingSession.load()
	})
	return embeddingSession.initializeErr
}

func (embeddingSession *EmbeddingSession) load() error {
	if _, err := os.Stat(embeddingSession.modelPath); err != nil {
		return fmt.Errorf("embedding model not present at %s: %w", embeddingSession.modelPath, err)
	}
	tokenizer, err := newWordPieceTokenizer(embeddingSession.vocabularyPath)
	if err != nil {
		return err
	}
	embeddingSession.tokenizer = tokenizer

	if !ort.IsInitialized() {
		libraryPath, err := locateSharedLibrary()
		if err != nil {
			return err
		}
		ort.SetSharedLibraryPath(libraryPath)
		if err := ort.InitializeEnvironment(); err != nil {
			return fmt.Errorf("initialize onnx runtime: %w", err)
		}
	}
	return nil
}

func locateSharedLibrary() (string, error) {
	for _, candidate := range config.GetOnnxLibrarySearchPaths() {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("onnxruntime shared library not found in any known location")
}

// ensureSession opens the ONNX session on demand and arms the idle-unload
// timer that releases the ~100 MB of model memory between bursts of work.
func (embeddingSession *EmbeddingSession) ensureSession() (*ort.DynamicAdvancedSession, error) {
	embeddingSession.mutex.Lock()
	defer embeddingSession.mutex.Unlock()
	if embeddingSession.session == nil {
		session, err := ort.NewDynamicAdvancedSession(embeddingSession.modelPath,
			[]string{"input_ids", "attention_mask", "token_type_ids"},
			[]string{"last_hidden_state"}, nil)
		if err != nil {
			return nil, fmt.Errorf("open onnx session: %w", err)
		}
		embeddingSession.session = session
	}
	if embeddingSession.idleTimer != nil {
		embeddingSession.idleTimer.Stop()
	}
	embeddingSession.idleTimer = time.AfterFunc(
		config.GetOnnxIdleUnloadAfter(),
		embeddingSession.unloadSession,
	)
	return embeddingSession.session, nil
}

func (embeddingSession *EmbeddingSession) unloadSession() {
	embeddingSession.mutex.Lock()
	defer embeddingSession.mutex.Unlock()
	if embeddingSession.session != nil {
		embeddingSession.session.Destroy()
		embeddingSession.session = nil
	}
}

func (embeddingSession *EmbeddingSession) EmbedBatch(
	ctx context.Context,
	texts []string,
) ([][]float32, error) {
	startTime := time.Now()
	defer utils.LogInfoWithTimeTaken(ctx, "onnx embed batch", startTime)

	if err := embeddingSession.initialize(); err != nil {
		return nil, err
	}
	if len(texts) == 0 {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	session, err := embeddingSession.ensureSession()
	if err != nil {
		return nil, err
	}

	tokenized := make([][]int64, len(texts))
	sequenceLength := 0
	for index, text := range texts {
		tokenized[index] = embeddingSession.tokenizer.tokenize(
			text,
			config.GetEmbeddingMaxTokenCount(),
		)
		sequenceLength = max(sequenceLength, len(tokenized[index]))
	}

	batchSize := len(texts)
	inputIDs := make([]int64, batchSize*sequenceLength)
	attentionMask := make([]int64, batchSize*sequenceLength)
	tokenTypeIDs := make([]int64, batchSize*sequenceLength)
	for row, tokens := range tokenized {
		for column, tokenID := range tokens {
			inputIDs[row*sequenceLength+column] = tokenID
			attentionMask[row*sequenceLength+column] = 1
		}
	}

	shape := ort.NewShape(int64(batchSize), int64(sequenceLength))
	inputTensor, err := ort.NewTensor(shape, inputIDs)
	if err != nil {
		return nil, fmt.Errorf("create input tensor: %w", err)
	}
	defer inputTensor.Destroy()
	maskTensor, err := ort.NewTensor(shape, attentionMask)
	if err != nil {
		return nil, fmt.Errorf("create mask tensor: %w", err)
	}
	defer maskTensor.Destroy()
	typeTensor, err := ort.NewTensor(shape, tokenTypeIDs)
	if err != nil {
		return nil, fmt.Errorf("create token type tensor: %w", err)
	}
	defer typeTensor.Destroy()

	outputs := []ort.Value{nil}
	if err := session.Run([]ort.Value{inputTensor, maskTensor, typeTensor}, outputs); err != nil {
		return nil, fmt.Errorf("run onnx session: %w", err)
	}
	outputTensor, ok := outputs[0].(*ort.Tensor[float32])
	if !ok {
		return nil, fmt.Errorf("unexpected onnx output type %T", outputs[0])
	}
	defer outputTensor.Destroy()

	hiddenStates := outputTensor.GetData()
	outputShape := outputTensor.GetShape()
	if len(outputShape) != 3 {
		return nil, fmt.Errorf("unexpected onnx output shape %v", outputShape)
	}
	dimensions := int(outputShape[2])

	return meanPoolAndNormalize(
		hiddenStates,
		attentionMask,
		batchSize,
		sequenceLength,
		dimensions,
	), nil
}

// meanPoolAndNormalize mirrors sentence-transformers pooling: mean over the
// attended tokens, then L2 normalization.
func meanPoolAndNormalize(
	hiddenStates []float32,
	attentionMask []int64,
	batchSize int,
	sequenceLength int,
	dimensions int,
) [][]float32 {
	vectors := make([][]float32, batchSize)
	for row := 0; row < batchSize; row++ {
		vector := make([]float32, dimensions)
		attendedCount := 0
		for column := 0; column < sequenceLength; column++ {
			if attentionMask[row*sequenceLength+column] == 0 {
				continue
			}
			attendedCount++
			base := (row*sequenceLength + column) * dimensions
			for dimension := 0; dimension < dimensions; dimension++ {
				vector[dimension] += hiddenStates[base+dimension]
			}
		}
		if attendedCount > 0 {
			var sumOfSquares float64
			for dimension := range vector {
				vector[dimension] /= float32(attendedCount)
				sumOfSquares += float64(vector[dimension]) * float64(vector[dimension])
			}
			if norm := float32(math.Sqrt(sumOfSquares)); norm > 0 {
				for dimension := range vector {
					vector[dimension] /= norm
				}
			}
		}
		vectors[row] = vector
	}
	return vectors
}

func (embeddingSession *EmbeddingSession) Close(ctx context.Context) error {
	embeddingSession.mutex.Lock()
	if embeddingSession.idleTimer != nil {
		embeddingSession.idleTimer.Stop()
	}
	embeddingSession.mutex.Unlock()
	embeddingSession.unloadSession()
	return nil
}
