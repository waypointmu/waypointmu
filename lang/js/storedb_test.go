// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs && !wpmu_nodb

package js

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/store"
)

// wpmu.store.db: a package's own database; query gives rows keyed by column, exec the counts, and
// SQLite's own message on failure. The store's safety rules hold (no ATTACH of a file).
func TestStoreDB(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, store.DBFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	g := newRig(t, func(o *Options) {
		o.Storage = func(perm.Principal) (Storage, error) { return Storage{DB: db}, nil }
	})
	g.mustLoad("w", "dbp", `export async function start() {
  await wpmu.store.db.exec("CREATE TABLE kills (id INTEGER PRIMARY KEY, name TEXT, n INTEGER)");
  const a = await wpmu.store.db.exec("INSERT INTO kills (name, n) VALUES (?, ?)", "rat", 3);
  await wpmu.store.db.exec("INSERT INTO kills (name, n) VALUES (?, ?)", "bat", 1);
  const rows = await wpmu.store.db.query("SELECT name, n, typeof(n) AS t FROM kills WHERE n > ? ORDER BY n", 0);
  let failed = "", attach = "";
  try { await wpmu.store.db.query("SELECT * FROM nosuch"); } catch (e) { failed = e.message; }
  try { await wpmu.store.db.exec("ATTACH '`+filepath.ToSlash(filepath.Join(dir, "x.db"))+`' AS x"); } catch (e) { attach = e.message; }
  wpmu.events.raise("db", a, rows, failed, attach);
}`)
	g.loop.RunUntilIdle()
	e, ok := g.bus.find("db")
	if !ok {
		t.Fatalf("no result; logs %s", strings.Join(g.logs, "; "))
	}
	a := e.args[0].(map[string]any)
	if a["changes"] != float64(1) || a["lastId"] != float64(1) {
		t.Fatalf("exec %v", a)
	}
	rows := e.args[1].([]any)
	if len(rows) != 2 {
		t.Fatalf("rows %v", rows)
	}
	first := rows[0].(map[string]any)
	if first["name"] != "bat" || first["n"] != float64(1) || first["t"] != "integer" {
		t.Fatalf("first row %v", first)
	}
	if e.args[2] != "no such table: nosuch" {
		t.Fatalf("message %q", e.args[2])
	}
	if !strings.Contains(e.args[3].(string), "not authorized") {
		t.Fatalf("ATTACH: %q", e.args[3])
	}
}
