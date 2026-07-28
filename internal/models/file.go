package models

import (
	"fmt"
	"time"

	"github.com/go-playground/validator/v10"

	"github.com/hindsight-app/hindsight/internal/utils"
)

type FileStatus string

const (
	FileStatusPending    FileStatus = "PENDING"
	FileStatusExtracting FileStatus = "EXTRACTING"
	FileStatusIndexed    FileStatus = "INDEXED"
	FileStatusPartial    FileStatus = "PARTIAL"
	FileStatusFailed     FileStatus = "FAILED"
	FileStatusMissing    FileStatus = "MISSING"
)

func (fileStatus FileStatus) IsValid() bool {
	switch fileStatus {
	case FileStatusPending, FileStatusExtracting, FileStatusIndexed,
		FileStatusPartial, FileStatusFailed, FileStatusMissing:
		return true
	}
	return false
}

type FileTypeCategory string

const (
	FileTypeCategoryImage FileTypeCategory = "IMAGE"
	FileTypeCategoryPDF   FileTypeCategory = "PDF"
	FileTypeCategoryText  FileTypeCategory = "TEXT"
	FileTypeCategoryOther FileTypeCategory = "OTHER"
)

func (fileTypeCategory FileTypeCategory) IsValid() bool {
	switch fileTypeCategory {
	case FileTypeCategoryImage, FileTypeCategoryPDF, FileTypeCategoryText, FileTypeCategoryOther:
		return true
	}
	return false
}

type File struct {
	ID                   int64      `validate:"gte=0"`
	FolderID             int64      `validate:"required,gt=0"`
	Path                 string     `validate:"required"`
	ContentHash          *string    `validate:"omitempty"`
	SizeBytes            int64      `validate:"gte=0"`
	MimeType             string     `validate:"required"`
	FileSystemModifiedAt time.Time  `validate:"required"`
	Status               FileStatus `validate:"required,oneof=PENDING EXTRACTING INDEXED PARTIAL FAILED MISSING"`
	ExtractionError      *string    `validate:"omitempty"`
	Extractor            *string    `validate:"omitempty"`
	TextLength           int64      `validate:"gte=0"`
	ThumbnailPath        *string    `validate:"omitempty"`
	IndexedAt            *time.Time `validate:"omitempty"`
	CreatedAt            time.Time  `validate:"required"`
	UpdatedAt            time.Time  `validate:"required"`
	DeletedAt            *time.Time `validate:"omitempty"`
}

func NewFile(
	folderID int64,
	path string,
	mimeType string,
	sizeBytes int64,
	modifiedAt time.Time,
	status FileStatus,
) File {
	now := utils.GetCurrTimeStamp()
	return File{
		FolderID:             folderID,
		Path:                 path,
		MimeType:             mimeType,
		SizeBytes:            sizeBytes,
		FileSystemModifiedAt: modifiedAt,
		Status:               status,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
}

func (file File) Validate() error {
	validate := validator.New()
	if err := validate.Struct(file); err != nil {
		return fmt.Errorf("file validation failed: %w", err)
	}
	return nil
}

func (file *File) UpdateTimestamp() {
	file.UpdatedAt = utils.GetCurrTimeStamp()
}

func (file File) IsSearchable() bool {
	return file.Status == FileStatusIndexed || file.Status == FileStatusPartial
}
