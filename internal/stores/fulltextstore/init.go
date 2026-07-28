package fulltextstore

import (
	bleve "github.com/blevesearch/bleve/v2"
)

type FullTextStore struct {
	indexPath string
	index     bleve.Index
}

func NewFullTextStore(indexPath string) *FullTextStore {
	return &FullTextStore{indexPath: indexPath}
}

// ChunkDocument is the primitive unit indexed for BM25 search; both the Bleve
// document ID and the chromem vector ID are "chunk:<ChunkID>".
type ChunkDocument struct {
	ChunkID    int64
	FileID     int64
	Text       string
	Filename   string
	Category   string
	Folder     string
	ModifiedAt int64
}

type SearchFilters struct {
	Categories   []string
	Folders      []string
	AfterMillis  *int64
	BeforeMillis *int64
}

type Hit struct {
	ChunkID          int64
	FileID           int64
	Score            float64
	ModifiedAt       int64
	TextFragmentHTML string
}
