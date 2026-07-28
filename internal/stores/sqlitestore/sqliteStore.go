package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/hindsight-app/hindsight/internal/config"
	"github.com/hindsight-app/hindsight/migrations"
)

func (sqliteStore *SqliteStore) Open(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Dir(sqliteStore.databasePath), 0700); err != nil {
		return fmt.Errorf("create database directory: %w", err)
	}
	busyTimeoutMillis := strconv.FormatInt(config.GetSqliteBusyTimeout().Milliseconds(), 10)
	// synchronous(NORMAL) is the recommended pairing with WAL: commits stop
	// fsync-ing individually (5k queue inserts drop from ~30s to ~1s) while
	// the database stays corruption-safe; the reconciliation scan re-heals
	// anything a power loss could drop.
	dataSourceName := "file:" + sqliteStore.databasePath +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(NORMAL)" +
		"&_pragma=foreign_keys(1)" +
		"&_pragma=busy_timeout(" + busyTimeoutMillis + ")"
	database, err := sql.Open("sqlite", dataSourceName)
	if err != nil {
		return fmt.Errorf("open sqlite database %s: %w", sqliteStore.databasePath, err)
	}
	if err := database.PingContext(ctx); err != nil {
		database.Close()
		return fmt.Errorf("ping sqlite database %s: %w", sqliteStore.databasePath, err)
	}
	sqliteStore.database = database
	return nil
}

func (sqliteStore *SqliteStore) Ping(ctx context.Context) error {
	if sqliteStore.database == nil {
		return fmt.Errorf("sqlite store is not open")
	}
	if err := sqliteStore.database.PingContext(ctx); err != nil {
		return fmt.Errorf("ping sqlite database: %w", err)
	}
	return nil
}

func (sqliteStore *SqliteStore) Database() *sql.DB {
	return sqliteStore.database
}

func (sqliteStore *SqliteStore) Close() error {
	if sqliteStore.database == nil {
		return nil
	}
	if err := sqliteStore.database.Close(); err != nil {
		return fmt.Errorf("close sqlite database: %w", err)
	}
	sqliteStore.database = nil
	return nil
}

type migrationScript struct {
	version int
	name    string
	script  string
}

func (sqliteStore *SqliteStore) Migrate(ctx context.Context) error {
	if _, err := sqliteStore.database.ExecContext(ctx,
		`CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			applied_at INTEGER NOT NULL
		)`); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}

	known, err := loadMigrationScripts()
	if err != nil {
		return err
	}
	applied, err := sqliteStore.appliedVersions(ctx)
	if err != nil {
		return err
	}

	maxKnown := 0
	if len(known) > 0 {
		maxKnown = known[len(known)-1].version
	}
	for version := range applied {
		if version > maxKnown {
			return fmt.Errorf(
				"database schema version %d is newer than this binary supports (%d); upgrade hindsight",
				version,
				maxKnown,
			)
		}
	}

	for _, migration := range known {
		if applied[migration.version] {
			continue
		}
		if err := sqliteStore.applyMigration(ctx, migration); err != nil {
			return err
		}
	}
	return nil
}

func loadMigrationScripts() ([]migrationScript, error) {
	entries, err := fs.Glob(migrations.FS, "*.up.sql")
	if err != nil {
		return nil, fmt.Errorf("list embedded migrations: %w", err)
	}
	scripts := make([]migrationScript, 0, len(entries))
	for _, entry := range entries {
		digits := entry[:4]
		version, err := strconv.Atoi(strings.TrimLeft(digits, "0"))
		if err != nil {
			return nil, fmt.Errorf("parse migration version from %s: %w", entry, err)
		}
		raw, err := migrations.FS.ReadFile(entry)
		if err != nil {
			return nil, fmt.Errorf("read embedded migration %s: %w", entry, err)
		}
		scripts = append(
			scripts,
			migrationScript{version: version, name: entry, script: string(raw)},
		)
	}
	sort.Slice(
		scripts,
		func(left, right int) bool { return scripts[left].version < scripts[right].version },
	)
	return scripts, nil
}

func (sqliteStore *SqliteStore) appliedVersions(ctx context.Context) (map[int]bool, error) {
	rows, err := sqliteStore.database.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("read applied migrations: %w", err)
	}
	defer rows.Close()
	applied := map[int]bool{}
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("scan applied migration version: %w", err)
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate applied migrations: %w", err)
	}
	return applied, nil
}

func (sqliteStore *SqliteStore) applyMigration(
	ctx context.Context,
	migration migrationScript,
) error {
	transaction, err := sqliteStore.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration transaction for %s: %w", migration.name, err)
	}
	defer transaction.Rollback()
	if _, err := transaction.ExecContext(ctx, migration.script); err != nil {
		return fmt.Errorf("apply migration %s: %w", migration.name, err)
	}
	if _, err := transaction.ExecContext(ctx,
		`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
		migration.version, time.Now().UnixMilli()); err != nil {
		return fmt.Errorf("record migration %s: %w", migration.name, err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit migration %s: %w", migration.name, err)
	}
	return nil
}
