package embeddings

import (
	"unicode"

	"github.com/hindsight-app/hindsight/internal/models"
)

// ChunkText splits text into overlapping ~token windows (whitespace words
// approximate tokens for snippet-length embedding purposes). Character
// offsets refer to the original text so snippets can be reconstructed.
func (textChunker *TextChunker) ChunkText(text string) []models.Chunk {
	words := splitWordsWithOffsets(text)
	if len(words) == 0 {
		return nil
	}
	step := textChunker.chunkTokenCount - textChunker.overlapTokenCount
	if step < 1 {
		step = 1
	}

	var chunks []models.Chunk
	for start := 0; start < len(words); start += step {
		end := min(start+textChunker.chunkTokenCount, len(words))
		charStart := words[start].start
		charEnd := words[end-1].end
		chunks = append(chunks, models.NewChunk(text[charStart:charEnd], charStart, charEnd))
		if end == len(words) {
			break
		}
	}
	return chunks
}

type wordSpan struct {
	start int
	end   int
}

func splitWordsWithOffsets(text string) []wordSpan {
	var words []wordSpan
	inWord := false
	wordStart := 0
	for index, character := range text {
		if unicode.IsSpace(character) {
			if inWord {
				words = append(words, wordSpan{start: wordStart, end: index})
				inWord = false
			}
			continue
		}
		if !inWord {
			wordStart = index
			inWord = true
		}
	}
	if inWord {
		words = append(words, wordSpan{start: wordStart, end: len(text)})
	}
	return words
}
