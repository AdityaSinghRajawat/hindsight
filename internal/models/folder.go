package models

import (
	"fmt"
	"time"

	"github.com/go-playground/validator/v10"

	"github.com/hindsight-app/hindsight/internal/utils"
)

type Folder struct {
	ID            int64      `validate:"gte=0"`
	Path          string     `validate:"required"`
	Enabled       bool       `validate:"-"`
	LastScannedAt *time.Time `validate:"omitempty"`
	CreatedAt     time.Time  `validate:"required"`
	UpdatedAt     time.Time  `validate:"required"`
	DeletedAt     *time.Time `validate:"omitempty"`
}

func NewFolder(path string) Folder {
	now := utils.GetCurrTimeStamp()
	return Folder{
		Path:      path,
		Enabled:   true,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func (folder Folder) Validate() error {
	validate := validator.New()
	if err := validate.Struct(folder); err != nil {
		return fmt.Errorf("folder validation failed: %w", err)
	}
	return nil
}

func (folder *Folder) UpdateTimestamp() {
	folder.UpdatedAt = utils.GetCurrTimeStamp()
}

func (folder Folder) IsWatchable() bool {
	return folder.Enabled && folder.DeletedAt == nil
}
