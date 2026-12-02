// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nodb

package store

import (
	"path/filepath"
	"testing"
)

func TestSQLCRUD(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "pkg", DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Mudlet's db: generates SQLite-only SQL (AUTOINCREMENT, ON CONFLICT REPLACE, sqlite_master).
	if _, err := db.Exec(`CREATE TABLE people (_row_id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE ON CONFLICT REPLACE, level INTEGER)`); err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		n string
		l int
	}{{"ann", 1}, {"bob", 2}, {"ann", 3}} {
		if _, err := db.Exec(`INSERT INTO people (name, level) VALUES (?, ?)`, p.n, p.l); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := db.Query(`SELECT name, level FROM people ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var n string
		var l int
		rows.Scan(&n, &l)
		got = append(got, n+string(rune('0'+l)))
	}
	rows.Close()
	if len(got) != 2 || got[0] != "ann3" || got[1] != "bob2" {
		t.Fatalf("rows %v", got)
	}
	if _, err := db.Exec(`UPDATE people SET level = 9 WHERE name = 'bob'`); err != nil {
		t.Fatal(err)
	}
	res, err := db.Exec(`DELETE FROM people WHERE name = 'ann'`)
	if n, _ := res.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("delete: %v %d", err, n)
	}
	var name string
	if err := mustRow(db, `SELECT name FROM sqlite_master WHERE type='table' AND name='people'`, &name); err != nil || name != "people" {
		t.Fatalf("sqlite_master: %q %v", name, err)
	}
	kv, err := KVOf(db) // KV lives in the same file
	if err != nil {
		t.Fatal(err)
	}
	if err := kv.Set("x", []byte("1")); err != nil {
		t.Fatal(err)
	}
}

func mustRow(db DB, q string, dst any) error {
	rows, err := db.Query(q)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		return rows.Err()
	}
	return rows.Scan(dst)
}
