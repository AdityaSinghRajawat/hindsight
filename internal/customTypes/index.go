package customtypes

import (
	"fmt"
	"path/filepath"

	"github.com/go-playground/validator/v10"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/models"
)

type IndexAddFolderParams struct {
	Path string `json:"path" validate:"required"`
}

func (params *IndexAddFolderParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}

	if !filepath.IsAbs(params.Path) {
		return fmt.Errorf("validation failed: %s", config.GetMessageFolderPathNotAbsolute())
	}

	return nil
}

func (params *IndexAddFolderParams) ToFolderModel() (models.Folder, error) {
	if err := params.Validate(); err != nil {
		return models.Folder{}, err
	}

	return models.NewFolder(params.Path), nil
}

type AddFolderResult struct {
	FolderID   int64 `json:"folderId"`
	Discovered int   `json:"discovered"`
}

type IndexRemoveFolderParams struct {
	Path string `json:"path" validate:"required"`
}

func (params *IndexRemoveFolderParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}
	return nil
}

type RemoveFolderResult struct {
	RemovedFiles int64 `json:"removedFiles"`
}

type IndexListFoldersParams struct{}

func (params *IndexListFoldersParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}
	return nil
}

type FolderList struct {
	Folders []FolderStatus `json:"folders"`
}

type IndexRescanParams struct {
	Path string `json:"path"`
}

func (params *IndexRescanParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}
	return nil
}

type RescanResult struct {
	Enqueued int `json:"enqueued"`
}
