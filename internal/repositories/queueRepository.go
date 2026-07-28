package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/utils"
)

const queueJobColumns = `id, kind, file_path, file_id, status, attempts, run_after,
	claimed_by, last_error, created_at, updated_at, deleted_at`

func (queueRepository *QueueRepository) Enqueue(ctx context.Context, executor sqlExecutor, job models.QueueJob) (models.QueueJob, error) {
	if executor == nil {
		executor = queueRepository.database
	}
	now := utils.CurrentTimestampMillis()
	row := executor.QueryRowContext(ctx,
		`INSERT INTO queue_jobs (kind, file_path, file_id, status, attempts, run_after,
		                         claimed_by, last_error, created_at, updated_at, deleted_at)
		 VALUES (?, ?, ?, ?, 0, ?, NULL, NULL, ?, ?, NULL)
		 RETURNING `+queueJobColumns,
		string(job.Kind), job.FilePath, job.FileID, string(models.QueueJobStatusReady),
		job.RunAfter.UnixMilli(), now, now)
	saved, err := scanQueueJob(row)
	if err != nil {
		return models.QueueJob{}, fmt.Errorf("enqueue %s job for %q: %w", job.Kind, job.FilePath, err)
	}
	return saved, nil
}

// ExistsPending reports whether a ready or claimed job of the same kind
// already targets the path — used by queue policy to keep enqueues idempotent.
func (queueRepository *QueueRepository) ExistsPending(ctx context.Context, kind models.QueueJobKind, filePath string) (bool, error) {
	var count int
	err := queueRepository.database.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM queue_jobs
		  WHERE kind = ? AND file_path = ? AND status IN (?, ?) AND deleted_at IS NULL`,
		string(kind), filePath, string(models.QueueJobStatusReady), string(models.QueueJobStatusClaimed)).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check pending %s job for %q: %w", kind, filePath, err)
	}
	return count > 0, nil
}

// ClaimNextReady atomically claims the oldest ready job whose backoff gate has
// passed; config.ErrRecordNotFound signals an empty queue.
func (queueRepository *QueueRepository) ClaimNextReady(ctx context.Context, workerID string) (models.QueueJob, error) {
	now := utils.CurrentTimestampMillis()
	row := queueRepository.database.QueryRowContext(ctx,
		`UPDATE queue_jobs SET status = ?, claimed_by = ?, updated_at = ?
		  WHERE id = (SELECT id FROM queue_jobs
		               WHERE status = ? AND run_after <= ? AND deleted_at IS NULL
		               ORDER BY id LIMIT 1)
		 RETURNING `+queueJobColumns,
		string(models.QueueJobStatusClaimed), workerID, now,
		string(models.QueueJobStatusReady), now)
	job, err := scanQueueJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return models.QueueJob{}, fmt.Errorf("claim next ready job: %w", config.ErrRecordNotFound)
	}
	if err != nil {
		return models.QueueJob{}, fmt.Errorf("claim next ready job: %w", err)
	}
	return job, nil
}

func (queueRepository *QueueRepository) MarkDone(ctx context.Context, executor sqlExecutor, jobID int64) error {
	if executor == nil {
		executor = queueRepository.database
	}
	if _, err := executor.ExecContext(ctx,
		`UPDATE queue_jobs SET status = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`,
		string(models.QueueJobStatusDone), utils.CurrentTimestampMillis(), jobID); err != nil {
		return fmt.Errorf("mark job %d done: %w", jobID, err)
	}
	return nil
}

// ScheduleRetry re-readies a claimed job with an incremented attempt count and
// a run_after backoff gate.
func (queueRepository *QueueRepository) ScheduleRetry(ctx context.Context, jobID int64, attempts int, runAfter time.Time, lastError string) error {
	if _, err := queueRepository.database.ExecContext(ctx,
		`UPDATE queue_jobs SET status = ?, attempts = ?, run_after = ?, claimed_by = NULL,
		        last_error = ?, updated_at = ?
		  WHERE id = ? AND deleted_at IS NULL`,
		string(models.QueueJobStatusReady), attempts, runAfter.UnixMilli(), lastError,
		utils.CurrentTimestampMillis(), jobID); err != nil {
		return fmt.Errorf("schedule retry of job %d: %w", jobID, err)
	}
	return nil
}

func (queueRepository *QueueRepository) MarkFailed(ctx context.Context, jobID int64, attempts int, lastError string) error {
	if _, err := queueRepository.database.ExecContext(ctx,
		`UPDATE queue_jobs SET status = ?, attempts = ?, last_error = ?, updated_at = ?
		  WHERE id = ? AND deleted_at IS NULL`,
		string(models.QueueJobStatusFailed), attempts, lastError, utils.CurrentTimestampMillis(), jobID); err != nil {
		return fmt.Errorf("mark job %d failed: %w", jobID, err)
	}
	return nil
}

// ReReadyClaimed returns crash-orphaned claimed jobs to the ready state; the
// daemon calls it once at queue startup.
func (queueRepository *QueueRepository) ReReadyClaimed(ctx context.Context) (int64, error) {
	result, err := queueRepository.database.ExecContext(ctx,
		`UPDATE queue_jobs SET status = ?, claimed_by = NULL, updated_at = ?
		  WHERE status = ? AND deleted_at IS NULL`,
		string(models.QueueJobStatusReady), utils.CurrentTimestampMillis(), string(models.QueueJobStatusClaimed))
	if err != nil {
		return 0, fmt.Errorf("re-ready claimed jobs: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("re-ready claimed jobs: %w", err)
	}
	return affected, nil
}

func (queueRepository *QueueRepository) CountByStatus(ctx context.Context) (map[models.QueueJobStatus]int, error) {
	rows, err := queueRepository.database.QueryContext(ctx,
		`SELECT status, COUNT(*) FROM queue_jobs WHERE deleted_at IS NULL GROUP BY status`)
	if err != nil {
		return nil, fmt.Errorf("count queue jobs by status: %w", err)
	}
	defer rows.Close()
	counts := map[models.QueueJobStatus]int{}
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			return nil, fmt.Errorf("scan queue status count: %w", err)
		}
		counts[models.QueueJobStatus(status)] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate queue status counts: %w", err)
	}
	return counts, nil
}

// PruneDone hard-deletes done jobs older than the cutoff — the single
// documented exception to the soft-delete rule (§7).
func (queueRepository *QueueRepository) PruneDone(ctx context.Context, olderThan time.Time) (int64, error) {
	result, err := queueRepository.database.ExecContext(ctx,
		`DELETE FROM queue_jobs WHERE status = ? AND updated_at < ?`,
		string(models.QueueJobStatusDone), olderThan.UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("prune done queue jobs: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("prune done queue jobs: %w", err)
	}
	return affected, nil
}

func scanQueueJob(scanner rowScanner) (models.QueueJob, error) {
	var job models.QueueJob
	var fileID sql.NullInt64
	var claimedBy, lastError sql.NullString
	var kind, status string
	var runAfter, createdAt, updatedAt int64
	var deletedAt sql.NullInt64
	err := scanner.Scan(&job.ID, &kind, &job.FilePath, &fileID, &status, &job.Attempts,
		&runAfter, &claimedBy, &lastError, &createdAt, &updatedAt, &deletedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.QueueJob{}, err
		}
		return models.QueueJob{}, fmt.Errorf("scan queue job row: %w", err)
	}
	job.Kind = models.QueueJobKind(kind)
	job.Status = models.QueueJobStatus(status)
	if fileID.Valid {
		value := fileID.Int64
		job.FileID = &value
	}
	job.ClaimedBy = utils.NullStringToPointer(claimedBy)
	job.LastError = utils.NullStringToPointer(lastError)
	job.RunAfter = time.UnixMilli(runAfter).UTC()
	job.CreatedAt = time.UnixMilli(createdAt).UTC()
	job.UpdatedAt = time.UnixMilli(updatedAt).UTC()
	job.DeletedAt = utils.NullInt64ToTime(deletedAt)
	return job, nil
}
