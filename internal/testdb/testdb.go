// Package testdb gives tests a migrated database in memory.
package testdb

import (
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/migrate"
	"github.com/chinmay28/cashbacks/internal/sqlite"
	"github.com/chinmay28/cashbacks/migrations"
)

// New returns an empty database with every migration applied. It is closed
// when the test ends.
func New(t testing.TB) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ms, err := migrate.Load(migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Run(db, ms, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	return db
}
