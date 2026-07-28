package models

import (
	"fmt"
	"time"

	"github.com/go-playground/validator/v10"

	"github.com/hindsight-app/hindsight/internal/utils"
)

type Chunk struct {
	ID        int64      `validate:"gte=0"`
	FileID    int64      `validate:"gte=0"`
	Sequence  int        `validate:"gte=0"`
	Text      string     `validate:"-"`
	CharStart int        `validate:"gte=0"`
	CharEnd   int        `validate:"gtefield=CharStart"`
	Embedded  bool       `validate:"-"`
	CreatedAt time.Time  `validate:"required"`
	UpdatedAt time.Time  `validate:"required"`
	DeletedAt *time.Time `validate:"omitempty"`
}

// NewChunk covers the half-open range [charStart, charEnd) of its file's text.
func NewChunk(text string, charStart int, charEnd int) Chunk {
	now := utils.GetCurrTimeStamp()
	return Chunk{
		Text:      text,
		CharStart: charStart,
		CharEnd:   charEnd,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func (chunk Chunk) Validate() error {
	validate := validator.New()
	if err := validate.Struct(chunk); err != nil {
		return fmt.Errorf("chunk validation failed: %w", err)
	}
	return nil
}

func (chunk *Chunk) UpdateTimestamp() {
	chunk.UpdatedAt = utils.GetCurrTimeStamp()
}
