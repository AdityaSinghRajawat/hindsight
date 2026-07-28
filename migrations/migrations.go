// Package migrations embeds the SQL migration files so release binaries are
// self-contained. go:embed cannot reference parent directories, which is why
// the embedded filesystem lives beside the SQL rather than in sqliteStore
// (see DECISIONS.md #2).
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
