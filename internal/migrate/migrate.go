// Package migrate applies numbered SQL migrations to a database.
package migrate

import (
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/chinmay28/cashbacks/internal/sqlite"
)

// Migration is one numbered SQL file.
type Migration struct {
	Version int
	Name    string
	SQL     string
}

// Load reads every NNNN_name.sql file at the top of files, in version order.
// It refuses a file whose name does not start with a number, and two files
// with one number.
func Load(files fs.FS) ([]Migration, error) {
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return nil, err
	}
	var out []Migration
	seen := map[int]string{}
	for _, name := range names {
		num, _, ok := strings.Cut(name, "_")
		v, err := strconv.Atoi(num)
		if !ok || err != nil || v <= 0 {
			return nil, fmt.Errorf("migrate: %q is not named NNNN_name.sql", name)
		}
		if other, dup := seen[v]; dup {
			return nil, fmt.Errorf("migrate: %q and %q share version %d", other, name, v)
		}
		seen[v] = name
		body, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		out = append(out, Migration{Version: v, Name: strings.TrimSuffix(name, ".sql"), SQL: string(body)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

// Run applies every migration the database has not seen, in order, each in
// its own transaction, and returns the schema version afterwards. Running it
// again changes nothing. A migration that fails leaves the database at the
// version before it.
func Run(st sqlite.Storage, migrations []Migration, now time.Time) (int, error) {
	err := st.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT NOT NULL,
		applied_at TEXT NOT NULL
	) STRICT`)
	if err != nil {
		return 0, err
	}
	row, _, err := sqlite.One(st, `SELECT COALESCE(MAX(version), 0) AS v FROM schema_migrations`)
	if err != nil {
		return 0, err
	}
	current := int(row.Int("v"))
	for _, m := range migrations {
		if m.Version <= current {
			continue
		}
		err := st.Transaction(func(tx sqlite.Storage) error {
			if err := tx.Exec(m.SQL); err != nil {
				return err
			}
			return tx.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
				m.Version, m.Name, sqlite.Time(now))
		})
		if err != nil {
			return current, fmt.Errorf("migrate: %s: %w", m.Name, err)
		}
		current = m.Version
	}
	return current, nil
}
