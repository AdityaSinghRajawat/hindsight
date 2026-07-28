package models

import (
	"fmt"
	"time"

	"github.com/go-playground/validator/v10"

	"github.com/hindsight-app/hindsight/internal/utils"
)

type QueueJobKind string

const (
	QueueJobKindExtract      QueueJobKind = "EXTRACT"
	QueueJobKindEmbed        QueueJobKind = "EMBED"
	QueueJobKindRemove       QueueJobKind = "REMOVE"
	QueueJobKindRescanFolder QueueJobKind = "RESCAN_FOLDER"
)

func (queueJobKind QueueJobKind) IsValid() bool {
	switch queueJobKind {
	case QueueJobKindExtract, QueueJobKindEmbed, QueueJobKindRemove, QueueJobKindRescanFolder:
		return true
	}
	return false
}

type QueueJobStatus string

const (
	QueueJobStatusReady   QueueJobStatus = "READY"
	QueueJobStatusClaimed QueueJobStatus = "CLAIMED"
	QueueJobStatusDone    QueueJobStatus = "DONE"
	QueueJobStatusFailed  QueueJobStatus = "FAILED"
)

func (queueJobStatus QueueJobStatus) IsValid() bool {
	switch queueJobStatus {
	case QueueJobStatusReady, QueueJobStatusClaimed, QueueJobStatusDone, QueueJobStatusFailed:
		return true
	}
	return false
}

type QueueJob struct {
	ID        int64          `validate:"gte=0"`
	Kind      QueueJobKind   `validate:"required,oneof=EXTRACT EMBED REMOVE RESCAN_FOLDER"`
	FilePath  string         `validate:"required"`
	FileID    *int64         `validate:"omitempty,gt=0"`
	Status    QueueJobStatus `validate:"required,oneof=READY CLAIMED DONE FAILED"`
	Attempts  int            `validate:"gte=0"`
	RunAfter  time.Time      `validate:"required"`
	ClaimedBy *string        `validate:"omitempty"`
	LastError *string        `validate:"omitempty"`
	CreatedAt time.Time      `validate:"required"`
	UpdatedAt time.Time      `validate:"required"`
	DeletedAt *time.Time     `validate:"omitempty"`
}

func NewQueueJob(kind QueueJobKind, filePath string, fileID *int64) QueueJob {
	now := utils.GetCurrTimeStamp()
	return QueueJob{
		Kind:      kind,
		FilePath:  filePath,
		FileID:    fileID,
		Status:    QueueJobStatusReady,
		RunAfter:  now,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

func (queueJob QueueJob) Validate() error {
	validate := validator.New()
	if err := validate.Struct(queueJob); err != nil {
		return fmt.Errorf("queue job validation failed: %w", err)
	}
	return nil
}

func (queueJob *QueueJob) UpdateTimestamp() {
	queueJob.UpdatedAt = utils.GetCurrTimeStamp()
}

func (queueJob QueueJob) IsReadyAt(now time.Time) bool {
	return queueJob.Status == QueueJobStatusReady && !queueJob.RunAfter.After(now)
}
