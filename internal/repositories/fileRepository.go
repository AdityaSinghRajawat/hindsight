package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/utils"
)

const fileColumns = `id, folder_id, path, content_hash, size_bytes, mime_type, fs_mtime,
	status, error, extractor, text_len, thumbnail_path, indexed_at,
	created_at, updated_at, deleted_at`

const folderColumns = `id, path, enabled, last_scanned_at, created_at, updated_at, deleted_at`

const chunkColumns = `id, file_id, seq, text, char_start, char_end, embedded,
	created_at, updated_at, deleted_at`

// FindByPath returns the live file at path, or nil when none exists.
func (fileRepository *FileRepository) FindByPath(
	ctx context.Context,
	path string,
) (*models.File, error) {
	row := fileRepository.database.QueryRowContext(ctx,
		`SELECT `+fileColumns+` FROM files WHERE path = ? AND deleted_at IS NULL`, path)
	file, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &file, nil
}

// FindByID returns the live file with the given id, or nil when none exists.
func (fileRepository *FileRepository) FindByID(
	ctx context.Context,
	fileID int64,
) (*models.File, error) {
	row := fileRepository.database.QueryRowContext(ctx,
		`SELECT `+fileColumns+` FROM files WHERE id = ? AND deleted_at IS NULL`, fileID)
	file, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &file, nil
}

func (fileRepository *FileRepository) FindByIDs(
	ctx context.Context,
	fileIDs []int64,
) (map[int64]models.File, error) {
	files := make(map[int64]models.File, len(fileIDs))
	if len(fileIDs) == 0 {
		return files, nil
	}
	query := `SELECT ` + fileColumns + ` FROM files WHERE deleted_at IS NULL AND id IN (` + placeholders(
		len(fileIDs),
	) + `)`
	rows, err := fileRepository.database.QueryContext(ctx, query, utils.Int64sToAny(fileIDs)...)
	if err != nil {
		return nil, fmt.Errorf("find files by ids: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		file, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		files[file.ID] = file
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate files by ids: %w", err)
	}
	return files, nil
}

// FindMissingByContentHash locates a live file marked missing with the same
// content hash, the re-link candidate for renamed/moved files.
func (fileRepository *FileRepository) FindMissingByContentHash(
	ctx context.Context,
	contentHash string,
) (*models.File, error) {
	row := fileRepository.database.QueryRowContext(ctx,
		`SELECT `+fileColumns+` FROM files
		  WHERE content_hash = ? AND status = ? AND deleted_at IS NULL
		  ORDER BY id LIMIT 1`, contentHash, string(models.FileStatusMissing))
	file, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &file, nil
}

// UpsertFile inserts a new row or revives/updates the row previously stored
// for the same path (see DECISIONS.md #10).
func (fileRepository *FileRepository) UpsertFile(
	ctx context.Context,
	executor sqlExecutor,
	file models.File,
) (models.File, error) {
	if executor == nil {
		executor = fileRepository.database
	}
	now := utils.CurrentTimestampMillis()
	row := executor.QueryRowContext(
		ctx,
		`INSERT INTO files (folder_id, path, content_hash, size_bytes, mime_type, fs_mtime,
		                    status, error, extractor, text_len, thumbnail_path, indexed_at,
		                    created_at, updated_at, deleted_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
		 ON CONFLICT(path) DO UPDATE SET
		    folder_id = excluded.folder_id,
		    content_hash = excluded.content_hash,
		    size_bytes = excluded.size_bytes,
		    mime_type = excluded.mime_type,
		    fs_mtime = excluded.fs_mtime,
		    status = excluded.status,
		    error = excluded.error,
		    extractor = excluded.extractor,
		    text_len = excluded.text_len,
		    thumbnail_path = excluded.thumbnail_path,
		    indexed_at = excluded.indexed_at,
		    updated_at = excluded.updated_at,
		    deleted_at = NULL
		 RETURNING `+fileColumns,
		file.FolderID,
		file.Path,
		file.ContentHash,
		file.SizeBytes,
		file.MimeType,
		file.FileSystemModifiedAt.UnixMilli(),
		string(file.Status),
		file.ExtractionError,
		file.Extractor,
		file.TextLength,
		file.ThumbnailPath,
		utils.TimePointerToMillisAny(file.IndexedAt),
		now,
		now,
	)
	saved, err := scanFile(row)
	if err != nil {
		return models.File{}, fmt.Errorf("upsert file %q: %w", file.Path, err)
	}
	return saved, nil
}

// updateFileFieldsByID applies a partial update to one live file row. It is
// the single place the "UPDATE files SET … , updated_at WHERE id AND live"
// pattern lives; typed methods below build the field map so callers keep a
// clear, type-safe surface. Columns are sorted for deterministic SQL.
func (fileRepository *FileRepository) updateFileFieldsByID(
	ctx context.Context,
	fileID int64,
	fields map[string]any,
) error {
	columns := make([]string, 0, len(fields))
	for column := range fields {
		columns = append(columns, column)
	}
	sort.Strings(columns)

	setClauses := make([]string, 0, len(columns)+1)
	arguments := make([]any, 0, len(columns)+2)
	for _, column := range columns {
		setClauses = append(setClauses, column+" = ?")
		arguments = append(arguments, fields[column])
	}
	setClauses = append(setClauses, "updated_at = ?")
	arguments = append(arguments, utils.CurrentTimestampMillis(), fileID)

	query := `UPDATE files SET ` + strings.Join(
		setClauses,
		", ",
	) + ` WHERE id = ? AND deleted_at IS NULL`
	if _, err := fileRepository.database.ExecContext(ctx, query, arguments...); err != nil {
		return fmt.Errorf("update file %d fields: %w", fileID, err)
	}
	return nil
}

func (fileRepository *FileRepository) UpdateStatus(
	ctx context.Context,
	fileID int64,
	status models.FileStatus,
	errorMessage *string,
) error {
	return fileRepository.updateFileFieldsByID(ctx, fileID, map[string]any{
		"status": string(status),
		"error":  errorMessage,
	})
}

func (fileRepository *FileRepository) UpdatePath(
	ctx context.Context,
	fileID int64,
	newPath string,
	folderID int64,
	fsMtime time.Time,
) error {
	return fileRepository.updateFileFieldsByID(ctx, fileID, map[string]any{
		"path":      newPath,
		"folder_id": folderID,
		"fs_mtime":  fsMtime.UnixMilli(),
		"status":    string(models.FileStatusIndexed),
	})
}

func (fileRepository *FileRepository) MarkMissingByPath(ctx context.Context, path string) error {
	result, err := fileRepository.database.ExecContext(ctx,
		`UPDATE files SET status = ?, updated_at = ? WHERE path = ? AND deleted_at IS NULL`,
		string(models.FileStatusMissing), utils.CurrentTimestampMillis(), path)
	if err != nil {
		return fmt.Errorf("mark file %q missing: %w", path, err)
	}
	// Marking an absent path missing is a no-op, not an error.
	if _, err := result.RowsAffected(); err != nil {
		return fmt.Errorf("mark file %q missing: %w", path, err)
	}
	return nil
}

// ReplaceChunks revives/updates rows per sequence and soft-deletes leftovers,
// respecting UNIQUE(file_id, seq) under the soft-delete regime.
func (fileRepository *FileRepository) ReplaceChunks(
	ctx context.Context,
	executor sqlExecutor,
	fileID int64,
	chunks []models.Chunk,
) ([]models.Chunk, error) {
	if executor == nil {
		executor = fileRepository.database
	}
	now := utils.CurrentTimestampMillis()
	saved := make([]models.Chunk, 0, len(chunks))
	for sequence, chunk := range chunks {
		row := executor.QueryRowContext(ctx,
			`INSERT INTO chunks (file_id, seq, text, char_start, char_end, embedded,
			                     created_at, updated_at, deleted_at)
			 VALUES (?, ?, ?, ?, ?, 0, ?, ?, NULL)
			 ON CONFLICT(file_id, seq) DO UPDATE SET
			    text = excluded.text,
			    char_start = excluded.char_start,
			    char_end = excluded.char_end,
			    embedded = 0,
			    updated_at = excluded.updated_at,
			    deleted_at = NULL
			 RETURNING `+chunkColumns,
			fileID, sequence, chunk.Text, chunk.CharStart, chunk.CharEnd, now, now)
		savedChunk, err := scanChunk(row)
		if err != nil {
			return nil, fmt.Errorf("replace chunk %d of file %d: %w", sequence, fileID, err)
		}
		saved = append(saved, savedChunk)
	}
	if _, err := executor.ExecContext(ctx,
		`UPDATE chunks SET deleted_at = ?, updated_at = ? WHERE file_id = ? AND seq >= ? AND deleted_at IS NULL`,
		now, now, fileID, len(chunks)); err != nil {
		return nil, fmt.Errorf("soft-delete stale chunks of file %d: %w", fileID, err)
	}
	return saved, nil
}

func (fileRepository *FileRepository) ChunksByFileID(
	ctx context.Context,
	fileID int64,
) ([]models.Chunk, error) {
	rows, err := fileRepository.database.QueryContext(
		ctx,
		`SELECT `+chunkColumns+` FROM chunks WHERE file_id = ? AND deleted_at IS NULL ORDER BY seq`,
		fileID,
	)
	if err != nil {
		return nil, fmt.Errorf("list chunks of file %d: %w", fileID, err)
	}
	defer rows.Close()
	var chunks []models.Chunk
	for rows.Next() {
		chunk, err := scanChunk(rows)
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, chunk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chunks of file %d: %w", fileID, err)
	}
	return chunks, nil
}

func (fileRepository *FileRepository) ChunkIDsByFileIDs(
	ctx context.Context,
	fileIDs []int64,
) ([]int64, error) {
	if len(fileIDs) == 0 {
		return nil, nil
	}
	query := `SELECT id FROM chunks WHERE deleted_at IS NULL AND file_id IN (` + placeholders(
		len(fileIDs),
	) + `)`
	rows, err := fileRepository.database.QueryContext(ctx, query, utils.Int64sToAny(fileIDs)...)
	if err != nil {
		return nil, fmt.Errorf("list chunk ids: %w", err)
	}
	defer rows.Close()
	var chunkIDs []int64
	for rows.Next() {
		var chunkID int64
		if err := rows.Scan(&chunkID); err != nil {
			return nil, fmt.Errorf("scan chunk id: %w", err)
		}
		chunkIDs = append(chunkIDs, chunkID)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chunk ids: %w", err)
	}
	return chunkIDs, nil
}

func (fileRepository *FileRepository) FindChunksByIDs(
	ctx context.Context,
	chunkIDs []int64,
) (map[int64]models.Chunk, error) {
	chunks := make(map[int64]models.Chunk, len(chunkIDs))
	if len(chunkIDs) == 0 {
		return chunks, nil
	}
	query := `SELECT ` + chunkColumns + ` FROM chunks WHERE deleted_at IS NULL AND id IN (` + placeholders(
		len(chunkIDs),
	) + `)`
	rows, err := fileRepository.database.QueryContext(ctx, query, utils.Int64sToAny(chunkIDs)...)
	if err != nil {
		return nil, fmt.Errorf("find chunks by ids: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		chunk, err := scanChunk(rows)
		if err != nil {
			return nil, err
		}
		chunks[chunk.ID] = chunk
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate chunks by ids: %w", err)
	}
	return chunks, nil
}

func (fileRepository *FileRepository) UnembeddedChunksByFileID(
	ctx context.Context,
	fileID int64,
) ([]models.Chunk, error) {
	rows, err := fileRepository.database.QueryContext(ctx,
		`SELECT `+chunkColumns+` FROM chunks
		  WHERE file_id = ? AND embedded = 0 AND deleted_at IS NULL ORDER BY seq`, fileID)
	if err != nil {
		return nil, fmt.Errorf("list unembedded chunks of file %d: %w", fileID, err)
	}
	defer rows.Close()
	var chunks []models.Chunk
	for rows.Next() {
		chunk, err := scanChunk(rows)
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, chunk)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate unembedded chunks of file %d: %w", fileID, err)
	}
	return chunks, nil
}

func (fileRepository *FileRepository) MarkChunksEmbedded(
	ctx context.Context,
	chunkIDs []int64,
) error {
	if len(chunkIDs) == 0 {
		return nil
	}
	query := `UPDATE chunks SET embedded = 1, updated_at = ? WHERE id IN (` + placeholders(
		len(chunkIDs),
	) + `)`
	arguments := append([]any{utils.CurrentTimestampMillis()}, utils.Int64sToAny(chunkIDs)...)
	if _, err := fileRepository.database.ExecContext(ctx, query, arguments...); err != nil {
		return fmt.Errorf("mark %d chunks embedded: %w", len(chunkIDs), err)
	}
	return nil
}

// FilesWithUnembeddedChunks feeds the embed-backfill sweep that runs once the
// embedding model becomes available.
func (fileRepository *FileRepository) FilesWithUnembeddedChunks(
	ctx context.Context,
) ([]models.File, error) {
	rows, err := fileRepository.database.QueryContext(ctx,
		`SELECT `+fileColumnsPrefixed("f")+` FROM files f
		  WHERE f.deleted_at IS NULL
		    AND EXISTS (SELECT 1 FROM chunks c
		                 WHERE c.file_id = f.id AND c.embedded = 0
		                   AND c.text <> '' AND c.deleted_at IS NULL)`)
	if err != nil {
		return nil, fmt.Errorf("list files with unembedded chunks: %w", err)
	}
	defer rows.Close()
	var files []models.File
	for rows.Next() {
		file, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate files with unembedded chunks: %w", err)
	}
	return files, nil
}

func (fileRepository *FileRepository) CountsByStatus(
	ctx context.Context,
) (map[models.FileStatus]int, error) {
	rows, err := fileRepository.database.QueryContext(ctx,
		`SELECT status, COUNT(*) FROM files WHERE deleted_at IS NULL GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("count files by status: %w", err)
	}
	defer rows.Close()
	counts := map[models.FileStatus]int{}
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("scan status count: %w", err)
		}
		counts[models.FileStatus(status)] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate status counts: %w", err)
	}
	return counts, nil
}

// ListFiles returns one keyset page of live files after the given cursor, plus
// the cursor for the next page (nil when the last page is reached). Decoding the
// incoming cursor and encoding the next one are owned here, not by callers.
func (fileRepository *FileRepository) ListFiles(
	ctx context.Context,
	folderID *int64,
	status *models.FileStatus,
	limit int,
	cursor string,
) ([]models.File, *string, error) {
	decoded, err := utils.DecodePaginationCursor(cursor)
	if err != nil {
		return nil, nil, fmt.Errorf(
			"%s: %w",
			config.GetMessageInvalidCursor(),
			config.ErrValidationFailed,
		)
	}

	query := `SELECT ` + fileColumns + ` FROM files WHERE deleted_at IS NULL AND id > ?`
	arguments := []any{decoded.LastID}
	if folderID != nil {
		query += ` AND folder_id = ?`
		arguments = append(arguments, *folderID)
	}
	if status != nil {
		query += ` AND status = ?`
		arguments = append(arguments, string(*status))
	}
	query += ` ORDER BY id LIMIT ?`
	arguments = append(arguments, limit)

	rows, err := fileRepository.database.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, nil, fmt.Errorf("list files: %w", err)
	}
	defer rows.Close()
	var files []models.File
	for rows.Next() {
		file, err := scanFile(rows)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate files: %w", err)
	}

	var nextCursor *string
	if limit > 0 && len(files) == limit {
		encoded := utils.NewPaginationCursor(files[len(files)-1].ID, 0).Encode()
		nextCursor = &encoded
	}
	return files, nextCursor, nil
}

func (fileRepository *FileRepository) ListLiveByFolder(
	ctx context.Context,
	folderID int64,
) ([]models.File, error) {
	rows, err := fileRepository.database.QueryContext(ctx,
		`SELECT `+fileColumns+` FROM files WHERE folder_id = ? AND deleted_at IS NULL`, folderID)
	if err != nil {
		return nil, fmt.Errorf("list files of folder %d: %w", folderID, err)
	}
	defer rows.Close()
	var files []models.File
	for rows.Next() {
		file, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate files of folder %d: %w", folderID, err)
	}
	return files, nil
}

func (fileRepository *FileRepository) SoftDeleteFilesByFolder(
	ctx context.Context,
	executor sqlExecutor,
	folderID int64,
) (int64, error) {
	if executor == nil {
		executor = fileRepository.database
	}
	now := utils.CurrentTimestampMillis()
	if _, err := executor.ExecContext(ctx,
		`UPDATE chunks SET deleted_at = ?, updated_at = ?
		  WHERE deleted_at IS NULL
		    AND file_id IN (SELECT id FROM files WHERE folder_id = ? AND deleted_at IS NULL)`,
		now, now, folderID); err != nil {
		return 0, fmt.Errorf("soft-delete chunks of folder %d: %w", folderID, err)
	}
	result, err := executor.ExecContext(
		ctx,
		`UPDATE files SET deleted_at = ?, updated_at = ? WHERE folder_id = ? AND deleted_at IS NULL`,
		now,
		now,
		folderID,
	)
	if err != nil {
		return 0, fmt.Errorf("soft-delete files of folder %d: %w", folderID, err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("soft-delete files of folder %d: %w", folderID, err)
	}
	return affected, nil
}

// SoftDeleteFileByPath soft-deletes the live file at path (and its chunks) and
// returns it, or nil when there was nothing to delete.
func (fileRepository *FileRepository) SoftDeleteFileByPath(
	ctx context.Context,
	executor sqlExecutor,
	path string,
) (*models.File, error) {
	if executor == nil {
		executor = fileRepository.database
	}
	now := utils.CurrentTimestampMillis()
	row := executor.QueryRowContext(ctx,
		`UPDATE files SET deleted_at = ?, updated_at = ? WHERE path = ? AND deleted_at IS NULL
		 RETURNING `+fileColumns, now, now, path)
	file, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("soft-delete file %q: %w", path, err)
	}
	if _, err := executor.ExecContext(ctx,
		`UPDATE chunks SET deleted_at = ?, updated_at = ? WHERE file_id = ? AND deleted_at IS NULL`,
		now, now, file.ID); err != nil {
		return nil, fmt.Errorf("soft-delete chunks of file %d: %w", file.ID, err)
	}
	return &file, nil
}

func (fileRepository *FileRepository) UpsertFolder(
	ctx context.Context,
	folder models.Folder,
) (models.Folder, error) {
	existing, err := fileRepository.FindFolderByPath(ctx, folder.Path)
	if err != nil {
		return models.Folder{}, err
	}
	if existing != nil {
		return models.Folder{}, fmt.Errorf("folder %q: %w", folder.Path, config.ErrAlreadyExists)
	}
	now := utils.CurrentTimestampMillis()
	row := fileRepository.database.QueryRowContext(ctx,
		`INSERT INTO folders (path, enabled, last_scanned_at, created_at, updated_at, deleted_at)
		 VALUES (?, ?, NULL, ?, ?, NULL)
		 ON CONFLICT(path) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at, deleted_at = NULL
		 RETURNING `+folderColumns, folder.Path, folder.Enabled, now, now)
	saved, err := scanFolder(row)
	if err != nil {
		return models.Folder{}, fmt.Errorf("upsert folder %q: %w", folder.Path, err)
	}
	return saved, nil
}

// FindFolderByPath returns the live folder at path, or nil when none exists.
func (fileRepository *FileRepository) FindFolderByPath(
	ctx context.Context,
	path string,
) (*models.Folder, error) {
	row := fileRepository.database.QueryRowContext(ctx,
		`SELECT `+folderColumns+` FROM folders WHERE path = ? AND deleted_at IS NULL`, path)
	folder, err := scanFolder(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &folder, nil
}

func (fileRepository *FileRepository) ListFolders(ctx context.Context) ([]models.Folder, error) {
	rows, err := fileRepository.database.QueryContext(ctx,
		`SELECT `+folderColumns+` FROM folders WHERE deleted_at IS NULL ORDER BY path`)
	if err != nil {
		return nil, fmt.Errorf("list folders: %w", err)
	}
	defer rows.Close()
	var folders []models.Folder
	for rows.Next() {
		folder, err := scanFolder(rows)
		if err != nil {
			return nil, err
		}
		folders = append(folders, folder)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate folders: %w", err)
	}
	return folders, nil
}

func (fileRepository *FileRepository) CountFilesPerFolder(
	ctx context.Context,
) (map[int64]int, error) {
	rows, err := fileRepository.database.QueryContext(ctx,
		`SELECT folder_id, COUNT(*) FROM files WHERE deleted_at IS NULL GROUP BY folder_id`)
	if err != nil {
		return nil, fmt.Errorf("count files per folder: %w", err)
	}
	defer rows.Close()
	counts := map[int64]int{}
	for rows.Next() {
		var folderID int64
		var count int
		if err := rows.Scan(&folderID, &count); err != nil {
			return nil, fmt.Errorf("scan folder file count: %w", err)
		}
		counts[folderID] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate folder file counts: %w", err)
	}
	return counts, nil
}

func (fileRepository *FileRepository) SoftDeleteFolder(
	ctx context.Context,
	executor sqlExecutor,
	folderID int64,
) error {
	if executor == nil {
		executor = fileRepository.database
	}
	now := utils.CurrentTimestampMillis()
	if _, err := executor.ExecContext(ctx,
		`UPDATE folders SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		now, now, folderID); err != nil {
		return fmt.Errorf("soft-delete folder %d: %w", folderID, err)
	}
	return nil
}

func (fileRepository *FileRepository) UpdateFolderLastScannedAt(
	ctx context.Context,
	folderID int64,
	scannedAt time.Time,
) error {
	if _, err := fileRepository.database.ExecContext(ctx,
		`UPDATE folders SET last_scanned_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		scannedAt.UnixMilli(), utils.CurrentTimestampMillis(), folderID); err != nil {
		return fmt.Errorf("update folder %d last scanned: %w", folderID, err)
	}
	return nil
}

func scanFile(scanner rowScanner) (models.File, error) {
	var file models.File
	var contentHash, extractionError, extractor, thumbnailPath sql.NullString
	var indexedAt, deletedAt sql.NullInt64
	var fsMtime, createdAt, updatedAt int64
	var status string
	err := scanner.Scan(&file.ID, &file.FolderID, &file.Path, &contentHash, &file.SizeBytes,
		&file.MimeType, &fsMtime, &status, &extractionError, &extractor, &file.TextLength,
		&thumbnailPath, &indexedAt, &createdAt, &updatedAt, &deletedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.File{}, err
		}
		return models.File{}, fmt.Errorf("scan file row: %w", err)
	}
	file.ContentHash = utils.NullStringToPointer(contentHash)
	file.ExtractionError = utils.NullStringToPointer(extractionError)
	file.Extractor = utils.NullStringToPointer(extractor)
	file.ThumbnailPath = utils.NullStringToPointer(thumbnailPath)
	file.FileSystemModifiedAt = time.UnixMilli(fsMtime).UTC()
	file.Status = models.FileStatus(status)
	file.IndexedAt = utils.NullInt64ToTime(indexedAt)
	file.CreatedAt = time.UnixMilli(createdAt).UTC()
	file.UpdatedAt = time.UnixMilli(updatedAt).UTC()
	file.DeletedAt = utils.NullInt64ToTime(deletedAt)
	return file, nil
}

func scanFolder(scanner rowScanner) (models.Folder, error) {
	var folder models.Folder
	var enabled int
	var lastScannedAt, deletedAt sql.NullInt64
	var createdAt, updatedAt int64
	err := scanner.Scan(
		&folder.ID,
		&folder.Path,
		&enabled,
		&lastScannedAt,
		&createdAt,
		&updatedAt,
		&deletedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.Folder{}, err
		}
		return models.Folder{}, fmt.Errorf("scan folder row: %w", err)
	}
	folder.Enabled = enabled != 0
	folder.LastScannedAt = utils.NullInt64ToTime(lastScannedAt)
	folder.CreatedAt = time.UnixMilli(createdAt).UTC()
	folder.UpdatedAt = time.UnixMilli(updatedAt).UTC()
	folder.DeletedAt = utils.NullInt64ToTime(deletedAt)
	return folder, nil
}

func scanChunk(scanner rowScanner) (models.Chunk, error) {
	var chunk models.Chunk
	var embedded int
	var deletedAt sql.NullInt64
	var createdAt, updatedAt int64
	err := scanner.Scan(&chunk.ID, &chunk.FileID, &chunk.Sequence, &chunk.Text,
		&chunk.CharStart, &chunk.CharEnd, &embedded, &createdAt, &updatedAt, &deletedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.Chunk{}, err
		}
		return models.Chunk{}, fmt.Errorf("scan chunk row: %w", err)
	}
	chunk.Embedded = embedded != 0
	chunk.CreatedAt = time.UnixMilli(createdAt).UTC()
	chunk.UpdatedAt = time.UnixMilli(updatedAt).UTC()
	chunk.DeletedAt = utils.NullInt64ToTime(deletedAt)
	return chunk, nil
}

// fileColumnsPrefixed qualifies the shared column list for joined queries.
func fileColumnsPrefixed(alias string) string {
	columns := strings.Split(fileColumns, ",")
	for index, column := range columns {
		columns[index] = alias + "." + strings.TrimSpace(column)
	}
	return strings.Join(columns, ", ")
}

func placeholders(count int) string {
	if count <= 0 {
		return ""
	}
	result := make([]byte, 0, count*2-1)
	for index := 0; index < count; index++ {
		if index > 0 {
			result = append(result, ',')
		}
		result = append(result, '?')
	}
	return string(result)
}
