// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"path/filepath"
	"testing"
)

// One item tree per world: an item native Lua adds is the one JavaScript finds; wpmu.db keeps a
// file per name in the world's and owner's folder.
func TestScriptItemsAndDB(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("test_game|game|Welcome to the test game.") })
	e.Exec("test_game", `/lua assert(wpmu.items.add("trigger", {name = "orc", patterns = {{type = "substring", text = "orc"}}, script = "x = 1"}))`)
	e.Exec("test_game", `/lua local db = assert(wpmu.db.open("kills")); db:exec("CREATE TABLE k (n INTEGER)"); db:exec("INSERT INTO k VALUES (?)", 7); db:close()`)
	e.Exec("test_game", `/lua local db = assert(wpmu.db.open("kills")); local rows = db:query("SELECT n FROM k"); wpmu.tf("/echo db " .. rows[1].n); db:close()`)
	eventually(t, r, "db", func() bool { return r.has("db 7") })
	e.Exec("test_game", `/js wpmu.tf.eval('/echo js found ' + wpmu.items.find('trigger', 'orc').length)`)
	eventually(t, r, "js", func() bool { return r.has("js found 1") })

	files, _ := filepath.Glob(filepath.Join(e.data, "db", "test_game", "*", "kills.sqlite"))
	if len(files) != 1 {
		t.Fatalf("database files %v", files)
	}
}

// Mudlet mode shares the world's tree: an alias permAlias makes is the one JavaScript finds.
func TestMudletItemsShared(t *testing.T) {
	g := newFakeGame(t)
	e, r := newMudletEngine(t)
	e.Exec("", "/set lua_mode=mudlet")
	if _, err := e.Connect(WorldSpec{Name: "mud", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("mud|game|Welcome to the test game.") })
	e.Exec("mud", `/lua permAlias("greet", "", "^hi$", [[send("hello")]])`)
	e.Exec("mud", `/js wpmu.tf.eval('/echo js found ' + wpmu.items.find('alias', 'greet').length)`)
	eventually(t, r, "js", func() bool { return r.has("js found 1") })
}

func TestSafeOwner(t *testing.T) {
	if got := safeOwner("console"); got != "console" {
		t.Errorf("console -> %q", got)
	}
	a, b := safeOwner("pkg:a.b"), safeOwner("pkg:a_b")
	if a == b || filepath.Base(a) != a {
		t.Errorf("pkg owners %q %q", a, b)
	}
}
