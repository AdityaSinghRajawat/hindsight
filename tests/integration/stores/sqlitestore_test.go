package stores

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	sqlitestore "github.com/hindsight-app/hindsight/internal/stores/sqlitestore"
)

func openMigratedStore(t *testing.T) *sqlitestore.SqliteStore {
	t.Helper()
	store := sqlitestore.NewSqliteStore(filepath.Join(t.TempDir(), "sqlite.db"))
	ctx := context.Background()
	require.NoError(t, store.Open(ctx))
	t.Cleanup(func() { store.Close() })
	require.NoError(t, store.Migrate(ctx))
	return store
}

func TestOpenMigratePing(t *testing.T) {
	store := openMigratedStore(t)
	require.NoError(t, store.Ping(context.Background()))
}

func TestMigrateCreatesBaselineSchema(t *testing.T) {
	store := openMigratedStore(t)
	rows, err := store.Database().QueryContext(context.Background(),
		`SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
	require.NoError(t, err)
	defer rows.Close()

	tables := map[string]bool{}
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		tables[name] = true
	}
	require.NoError(t, rows.Err())
	for _, expected := range []string{
		"folders", "files", "chunks", "queue_jobs", "settings", "search_log", "schema_migrations",
	} {
		require.True(t, tables[expected], "missing table %s", expected)
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	store := openMigratedStore(t)
	require.NoError(t, store.Migrate(context.Background()))

	var count int
	require.NoError(t, store.Database().
		QueryRowContext(context.Background(), `SELECT COUNT(*) FROM schema_migrations`).
		Scan(&count))
	require.Equal(t, 1, count)
}

func TestMigrateFailsWhenDatabaseIsNewerThanBinary(t *testing.T) {
	store := openMigratedStore(t)
	ctx := context.Background()
	_, err := store.Database().ExecContext(ctx,
		`INSERT INTO schema_migrations (version, applied_at) VALUES (9999, 0)`)
	require.NoError(t, err)

	err = store.Migrate(ctx)
	require.Error(t, err)
	require.Contains(t, err.Error(), "newer than this binary")
}

func TestForeignKeysAndWALAreEnabled(t *testing.T) {
	store := openMigratedStore(t)
	ctx := context.Background()

	var foreignKeys int
	require.NoError(
		t,
		store.Database().QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&foreignKeys),
	)
	require.Equal(t, 1, foreignKeys)

	var journalMode string
	require.NoError(
		t,
		store.Database().QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journalMode),
	)
	require.Equal(t, "wal", journalMode)
}
