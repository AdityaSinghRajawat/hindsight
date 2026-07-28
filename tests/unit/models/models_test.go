package models

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/hindsight-app/hindsight/internal/models"
)

func TestFileStatusValidity(t *testing.T) {
	valid := []models.FileStatus{
		models.FileStatusPending, models.FileStatusExtracting, models.FileStatusIndexed,
		models.FileStatusPartial, models.FileStatusFailed, models.FileStatusMissing,
	}
	for _, status := range valid {
		require.True(t, status.IsValid(), string(status))
	}
	require.False(t, models.FileStatus("archived").IsValid())
}

func TestQueueJobEnumsValidity(t *testing.T) {
	require.True(t, models.QueueJobKindExtract.IsValid())
	require.True(t, models.QueueJobKindRescanFolder.IsValid())
	require.False(t, models.QueueJobKind("reticulate").IsValid())

	require.True(t, models.QueueJobStatusReady.IsValid())
	require.False(t, models.QueueJobStatus("paused").IsValid())
}

func TestFileTypeCategoryValidity(t *testing.T) {
	require.True(t, models.FileTypeCategoryImage.IsValid())
	require.True(t, models.FileTypeCategoryPDF.IsValid())
	require.True(t, models.FileTypeCategoryText.IsValid())
	require.True(t, models.FileTypeCategoryOther.IsValid())
	require.False(t, models.FileTypeCategory("spreadsheet").IsValid())
}

func TestFileIsSearchable(t *testing.T) {
	require.True(t, models.File{Status: models.FileStatusIndexed}.IsSearchable())
	require.True(t, models.File{Status: models.FileStatusPartial}.IsSearchable())
	require.False(t, models.File{Status: models.FileStatusPending}.IsSearchable())
	require.False(t, models.File{Status: models.FileStatusFailed}.IsSearchable())
}

func TestQueueJobIsReadyAt(t *testing.T) {
	gate := time.UnixMilli(1000).UTC()
	job := models.QueueJob{Status: models.QueueJobStatusReady, RunAfter: gate}
	require.True(t, job.IsReadyAt(gate))
	require.True(t, job.IsReadyAt(gate.Add(time.Second)))
	require.False(t, job.IsReadyAt(gate.Add(-time.Millisecond)))

	claimed := models.QueueJob{Status: models.QueueJobStatusClaimed, RunAfter: time.Time{}}
	require.False(t, claimed.IsReadyAt(gate))
}

func TestNewFile(t *testing.T) {
	modifiedAt := time.UnixMilli(1700).UTC()
	file := models.NewFile(7, "/corpus/report.pdf", "application/pdf", 2048, modifiedAt, models.FileStatusPending)
	require.Equal(t, int64(7), file.FolderID)
	require.Equal(t, "/corpus/report.pdf", file.Path)
	require.Equal(t, "application/pdf", file.MimeType)
	require.Equal(t, int64(2048), file.SizeBytes)
	require.True(t, file.FileSystemModifiedAt.Equal(modifiedAt))
	require.Equal(t, models.FileStatusPending, file.Status)
	// The auto-increment ID is left for the database to assign.
	require.Zero(t, file.ID)
	// The constructor stamps CreatedAt/UpdatedAt so the record is fully formed.
	require.False(t, file.CreatedAt.IsZero())
	require.Equal(t, file.CreatedAt, file.UpdatedAt)
	require.Equal(t, time.UTC, file.CreatedAt.Location())

	require.NoError(t, file.Validate())
}

func TestFileValidate(t *testing.T) {
	// Missing folder ID (gt=0) and path (required) must fail.
	require.Error(t, models.NewFile(0, "/x", "text/plain", 0, time.Time{}, models.FileStatusPending).Validate())
	require.Error(t, models.NewFile(1, "", "text/plain", 0, time.Time{}, models.FileStatusPending).Validate())
	// A well-formed record with an unknown status must fail the enum check.
	require.Error(t, models.NewFile(1, "/x", "text/plain", 0, time.Time{}, models.FileStatus("bogus")).Validate())
}

func TestNewFolder(t *testing.T) {
	folder := models.NewFolder("/corpus")
	require.Equal(t, "/corpus", folder.Path)
	require.True(t, folder.Enabled)
	require.Zero(t, folder.ID)
	require.False(t, folder.CreatedAt.IsZero())
	require.Equal(t, folder.CreatedAt, folder.UpdatedAt)
	require.NoError(t, folder.Validate())

	require.Error(t, models.NewFolder("").Validate())
}

func TestFolderIsWatchable(t *testing.T) {
	require.True(t, models.NewFolder("/corpus").IsWatchable())

	disabled := models.NewFolder("/corpus")
	disabled.Enabled = false
	require.False(t, disabled.IsWatchable())

	deletedAt := time.UnixMilli(1700).UTC()
	deleted := models.NewFolder("/corpus")
	deleted.DeletedAt = &deletedAt
	require.False(t, deleted.IsWatchable())
}

func TestNewQueueJob(t *testing.T) {
	fileID := int64(42)
	job := models.NewQueueJob(models.QueueJobKindEmbed, "/corpus/a.txt", &fileID)
	require.Equal(t, models.QueueJobKindEmbed, job.Kind)
	require.Equal(t, "/corpus/a.txt", job.FilePath)
	require.Equal(t, &fileID, job.FileID)
	require.Equal(t, models.QueueJobStatusReady, job.Status)
	// RunAfter defaults to "now" so a fresh job is immediately claimable.
	require.False(t, job.RunAfter.IsZero())
	require.True(t, job.IsReadyAt(job.RunAfter))
	require.False(t, job.CreatedAt.IsZero())
	require.Equal(t, job.CreatedAt, job.UpdatedAt)
	require.NoError(t, job.Validate())

	// Missing file path and unknown kind must both fail validation.
	require.Error(t, models.NewQueueJob(models.QueueJobKindEmbed, "", nil).Validate())
	require.Error(t, models.NewQueueJob(models.QueueJobKind("bogus"), "/x", nil).Validate())
}

func TestNewChunk(t *testing.T) {
	chunk := models.NewChunk("hello world", 0, 11)
	require.Equal(t, "hello world", chunk.Text)
	require.Equal(t, 0, chunk.CharStart)
	require.Equal(t, 11, chunk.CharEnd)
	require.False(t, chunk.CreatedAt.IsZero())
	require.Equal(t, chunk.CreatedAt, chunk.UpdatedAt)
	require.NoError(t, chunk.Validate())

	// CharEnd must be >= CharStart, and CharStart must be non-negative.
	require.Error(t, models.NewChunk("x", 10, 5).Validate())
	require.Error(t, models.NewChunk("x", -1, 5).Validate())
}

// TestUpdateTimestamp verifies every timestamped model bumps only UpdatedAt,
// leaves CreatedAt intact, and stamps in UTC.
func TestUpdateTimestamp(t *testing.T) {
	stale := time.UnixMilli(1000).UTC()

	file := models.NewFile(1, "/x", "text/plain", 0, stale, models.FileStatusPending)
	file.CreatedAt, file.UpdatedAt = stale, stale
	file.UpdateTimestamp()
	require.Equal(t, stale, file.CreatedAt, "CreatedAt must be untouched")
	require.True(t, file.UpdatedAt.After(stale), "UpdatedAt must advance")
	require.Equal(t, time.UTC, file.UpdatedAt.Location())

	folder := models.NewFolder("/x")
	folder.CreatedAt, folder.UpdatedAt = stale, stale
	folder.UpdateTimestamp()
	require.Equal(t, stale, folder.CreatedAt)
	require.True(t, folder.UpdatedAt.After(stale))

	chunk := models.NewChunk("t", 0, 1)
	chunk.CreatedAt, chunk.UpdatedAt = stale, stale
	chunk.UpdateTimestamp()
	require.Equal(t, stale, chunk.CreatedAt)
	require.True(t, chunk.UpdatedAt.After(stale))

	job := models.NewQueueJob(models.QueueJobKindExtract, "/x", nil)
	job.CreatedAt, job.UpdatedAt = stale, stale
	job.UpdateTimestamp()
	require.Equal(t, stale, job.CreatedAt)
	require.True(t, job.UpdatedAt.After(stale))
}
