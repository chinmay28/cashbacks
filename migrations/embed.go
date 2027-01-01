// Package migrations holds the numbered SQL files that build the schema. They
// are compiled into the binary and applied in order at startup.
//
// An applied migration is never edited. A schema change is a new file.
package migrations

import "embed"

// FS holds every NNNN_name.sql file in this directory.
//
//go:embed *.sql
var FS embed.FS
