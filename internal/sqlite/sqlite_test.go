package sqlite

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/chinmay28/cashbacks/internal/date"
)

func open(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Exec(`CREATE TABLE t (id TEXT PRIMARY KEY, n INTEGER, at TEXT, on_ TEXT) STRICT`); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestRoundTrip(t *testing.T) {
	db := open(t)
	at := time.Date(2027, 1, 10, 18, 4, 11, 0, time.FixedZone("x", -8*3600))
	day := date.New(2027, 1, 31)
	if err := db.Exec(`INSERT INTO t VALUES (?, ?, ?, ?)`, "a", Bool(true), Time(at), Date(day)); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO t VALUES (?, ?, ?, ?)`, "b", nil, Time(time.Time{}), Date(date.Date{})); err != nil {
		t.Fatal(err)
	}
	row, ok, err := One(db, `SELECT * FROM t WHERE id = ?`, "a")
	if err != nil || !ok {
		t.Fatalf("One: %v %v", ok, err)
	}
	if !row.Bool("n") || !row.Time("at").Equal(at) || row.Date("on_") != day {
		t.Errorf("row a = %v", row)
	}
	if row.Str("at") != "2027-01-11T02:04:11.000Z" {
		t.Errorf("instant stored as %q, want UTC", row.Str("at"))
	}
	row, _, _ = One(db, `SELECT * FROM t WHERE id = ?`, "b")
	if row.Bool("n") || !row.Time("at").IsZero() || !row.Date("on_").IsZero() {
		t.Errorf("row b = %v, want zero values for NULL", row)
	}
	if _, ok, _ := One(db, `SELECT * FROM t WHERE id = ?`, "none"); ok {
		t.Error("One found a row that is not there")
	}
}

func TestTransactionRollsBack(t *testing.T) {
	db := open(t)
	boom := errors.New("boom")
	err := db.Transaction(func(tx Storage) error {
		if err := tx.Exec(`INSERT INTO t (id) VALUES ('a')`); err != nil {
			return err
		}
		// A nested transaction joins the outer one.
		return tx.Transaction(func(inner Storage) error {
			if err := inner.Exec(`INSERT INTO t (id) VALUES ('b')`); err != nil {
				return err
			}
			return boom
		})
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	rows, _ := db.Query(`SELECT id FROM t`)
	if len(rows) != 0 {
		t.Errorf("rows after rollback = %v", rows)
	}
}

func TestForeignKeysAndBackup(t *testing.T) {
	db := open(t)
	db.Exec(`CREATE TABLE c (id TEXT PRIMARY KEY, t_id TEXT NOT NULL REFERENCES t (id)) STRICT`)
	if err := db.Exec(`INSERT INTO c VALUES ('x', 'missing')`); err == nil {
		t.Error("foreign key not enforced")
	}
	db.Exec(`INSERT INTO t (id) VALUES ('a')`)
	dst := filepath.Join(t.TempDir(), "copy.db")
	if err := db.BackupTo(dst); err != nil {
		t.Fatal(err)
	}
	cp, err := Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer cp.Close()
	rows, _ := cp.Query(`SELECT id FROM t`)
	if len(rows) != 1 {
		t.Errorf("backup holds %d rows, want 1", len(rows))
	}
}
