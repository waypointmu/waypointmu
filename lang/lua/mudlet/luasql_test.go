// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nodb && !(js && wasm)

package mudlet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
)

// LuaSQL 2.6.0's sqlite3 driver: objects, return values and messages as ls_sqlite3.c gives them.
func TestLuaSQLDriver(t *testing.T) {
	var home string
	rt, m, _ := newTestLayerWith(t, false, func(_ *Options, h string) { home = h })
	run(t, rt, m, `
	  assert(package.loaded["luasql.sqlite3"] == luasql and require("luasql.sqlite3") == luasql)
	  assert(luasql._VERSION == "LuaSQL 2.6.0 (for Lua 5.1)", luasql._VERSION)
	  assert(type(luasql._CLIENTVERSION) == "string" and luasql._CLIENTVERSION:match("^3%."))
	  env = luasql.sqlite3()
	  assert(tostring(env):find("^SQLite3 environment %(0x"))
	  assert(getmetatable(env) == "LuaSQL: you're not allowed to get this metatable")
	  conn = assert(env:connect("Database_t.db"))
	  assert(conn:execute("CREATE TABLE t (id INTEGER PRIMARY KEY, name varchar(9), n REAL)") == 0)
	  assert(conn:execute("INSERT INTO t (name, n) VALUES ('ann', 1.5)") == 1)
	  assert(conn:execute("INSERT INTO t (name, n) VALUES ('bob', NULL)") == 1)
	  assert(conn:getlastautoid() == 2)
	  assert(conn:execute("UPDATE t SET n = 2") == 2)
	  -- a statement that changes nothing reports the last count, as sqlite3_changes does
	  assert(conn:execute("CREATE INDEX ti ON t(name)") == 2)

	  local cur = assert(conn:execute("SELECT id, name, n, 'x' || name AS e FROM t ORDER BY id"))
	  assert(tostring(cur):find("^SQLite3 cursor"))
	  local names, types = cur:getcolnames(), cur:getcoltypes()
	  assert(table.concat(names, ",") == "id,name,n,e")
	  assert(types[1] == "INTEGER" and types[2] == "varchar(9)" and types[3] == "REAL" and types[4] == nil)
	  assert(cur:getcolnames() == names) -- the same table each time
	  local id, name, n, e = cur:fetch()
	  assert(id == 1 and name == "ann" and n == 2 and e == "xann")
	  local row = cur:fetch({}, "a")
	  assert(row.id == 2 and row.name == "bob" and row[1] == nil)
	  assert(cur:fetch() == nil)
	  -- finished: the cursor is closed
	  assert(cur:close() == false)
	  local ok, err = pcall(cur.fetch, cur)
	  assert(not ok and err == "bad argument #1 to 'fetch' (LuaSQL: cursor is closed)", err)

	  cur = conn:execute("SELECT name FROM t ORDER BY id")
	  local both = cur:fetch({}, "na")
	  assert(both[1] == "ann" and both.name == "ann")
	  -- open cursors keep the connection open
	  ok, err = pcall(conn.close, conn)
	  assert(not ok and err == "LuaSQL: there are open cursors", err)
	  assert(cur:close() == true)

	  local r, msg = conn:execute("SELECT * FROM nosuch")
	  assert(r == nil and msg == "LuaSQL: no such table: nosuch", msg)
	  -- only the first statement runs
	  assert(conn:execute("INSERT INTO t (name) VALUES ('c'); DROP TABLE t") == 1)
	  assert(conn:escape("it's") == "it''s")

	  -- transactions: manual commit begins the next transaction itself
	  conn:setautocommit(false)
	  conn:execute("DELETE FROM t")
	  assert(conn:rollback() == true)
	  local c3 = conn:execute("SELECT count(*) FROM t")
	  assert(c3:fetch() == 3 and c3:close())
	  conn:execute("DELETE FROM t WHERE name = 'c'")
	  assert(conn:commit() == true)
	  conn:setautocommit(true)
	  r, msg = conn:commit()
	  assert(r == nil and msg == "LuaSQL: cannot commit - no transaction is active", msg)
	  conn:setautocommit(false)
	  r, msg = conn:execute("BEGIN")
	  assert(r == nil and msg == "LuaSQL: cannot start a transaction within a transaction", msg)
	  conn:commit()

	  assert(conn:close() == true and conn:close() == false)
	  assert(tostring(conn) == "SQLite3 connection (closed)")
	  ok, err = pcall(conn.execute, conn, "SELECT 1")
	  assert(not ok and err == "bad argument #1 to 'execute' (LuaSQL: connection is closed)", err)
	  ok, err = pcall(conn.execute, env, "SELECT 1")
	  assert(not ok and err == "bad argument #1 to 'execute' (SQLite3 connection expected, got userdata)", err)
	  -- Mudlet guards __tostring
	  assert(not pcall(env.__tostring))
	  assert(not pcall(env.__tostring, conn))

	  -- read-only and in-memory
	  local ro = assert(env:connect(getMudletHomeDir() .. "/Database_t.db", nil, true))
	  r, msg = ro:execute("DELETE FROM t")
	  assert(r == nil and msg == "LuaSQL: attempt to write a readonly database", msg)
	  ro:close()
	  r, msg = env:connect("Database_missing.db", nil, true)
	  assert(r == nil and msg == "LuaSQL: unable to open database file", msg)
	  local mem = assert(env:connect(":memory:"))
	  local two = mem:execute("SELECT 1+1")
	  assert(two:fetch() == 2 and two:fetch() == nil)
	  mem:close()

	  assert(env:close() == true and env:close() == false)
	  ok, err = pcall(env.connect, env, ":memory:")
	  assert(not ok and err == "bad argument #1 to 'connect' (LuaSQL: environment is closed)", err)
	`)
	if _, err := os.Stat(filepath.Join(home, "Database_t.db")); err != nil {
		t.Fatalf("the database is not in /profile: %v", err)
	}
	if n := m.sqls.count(); n != 0 {
		t.Fatalf("%d connections left open", n)
	}
}

// A script's SQL and paths stay inside the world's Mudlet area.
func TestLuaSQLConfined(t *testing.T) {
	var home string
	rt, m, _ := newTestLayerWith(t, false, func(_ *Options, h string) { home = h })
	outside := filepath.Join(filepath.Dir(home), "outside.db")
	run(t, rt, m, `
	  env = luasql.sqlite3()
	  local r, msg = env:connect("`+outside+`")
	  assert(r == nil and msg:find("^LuaSQL: .*outside the Mudlet home"), msg)
	  r, msg = env:connect("/mudlet-lua/lua/x.db")
	  assert(r == nil and msg:find("Read%-only"), msg)
	  r, msg = env:connect("../outside.db")
	  assert(r == nil, msg)
	  conn = assert(env:connect("a.db"))
	  r, msg = conn:execute("ATTACH '`+outside+`' AS o")
	  assert(r == nil and msg == "LuaSQL: not authorized", msg)
	  r, msg = conn:execute("VACUUM INTO '`+outside+`'")
	  assert(r == nil, msg)
	  r, msg = conn:execute("SELECT load_extension('x')")
	  assert(r == nil and msg == "LuaSQL: not authorized to use function: load_extension", msg)
	  conn:close()
	  -- a dropped connection is closed with the layer
	  env:connect("b.db")
	`)
	if _, err := os.Stat(outside); err == nil {
		t.Fatal("a script reached a file outside the profile")
	}
	if m.sqls.count() != 1 {
		t.Fatalf("open connections %d", m.sqls.count())
	}
	m.Close()
	if m.sqls.count() != 0 {
		t.Fatal("Close left connections open")
	}
}

const dbPkgXML = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE MudletPackage>
<MudletPackage version="1.001">
<ScriptPackage><Script isActive="yes" isFolder="no"><name>s</name><script>
mydb = db:create("kills", {kills = {name = "", n = 0}})
db:add(mydb.kills, {name = "rat", n = 3})
pkgSees = io.exists(getMudletHomeDir() .. "/Database_kills.db")
pkgRows = #db:fetch(mydb.kills)
</script><eventHandlerList/></Script></ScriptPackage>
</MudletPackage>`

// A package's databases live in its own namespace; the player's own scripts keep Mudlet's place.
func TestLuaSQLPackageNamespace(t *testing.T) {
	var home string
	rt, m, h := newTestLayerWith(t, false, func(_ *Options, hd string) { home = hd })
	dir := filepath.Join(t.TempDir(), "my pkg")
	_ = os.MkdirAll(dir, 0o755)
	a, err := mpkg.ReadArchive("my pkg.xml", []byte(dbPkgXML))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.LoadMudlet(mpkg.Record{Name: "my pkg", Kind: mpkg.KindMudlet, Path: dir, Source: "test"}, a, true); err != nil {
		t.Fatalf("load: %v\n%s", err, strings.Join(h.errors(), "\n"))
	}
	if eval(t, rt, m, "pkgSees").String() != "true" || eval(t, rt, m, "pkgRows").String() != "1" {
		t.Fatalf("the package does not see its database: %v %v\n%s", eval(t, rt, m, "pkgSees"), eval(t, rt, m, "pkgRows"), strings.Join(h.errors(), "\n"))
	}
	if _, err := os.Stat(filepath.Join(home, ".databases", "my%20pkg", "Database_kills.db")); err != nil {
		t.Fatalf("not in the package's namespace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "Database_kills.db")); err == nil {
		t.Fatal("the package's database is in the shared /profile")
	}
	// the player's own scripts: Mudlet's place, a database of their own
	run(t, rt, m, `
	  assert(not io.exists(getMudletHomeDir() .. "/Database_kills.db"))
	  local own = db:create("mine", {notes = {text = ""}})
	  db:add(own.notes, {text = "hi"})
	`)
	if _, err := os.Stat(filepath.Join(home, "Database_mine.db")); err != nil {
		t.Fatal(err)
	}
}
