package vectorstore

import (
	chromem "github.com/philippgille/chromem-go"
)

type VectorStore struct {
	directory  string
	database   *chromem.DB
	collection *chromem.Collection
}

func NewVectorStore(directory string) *VectorStore {
	return &VectorStore{directory: directory}
}

// VectorDocument is the primitive unit stored per chunk; its ID mirrors the
// Bleve document ID ("chunk:<ChunkID>").
type VectorDocument struct {
	ChunkID   int64
	FileID    int64
	Embedding []float32
}

type VectorHit struct {
	ChunkID int64
	FileID  int64
	Score   float64
}
