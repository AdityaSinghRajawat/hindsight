package repositories

import (
	"context"
	"database/sql"
)

type FileRepository struct {
	database *sql.DB
}

func NewFileRepository(database *sql.DB) *FileRepository {
	return &FileRepository{database: database}
}

type QueueRepository struct {
	database *sql.DB
}

func NewQueueRepository(database *sql.DB) *QueueRepository {
	return &QueueRepository{database: database}
}

type SettingsRepository struct {
	database *sql.DB
}

func NewSettingsRepository(database *sql.DB) *SettingsRepository {
	return &SettingsRepository{database: database}
}

type TransactionManager struct {
	database *sql.DB
}

func NewTransactionManager(database *sql.DB) *TransactionManager {
	return &TransactionManager{database: database}
}

// sqlExecutor abstracts *sql.DB and *sql.Tx so each query is written once and
// runs either standalone or inside a repository-provided transaction.
type sqlExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// rowScanner is satisfied by both *sql.Row and *sql.Rows.
type rowScanner interface {
	Scan(destinations ...any) error
}
