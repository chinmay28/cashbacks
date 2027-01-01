// Package sqlite is the contract between the domain packages and the
// database. It is four methods: Exec, Query, Transaction and Close. Domain
// packages write parameterised SQL against it, and nothing here parses or
// rewrites that SQL.
//
// The engine is modernc.org/sqlite, which is pure Go, so the server stays one
// static binary with no cgo.
package sqlite

import (
	"database/sql"
	"fmt"
	"net/url"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"

	_ "modernc.org/sqlite" // the database/sql driver
)

// Row is one result row, keyed by column name.
type Row map[string]any

// Str returns a TEXT column, or "" when it is NULL or absent.
func (r Row) Str(col string) string {
	s, _ := r[col].(string)
	return s
}

// Int returns an INTEGER column, or 0 when it is NULL or absent.
func (r Row) Int(col string) int64 {
	n, _ := r[col].(int64)
	return n
}

// Bool reads an INTEGER 0 or 1 column.
func (r Row) Bool(col string) bool { return r.Int(col) != 0 }

// Time reads an RFC 3339 column. NULL gives the zero time.
func (r Row) Time(col string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, r.Str(col))
	if err != nil {
		return time.Time{}
	}
	return t
}

// Date reads a YYYY-MM-DD column. NULL gives the zero Date.
func (r Row) Date(col string) date.Date {
	d, err := date.Parse(r.Str(col))
	if err != nil {
		return date.Date{}
	}
	return d
}

// timeLayout has a fixed width, so that instants compare as text in the
// order they happened.
const timeLayout = "2006-01-02T15:04:05.000Z"

// Time formats an instant for a column ending in _at: RFC 3339 in UTC, to
// the millisecond. The zero time is stored as NULL.
func Time(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC().Format(timeLayout)
}

// Date formats a date for a column ending in _on. The zero Date is stored as
// NULL.
func Date(d date.Date) any {
	if d.IsZero() {
		return nil
	}
	return d.String()
}

// Bool formats a flag as 0 or 1.
func Bool(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// Storage is what a domain package needs from the database.
type Storage interface {
	Exec(query string, args ...any) error
	Query(query string, args ...any) ([]Row, error)
	// Transaction runs fn atomically. An error from fn rolls everything
	// back. Inside fn, use tx and nothing else: the database has one
	// connection, so reaching for the outer Storage would wait for ever. A
	// nested call runs in the outer transaction.
	Transaction(fn func(tx Storage) error) error
	Close() error
}

// One returns the first row of a query and whether there was one.
func One(st Storage, query string, args ...any) (Row, bool, error) {
	rows, err := st.Query(query, args...)
	if err != nil || len(rows) == 0 {
		return nil, false, err
	}
	return rows[0], true, nil
}

// DB is a SQLite file, or a database in memory.
type DB struct {
	db *sql.DB
	// Path is the file, or ":memory:".
	Path string
}

// Open opens the database at path in WAL mode with foreign keys enforced.
// ":memory:" opens a database that lives as long as the DB does. One pooled
// connection keeps transactions coherent and makes every write serial.
func Open(path string) (*DB, error) {
	dsn := "file:" + url.PathEscape(path) +
		"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	if path == ":memory:" {
		dsn = "file::memory:?_pragma=foreign_keys(1)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %q: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("sqlite: open %q: %w", path, err)
	}
	return &DB{db: db, Path: path}, nil
}

func (d *DB) Exec(query string, args ...any) error {
	_, err := d.db.Exec(query, args...)
	return err
}

func (d *DB) Query(query string, args ...any) ([]Row, error) {
	return queryRows(d.db, query, args...)
}

func (d *DB) Transaction(fn func(tx Storage) error) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(&txStorage{tx: tx}); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (d *DB) Close() error { return d.db.Close() }

// BackupTo writes a consistent copy of the database to path, replacing any
// file there. Restoring is copying that file back.
func (d *DB) BackupTo(path string) error {
	return d.Exec("VACUUM INTO ?", path)
}

type txStorage struct{ tx *sql.Tx }

func (t *txStorage) Exec(query string, args ...any) error {
	_, err := t.tx.Exec(query, args...)
	return err
}

func (t *txStorage) Query(query string, args ...any) ([]Row, error) {
	return queryRows(t.tx, query, args...)
}

func (t *txStorage) Transaction(fn func(tx Storage) error) error { return fn(t) }
func (t *txStorage) Close() error                                { return nil }

type queryer interface {
	Query(query string, args ...any) (*sql.Rows, error)
}

func queryRows(q queryer, query string, args ...any) ([]Row, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []Row
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(Row, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				vals[i] = string(b)
			}
			row[c] = vals[i]
		}
		out = append(out, row)
	}
	return out, rows.Err()
}
