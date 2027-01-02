package migrate

import (
	"testing"
	"testing/fstest"
	"time"

	"github.com/chinmay28/cashbacks/internal/sqlite"
	"github.com/chinmay28/cashbacks/migrations"
)

func mem(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestRunIsIdempotentAndOrdered(t *testing.T) {
	files := fstest.MapFS{
		"0002_b.sql": {Data: []byte(`INSERT INTO a VALUES (2);`)},
		"0001_a.sql": {Data: []byte(`CREATE TABLE a (n INTEGER) STRICT; INSERT INTO a VALUES (1);`)},
	}
	ms, err := Load(files)
	if err != nil {
		t.Fatal(err)
	}
	db := mem(t)
	for i := 0; i < 2; i++ {
		v, err := Run(db, ms, time.Now())
		if err != nil || v != 2 {
			t.Fatalf("run %d: version %d, err %v", i, v, err)
		}
	}
	rows, _ := db.Query(`SELECT n FROM a ORDER BY n`)
	if len(rows) != 2 {
		t.Errorf("a holds %d rows, want 2: each migration applied once", len(rows))
	}
}

func TestFailedMigrationLeavesNothing(t *testing.T) {
	ms := []Migration{
		{Version: 1, Name: "0001_ok", SQL: `CREATE TABLE a (n INTEGER) STRICT;`},
		{Version: 2, Name: "0002_bad", SQL: `CREATE TABLE b (n INTEGER) STRICT; INSERT INTO nope VALUES (1);`},
	}
	db := mem(t)
	v, err := Run(db, ms, time.Now())
	if err == nil || v != 1 {
		t.Fatalf("version %d, err %v; want 1 and an error", v, err)
	}
	rows, _ := db.Query(`SELECT name FROM sqlite_master WHERE name = 'b'`)
	if len(rows) != 0 {
		t.Error("the failed migration left its table behind")
	}
}

func TestLoadRefusesBadNames(t *testing.T) {
	for _, files := range []fstest.MapFS{
		{"init.sql": {}},
		{"0001_a.sql": {}, "1_b.sql": {}},
	} {
		if _, err := Load(files); err == nil {
			t.Errorf("Load(%v) succeeded", files)
		}
	}
}

// The real migrations must apply to an empty database.
func TestShippedMigrationsApply(t *testing.T) {
	ms, err := Load(migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	db := mem(t)
	v, err := Run(db, ms, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if v != len(ms) {
		t.Errorf("version %d after %d migrations", v, len(ms))
	}
	rows, _ := db.Query(`SELECT id FROM issuers`)
	if len(rows) != 10 {
		t.Errorf("%d issuers seeded, want 10", len(rows))
	}
}
