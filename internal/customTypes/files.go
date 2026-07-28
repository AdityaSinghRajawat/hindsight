package customtypes

import (
	"fmt"
	"path/filepath"

	"github.com/go-playground/validator/v10"

	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/utils"
)

type File struct {
	ID            int64             `json:"id"`
	FolderID      int64             `json:"folderId"`
	Path          string            `json:"path"`
	Filename      string            `json:"filename"`
	MimeType      string            `json:"mimeType"`
	SizeBytes     int64             `json:"sizeBytes"`
	Status        models.FileStatus `json:"status"`
	Error         *string           `json:"error"`
	Extractor     *string           `json:"extractor"`
	TextLen       int64             `json:"textLen"`
	ThumbnailPath *string           `json:"thumbnailPath"`
	ModifiedAt    int64             `json:"modifiedAt"`
	IndexedAt     *int64            `json:"indexedAt"`
}

// ToFileResponse maps a stored file to its transport shape: derived filename,
// millisecond timestamps, and the extraction fields the UI surfaces.
func ToFileResponse(file models.File) File {
	return File{
		ID:            file.ID,
		FolderID:      file.FolderID,
		Path:          file.Path,
		Filename:      filepath.Base(file.Path),
		MimeType:      file.MimeType,
		SizeBytes:     file.SizeBytes,
		Status:        file.Status,
		Error:         file.ExtractionError,
		Extractor:     file.Extractor,
		TextLen:       file.TextLength,
		ThumbnailPath: file.ThumbnailPath,
		ModifiedAt:    file.FileSystemModifiedAt.UnixMilli(),
		IndexedAt:     utils.TimePointerToMillis(file.IndexedAt),
	}
}

type Chunk struct {
	Seq  int    `json:"seq"`
	Text string `json:"text"`
}

type FilesGetParams struct {
	FileID int64 `json:"fileId" validate:"gt=0"`
}

func (params *FilesGetParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}
	return nil
}

type FileDetail struct {
	File   File    `json:"file"`
	Chunks []Chunk `json:"chunks"`
}

// ToFileDetailResponse maps a file and its chunks into the files.get response.
func ToFileDetailResponse(file models.File, chunks []models.Chunk) FileDetail {
	chunkViews := make([]Chunk, len(chunks))
	for index, chunk := range chunks {
		chunkViews[index] = Chunk{Seq: chunk.Sequence, Text: chunk.Text}
	}
	return FileDetail{File: ToFileResponse(file), Chunks: chunkViews}
}

type FilesReindexParams struct {
	FileID int64 `json:"fileId" validate:"gt=0"`
}

func (params *FilesReindexParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}
	return nil
}

type FileReindexResult struct {
	Enqueued bool `json:"enqueued"`
}

type FilesListParams struct {
	FolderID *int64            `json:"folderId"`
	Status   models.FileStatus `json:"status"   validate:"omitempty,oneof=PENDING EXTRACTING INDEXED PARTIAL FAILED MISSING"`
	Limit    int               `json:"limit"    validate:"gte=0"`
	Cursor   string            `json:"cursor"`
}

func (params *FilesListParams) Validate() error {
	validate := validator.New()
	if err := validate.Struct(params); err != nil {
		return fmt.Errorf("validation failed: %w", err)
	}
	return nil
}

func (params FilesListParams) StatusFilter() *models.FileStatus {
	if params.Status == "" {
		return nil
	}
	return &params.Status
}

type FileList struct {
	Files      []File  `json:"files"`
	NextCursor *string `json:"nextCursor"`
}

// ToFileListResponse maps a page of files (and its next cursor) into the
// files.list response.
func ToFileListResponse(files []models.File, nextCursor *string) FileList {
	views := make([]File, len(files))
	for index, file := range files {
		views[index] = ToFileResponse(file)
	}
	return FileList{Files: views, NextCursor: nextCursor}
}
