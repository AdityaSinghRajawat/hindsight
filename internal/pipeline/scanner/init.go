package scanner

import (
	"context"

	"github.com/hindsight-app/hindsight/internal/models"
	"github.com/hindsight-app/hindsight/internal/repositories"
)

// Enqueuer is the queue capability the scanner consumes, defined here per the
// consuming-package interface rule.
type Enqueuer interface {
	Enqueue(ctx context.Context, kind models.QueueJobKind, filePath string, fileID *int64) (bool, error)
}

type ReconciliationScanner struct {
	fileRepository *repositories.FileRepository
	enqueuer       Enqueuer
}

func NewReconciliationScanner(fileRepository *repositories.FileRepository, enqueuer Enqueuer) *ReconciliationScanner {
	return &ReconciliationScanner{fileRepository: fileRepository, enqueuer: enqueuer}
}
