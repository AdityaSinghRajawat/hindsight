package repositories

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/hindsight-app/hindsight/internal/utils"
)

// Get returns the setting's value, or an empty string when the key is unset.
func (settingsRepository *SettingsRepository) Get(ctx context.Context, key string) (string, error) {
	var value string
	err := settingsRepository.database.QueryRowContext(ctx,
		`SELECT value FROM settings WHERE key = ? AND deleted_at IS NULL`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read setting %q: %w", key, err)
	}
	return value, nil
}

func (settingsRepository *SettingsRepository) Set(
	ctx context.Context,
	key string,
	value string,
) error {
	now := utils.CurrentTimestampMillis()
	if _, err := settingsRepository.database.ExecContext(ctx,
		`INSERT INTO settings (key, value, created_at, updated_at, deleted_at)
		 VALUES (?, ?, ?, ?, NULL)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at, deleted_at = NULL`,
		key, value, now, now); err != nil {
		return fmt.Errorf("write setting %q: %w", key, err)
	}
	return nil
}

func (settingsRepository *SettingsRepository) InsertSearchLog(
	ctx context.Context,
	query string,
	resultCount int,
	durationMillis int64,
) error {
	now := utils.CurrentTimestampMillis()
	if _, err := settingsRepository.database.ExecContext(ctx,
		`INSERT INTO search_log (query, result_count, duration_ms, created_at, updated_at, deleted_at)
		 VALUES (?, ?, ?, ?, ?, NULL)`,
		query, resultCount, durationMillis, now, now); err != nil {
		return fmt.Errorf("insert search log entry: %w", err)
	}
	return nil
}
