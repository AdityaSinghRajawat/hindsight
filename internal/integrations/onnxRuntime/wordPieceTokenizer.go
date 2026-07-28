package onnxruntime

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"unicode"
)

// wordPieceTokenizer implements the BERT uncased tokenization MiniLM was
// trained with: basic tokenization (lowercase, punctuation splitting) followed
// by greedy longest-match WordPiece against the published vocabulary.
type wordPieceTokenizer struct {
	vocabulary    map[string]int64
	clsID         int64
	sepID         int64
	unkID         int64
	maxWordLength int
}

func newWordPieceTokenizer(vocabularyPath string) (*wordPieceTokenizer, error) {
	file, err := os.Open(vocabularyPath)
	if err != nil {
		return nil, fmt.Errorf("open vocabulary %s: %w", vocabularyPath, err)
	}
	defer file.Close()

	vocabulary := make(map[string]int64, 32768)
	scanner := bufio.NewScanner(file)
	var index int64
	for scanner.Scan() {
		vocabulary[scanner.Text()] = index
		index++
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read vocabulary %s: %w", vocabularyPath, err)
	}

	tokenizer := &wordPieceTokenizer{vocabulary: vocabulary, maxWordLength: 100}
	var exists bool
	if tokenizer.clsID, exists = vocabulary["[CLS]"]; !exists {
		return nil, fmt.Errorf("vocabulary %s is missing [CLS]", vocabularyPath)
	}
	if tokenizer.sepID, exists = vocabulary["[SEP]"]; !exists {
		return nil, fmt.Errorf("vocabulary %s is missing [SEP]", vocabularyPath)
	}
	if tokenizer.unkID, exists = vocabulary["[UNK]"]; !exists {
		return nil, fmt.Errorf("vocabulary %s is missing [UNK]", vocabularyPath)
	}
	return tokenizer, nil
}

// tokenize returns [CLS] ... [SEP] token IDs, truncated to maxTokens.
func (tokenizer *wordPieceTokenizer) tokenize(text string, maxTokens int) []int64 {
	tokenIDs := []int64{tokenizer.clsID}
	for _, word := range basicTokenize(text) {
		for _, tokenID := range tokenizer.wordPiece(word) {
			if len(tokenIDs) >= maxTokens-1 {
				break
			}
			tokenIDs = append(tokenIDs, tokenID)
		}
		if len(tokenIDs) >= maxTokens-1 {
			break
		}
	}
	return append(tokenIDs, tokenizer.sepID)
}

func (tokenizer *wordPieceTokenizer) wordPiece(word string) []int64 {
	if len(word) > tokenizer.maxWordLength {
		return []int64{tokenizer.unkID}
	}
	runes := []rune(word)
	var pieces []int64
	start := 0
	for start < len(runes) {
		end := len(runes)
		var matchedID int64
		matched := false
		for end > start {
			candidate := string(runes[start:end])
			if start > 0 {
				candidate = "##" + candidate
			}
			if tokenID, exists := tokenizer.vocabulary[candidate]; exists {
				matchedID = tokenID
				matched = true
				break
			}
			end--
		}
		if !matched {
			return []int64{tokenizer.unkID}
		}
		pieces = append(pieces, matchedID)
		start = end
	}
	return pieces
}

// basicTokenize lowercases, strips accents and control characters, and splits
// on whitespace with punctuation as standalone tokens — the BERT "basic"
// tokenizer for uncased models.
func basicTokenize(text string) []string {
	var tokens []string
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	for _, character := range strings.ToLower(text) {
		switch {
		case unicode.IsSpace(character):
			flush()
		case unicode.IsControl(character) || unicode.Is(unicode.Mn, character):
			continue
		case unicode.IsPunct(character) || unicode.IsSymbol(character):
			flush()
			tokens = append(tokens, string(character))
		default:
			current.WriteRune(character)
		}
	}
	flush()
	return tokens
}
