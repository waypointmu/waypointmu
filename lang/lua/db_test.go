// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nodb && !(js && wasm)

package lua

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/store"
)

// dbFakeHost keeps each owner's databases in a folder of its own, as a client does.
type dbFakeHost struct {
	*fakeHost
	dir    string
	opened []string
}

func (h *dbFakeHost) OpenDB(world, owner, name string) (*store.Conn, error) {
	h.opened = append(h.opened, world+"/"+owner+"/"+name)
	if name == store.Memory {
		return store.OpenConn(store.Memory, store.ConnOptions{})
	}
	dir := filepath.Join(h.dir, world, owner)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return store.OpenConn(filepath.Join(dir, name+".sqlite"), store.ConnOptions{})
}

func TestDBAPI(t *testing.T) {
	base := newFakeHost()
	h := &dbFakeHost{fakeHost: base, dir: t.TempDir()}
	r := New(h, Options{Clock: base})
	base.rt = r
	t.Cleanup(r.Close)
	if err := r.Exec("w", `
	  local db = assert(wpmu.db.open("kills"))
	  assert(db:exec("CREATE TABLE kills (id INTEGER PRIMARY KEY, name TEXT, n INTEGER, f REAL)") == 0)
	  local n, id = db:exec("INSERT INTO kills (name, n, f) VALUES (?, ?, ?)", "rat", 3, 1.5)
	  assert(n == 1 and id == 1)
	  db:exec("INSERT INTO kills (name, n) VALUES (?, ?)", "bat", true)
	  local rows, cols = db:query("SELECT name, n, f, typeof(n) AS t FROM kills ORDER BY id")
	  assert(#rows == 2 and table.concat(cols, ",") == "name,n,f,t")
	  assert(rows[1].name == "rat" and rows[1].n == 3 and rows[1].f == 1.5 and rows[1].t == "integer")
	  assert(rows[2].n == 1 and rows[2].f == nil)
	  local seen = {}
	  for row in db:rows("SELECT name FROM kills WHERE n > ? ORDER BY name", 0) do seen[#seen+1] = row.name end
	  assert(table.concat(seen, ",") == "bat,rat")
	  assert(db:script("BEGIN; DELETE FROM kills WHERE name = 'bat'; COMMIT;") == true)
	  local r, err = db:query("SELECT * FROM nosuch")
	  assert(r == nil and err == "no such table: nosuch", err)
	  r, err = db:exec("ATTACH 'elsewhere.db' AS e")
	  assert(r == nil and err:find("not authorized"), err)
	  r, err = wpmu.db.open("../escape")
	  assert(r == nil, err)
	  r, err = wpmu.db.open("a/b")
	  assert(r == nil and err:find("letters, digits"), err)
	  r, err = wpmu.db.open(".hidden")
	  assert(r == nil, err)
	  assert(db:close() == true)
	  assert(not pcall(db.query, db, "SELECT 1"))
	  local mem = assert(wpmu.db.open(":memory:"))
	  assert(mem:query("SELECT 2 AS two")[1].two == 2)
	`); err != nil {
		t.Fatal(err)
	}
	if len(h.opened) != 2 || !strings.HasPrefix(h.opened[0], "w/") || !strings.HasSuffix(h.opened[0], "/kills") {
		t.Fatalf("opened %v", h.opened)
	}
	if r.dbs.count() != 1 {
		t.Fatalf("open databases %d", r.dbs.count())
	}
	r.Close()
	if r.dbs.count() != 0 {
		t.Fatal("Close left databases open")
	}
}

func TestDBAPIWithoutHost(t *testing.T) {
	r, _ := newRT(t, Options{})
	if err := r.Exec("w", `
	  local db, err = wpmu.db.open("x")
	  assert(db == nil and err == "databases are not available in this client", err)
	`); err != nil {
		t.Fatal(err)
	}
}
