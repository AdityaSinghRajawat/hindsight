package embeddings

import "context"

func (onnxEmbedder *OnnxEmbedder) Ready() bool {
	return onnxEmbedder.session != nil && onnxEmbedder.session.Available()
}

func (onnxEmbedder *OnnxEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float32, error) {
	return onnxEmbedder.session.EmbedBatch(ctx, texts)
}
