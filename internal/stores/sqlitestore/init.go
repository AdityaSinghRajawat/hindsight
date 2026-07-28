package sqlitestore

import "database/sql"

type SqliteStore struct {
	databasePath string
	database     *sql.DB
}

func NewSqliteStore(databasePath string) *SqliteStore {
	return &SqliteStore{databasePath: databasePath}
}
