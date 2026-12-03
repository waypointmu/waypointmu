// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nodb

package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func openTest(t *testing.T, path string, o ConnOptions) *Conn {
	t.Helper()
	c, err := OpenConn(path, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func run(t *testing.T, c *Conn, q string) *Cursor {
	t.Helper()
	k, err := c.Run(q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return k
}

func rows(t *testing.T, k *Cursor) [][]any {
	t.Helper()
	var out [][]any
	for {
		ok, err := k.Next()
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			return out
		}
		out = append(out, k.Row())
	}
}

func TestConnStatements(t *testing.T) {
	c := openTest(t, filepath.Join(t.TempDir(), "a.db"), ConnOptions{})
	if k := run(t, c, `CREATE TABLE t (id INTEGER PRIMARY KEY, name varchar(10), n REAL, b BLOB, at DATETIME)`); k != nil {
		t.Fatal("CREATE gave a cursor")
	}
	run(t, c, `INSERT INTO t (name, n, b, at) VALUES ('ann', 1.5, x'00ff', '2024-01-02 03:04:05'), ('bob', NULL, NULL, NULL)`)
	if n, _ := c.Changes(); n != 2 {
		t.Fatalf("changes %d", n)
	}
	if id, _ := c.LastInsertID(); id != 2 {
		t.Fatalf("last id %d", id)
	}
	run(t, c, `CREATE TABLE u (x)`) // leaves changes() as it was, as SQLite does
	if n, _ := c.Changes(); n != 2 {
		t.Fatalf("changes after CREATE %d", n)
	}
	k := run(t, c, `SELECT id, name, n, b, at, 1+1 AS two FROM t ORDER BY id`)
	if got := strings.Join(k.Columns(), ","); got != "id,name,n,b,at,two" {
		t.Fatal(got)
	}
	decl, err := k.DeclTypes()
	if err != nil || strings.Join(decl, ",") != "INTEGER,varchar(10),REAL,BLOB,DATETIME," {
		t.Fatalf("decl %q %v", decl, err)
	}
	got := rows(t, k)
	if len(got) != 2 || got[0][1] != "ann" || got[0][2] != 1.5 || string(got[0][3].([]byte)) != "\x00\xff" ||
		got[0][4] != "2024-01-02 03:04:05" || got[0][5] != int64(2) || got[1][2] != nil {
		t.Fatalf("%#v", got)
	}
	if !k.Ended() {
		t.Fatal("cursor not finished at its end")
	}
	// an empty result is still a cursor
	k = run(t, c, `SELECT * FROM t WHERE 0`)
	if k == nil || len(rows(t, k)) != 0 {
		t.Fatal("empty SELECT")
	}
}

func TestConnFirstStatementOnly(t *testing.T) {
	c := openTest(t, Memory, ConnOptions{})
	run(t, c, `CREATE TABLE t (s); INSERT INTO t VALUES ('not run')`)
	if got := rows(t, run(t, c, `SELECT count(*) FROM t`)); got[0][0] != int64(0) {
		t.Fatalf("the second statement ran: %v", got)
	}
	// a ';' inside a string, a comment or a trigger body is not the end
	run(t, c, `INSERT INTO t VALUES ('a;b') -- x;y
	; garbage that is never parsed`)
	run(t, c, `CREATE TRIGGER tr AFTER INSERT ON t BEGIN UPDATE t SET s = s || '!'; END; SELECT 1`)
	if got := FirstStatement("SELECT 1;  \n"); got != "SELECT 1;  \n" {
		t.Fatal(got)
	}
	if got := FirstStatement("SELECT ';'; SELECT 2"); got != "SELECT ';';" {
		t.Fatal(got)
	}
}

func TestConnErrorsAreSQLitesMessage(t *testing.T) {
	c := openTest(t, Memory, ConnOptions{})
	_, err := c.Run(`SELECT * FROM nosuch`)
	var e *Error
	if !errors.As(err, &e) || e.Msg != "no such table: nosuch" {
		t.Fatalf("%#v", err)
	}
	run(t, c, `CREATE TABLE t (name UNIQUE)`)
	run(t, c, `INSERT INTO t VALUES ('a')`)
	if _, err := c.Run(`INSERT INTO t VALUES ('a')`); err == nil || err.Error() != "UNIQUE constraint failed: t.name" {
		t.Fatalf("%v", err)
	}
	if err := c.Exec(`COMMIT`); err == nil || err.Error() != "cannot commit - no transaction is active" {
		t.Fatalf("%v", err)
	}
}

func TestConnTransactionsAndCursors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "x.db")
	c := openTest(t, path, ConnOptions{ResetCursors: true})
	run(t, c, `CREATE TABLE t (n)`)
	if err := c.Exec(`BEGIN`); err != nil {
		t.Fatal(err)
	}
	run(t, c, `INSERT INTO t VALUES (1)`)
	run(t, c, `INSERT INTO t VALUES (2)`)
	// two cursors at once on one connection
	k1 := run(t, c, `SELECT n FROM t ORDER BY n`)
	k2 := run(t, c, `SELECT n FROM t ORDER BY n DESC`)
	k1.Next()
	k2.Next()
	if k1.Row()[0] != int64(1) || k2.Row()[0] != int64(2) {
		t.Fatal(k1.Row(), k2.Row())
	}
	k1.Close()
	k2.Close()
	if err := c.Exec(`ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	if got := rows(t, run(t, c, `SELECT count(*) FROM t`)); got[0][0] != int64(0) {
		t.Fatal("rollback kept rows")
	}

	// a second connection reading holds the lock a COMMIT needs: with no busy timeout the commit
	// fails at once; a cursor that has not fetched yet holds nothing (ResetCursors)
	r := openTest(t, path, ConnOptions{ResetCursors: true})
	k := run(t, r, `SELECT n FROM t`)
	c.Exec(`BEGIN`)
	run(t, c, `INSERT INTO t VALUES (3)`)
	if err := c.Exec(`COMMIT`); err != nil {
		t.Fatalf("an unfetched cursor blocked the commit: %v", err)
	}
	run(t, c, `INSERT INTO t VALUES (4)`) // autocommit
	c.Exec(`BEGIN`)
	run(t, c, `INSERT INTO t VALUES (5)`)
	k = run(t, r, `SELECT n FROM t`)
	if ok, err := k.Next(); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := c.Exec(`COMMIT`); err == nil || err.Error() != "database is locked" {
		t.Fatalf("commit under a reader: %v", err)
	}
	k.Close()
	if err := c.Exec(`COMMIT`); err != nil {
		t.Fatal(err)
	}

	// closing the connection closes its cursors and rolls back
	k = run(t, c, `SELECT n FROM t`)
	c.Exec(`BEGIN`)
	run(t, c, `DELETE FROM t`)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if !k.Ended() {
		t.Fatal("cursor survived its connection")
	}
	if _, err := c.Run(`SELECT 1`); err == nil {
		t.Fatal("closed connection ran a statement")
	}
	if got := rows(t, run(t, r, `SELECT count(*) FROM t`)); got[0][0] != int64(3) {
		t.Fatalf("close did not roll back: %v", got)
	}
}

func TestConnReadOnly(t *testing.T) {
	dir := t.TempDir()
	if _, err := OpenConn(filepath.Join(dir, "missing.db"), ConnOptions{ReadOnly: true}); err == nil || err.Error() != "unable to open database file" {
		t.Fatalf("read-only open of a missing file: %v", err)
	}
	path := filepath.Join(dir, "ro.db")
	w := openTest(t, path, ConnOptions{})
	run(t, w, `CREATE TABLE t (n)`)
	r := openTest(t, path, ConnOptions{ReadOnly: true})
	if _, err := r.Run(`INSERT INTO t VALUES (1)`); err == nil || err.Error() != "attempt to write a readonly database" {
		t.Fatalf("%v", err)
	}
}

// Scripts write the SQL: nothing they send may reach another file or load code.
func TestConnSafety(t *testing.T) {
	dir := t.TempDir()
	c := openTest(t, filepath.Join(dir, "a.db"), ConnOptions{})
	run(t, c, `CREATE TABLE t (n)`)
	other := filepath.Join(dir, "other.db")
	for _, q := range []string{
		`ATTACH '` + other + `' AS o`,
		`ATTACH 'file:` + other + `?mode=rwc' AS o`,
		`VACUUM INTO '` + other + `'`,
		`SELECT load_extension('/tmp/x')`,
		`SELECT fts3_tokenizer('simple')`,
		`PRAGMA temp_store_directory = '` + dir + `'`,
		`PRAGMA writable_schema = ON`,
	} {
		if _, err := c.Run(q); err == nil {
			t.Errorf("%s: allowed", q)
		}
	}
	if _, err := os.Stat(other); err == nil {
		t.Fatal("a statement wrote another file")
	}
	// what the rules leave alone
	for _, q := range []string{`ATTACH '' AS tmp`, `DETACH tmp`, `ATTACH ':memory:' AS m`, `VACUUM`, `PRAGMA table_info(t)`} {
		if k, err := c.Run(q); err != nil {
			t.Errorf("%s: %v", q, err)
		} else if k != nil {
			k.Close()
		}
	}
	// a file name cannot smuggle URI parameters
	odd := filepath.Join(dir, "x.db?mode=memory&vfs=memdb#y")
	c2 := openTest(t, odd, ConnOptions{})
	run(t, c2, `CREATE TABLE t (n)`)
	c2.Close()
	if _, err := os.Stat(odd); err != nil {
		t.Fatalf("the name was not used as a file name: %v", err)
	}
	// store.Open's databases follow the same rules
	db, err := Open(filepath.Join(dir, "s", DBFile))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`ATTACH '` + other + `' AS o`); err == nil {
		t.Fatal("store.Open allowed ATTACH")
	}
}
