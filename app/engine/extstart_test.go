// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// The order of starting (extstart.go) and whose hooks run, with trivial extensions.

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/lang/js"
	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/telnet"

	"github.com/waypointmu/waypointmu/app/config"
)

// watchDialer calls before on each dial, then dials the network.
type watchDialer struct {
	mu     sync.Mutex
	before func(world string)
}

func (d *watchDialer) Dial(ctx context.Context, w gtfparser.WorldInfo, env *telnet.Env, tr *DialTrace) (*gnet.Conn, error) {
	d.mu.Lock()
	f := d.before
	d.mu.Unlock()
	if f != nil {
		f(w.Name)
	}
	return NetDialer{}.Dial(ctx, w, env, tr)
}

// storeRecords are the saved worlds over a real config store, as the app gives them.
type storeRecords struct{ s *config.Store }

func (r storeRecords) find(world string) config.World {
	for _, w := range r.s.Worlds() {
		if w.Name == world {
			return w
		}
	}
	return config.World{}
}
func (r storeRecords) WorldRefs() []js.WorldRef {
	var out []js.WorldRef
	for _, w := range r.s.Worlds() {
		out = append(out, js.WorldRef{Name: w.Name, ID: w.ID})
	}
	return out
}
func (r storeRecords) WorldExt(world, key string) (any, error) { return r.find(world).Ext[key], nil }
func (r storeRecords) SetWorldExt(world, key string, v any) error {
	return r.s.SetWorldExt(r.find(world).ID, key, v)
}

func trivialPackage(t *testing.T, id, scope, lang, perms, entry, code string) string {
	t.Helper()
	dir := t.TempDir()
	kind := "extension"
	if scope == "world" {
		kind = "world"
	}
	man := `{"format":1,"id":"` + id + `","kind":"` + kind + `","version":"1.0.0","title":"t","scope":"` + scope + `",
"targets":[{"platform":"waypointmu-client","versions":"*","sandbox":"enforced"}],"permissions":[` + perms + `],
"entries":[{"lang":"` + lang + `","file":"` + entry + `","priority":1}]}`
	for n, b := range map[string]string{"mudpackage.json": man, entry: code} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// A client-level extension that registers its connect hook only after a permission question was
// answered: a world asked to connect before the answer is not dialled until the hook is there.
func TestAConnectionWaitsForAnExtensionsHooks(t *testing.T) {
	const id = "c/waypointmu/trivial-hook"
	pkg := trivialPackage(t, id, "global", "js", `{"name":"waypointmu-engine/ui:worlds","reason":"worlds"}`, "main.js", `
export async function start() {
  if (!(await wpmu.perm.request("ui:worlds", "hear worlds connect"))) return;
  wpmu.worlds.fields.register({ id: "seen", label: "Seen", type: "text" });
  wpmu.events.on("world.connected", (e) => wpmu.worlds.setField(e.name, "seen", "yes"));
}`)
	_, port := startLoginGame(t)
	home, data := t.TempDir(), t.TempDir()
	store, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"mush", "auto"} {
		if _, err := store.SaveWorld(config.World{Name: n, Host: "127.0.0.1", Port: port}); err != nil {
			t.Fatal(err)
		}
	}
	rec := storeRecords{store}
	d := &watchDialer{}
	start := func() screenTest {
		s := newScreenEngineWith(t, true, func(o *Options) { o.Home, o.DataDir, o.Dialer = home, data, d })
		s.e.SetWorldRecords(rec)
		return s
	}
	answer := func(s screenTest) {
		for _, q := range s.e.PendingPermissions() {
			_ = s.e.AnswerPermission(q.ID, "once")
		}
	}
	s := start()
	if _, err := s.e.Connect(WorldSpec{Name: "mush", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "greeting", func() bool { return s.r.has("mush|game|Welcome to the test game") })
	s.link("mush", pkg)
	s.e.PlayerSend("mush", "/package -g -e "+id)
	eventually(t, s.r, "the extension is on", func() bool { answer(s); return len(s.e.WorldFields()) == 1 })
	s.e.Close()
	time.Sleep(200 * time.Millisecond)

	// the client opens again and connects a world at once; the extension is waiting for its answer
	var dialled atomic.Int32
	d.mu.Lock()
	d.before = func(string) { dialled.Add(1) }
	d.mu.Unlock()
	s = start()
	if _, err := s.e.Connect(WorldSpec{Name: "auto", Host: "127.0.0.1", Port: port, Background: true}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "the question", func() bool { return len(s.e.PendingPermissions()) > 0 })
	time.Sleep(700 * time.Millisecond)
	if dialled.Load() != 0 {
		t.Fatal("the world was dialled before the extension had registered its hook")
	}
	answer(s)
	eventually(t, s.r, "the hook heard the world connect", func() bool {
		v, _ := rec.WorldExt("auto", id+".seen")
		return v == "yes"
	})
}

// A world's own Lua package is running, with its connect handler, before that world is dialled.
func TestAWorldsLuaPackageStartsBeforeTheWorldConnects(t *testing.T) {
	const id = "c/waypointmu/trivial-lua"
	pkg := trivialPackage(t, id, "world", "lua", ``, "main.lua", `
function start(api)
  api.on("connect", function() wpmu.echo("lua heard connect") end)
end`)
	_, port := startLoginGame(t)
	home, data := t.TempDir(), t.TempDir()
	d := &watchDialer{}
	s := newScreenEngineWith(t, true, func(o *Options) { o.Home, o.DataDir, o.Dialer = home, data, d })
	if _, err := s.e.Connect(WorldSpec{Name: "mush", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "greeting", func() bool { return s.r.has("mush|game|Welcome to the test game") })
	s.link("mush", pkg)
	eventually(t, s.r, "the package is on", func() bool {
		var on bool
		_ = s.e.Do(func() { on = len(s.e.pkgManager().Running("mush")) == 1 })
		return on
	})
	s.e.Close()
	time.Sleep(200 * time.Millisecond)

	var running atomic.Int32
	running.Store(-1)
	s = newScreenEngineWith(t, true, func(o *Options) { o.Home, o.DataDir, o.Dialer = home, data, d })
	d.mu.Lock()
	d.before = func(world string) {
		_ = s.e.Do(func() { running.Store(int32(len(s.e.pkgManager().Running(world)))) })
	}
	d.mu.Unlock()
	if _, err := s.e.Connect(WorldSpec{Name: "mush", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "the handler heard it", func() bool { return s.r.has("lua heard connect") })
	if running.Load() != 1 {
		t.Fatalf("%d packages were running when the world was dialled, want 1", running.Load())
	}
}

// An extension's values on a world are its own and opaque: while it is off nothing runs on them
// and its field is not offered, an edit and a rename keep them, and they are there when it is back.
func TestWorldFieldValuesOutliveTheirExtension(t *testing.T) {
	const id = "c/waypointmu/trivial-field"
	pkg := trivialPackage(t, id, "global", "js", `{"name":"waypointmu-engine/ui:worlds","reason":"worlds"}`, "main.js", `
export async function start() {
  if (!(await wpmu.perm.request("ui:worlds", "a field"))) return;
  wpmu.worlds.fields.register({ id: "layout", label: "Layout", type: "text" });
  wpmu.worlds.fields.register({ id: "runs", label: "Runs", type: "text" });
  wpmu.events.on("world.connected", (e) => wpmu.worlds.setField(e.name, "runs", (wpmu.worlds.getField(e.name, "runs") || "") + "x"));
}`)
	_, port := startLoginGame(t)
	store, err := config.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"mush", "a", "b"} {
		if _, err := store.SaveWorld(config.World{Name: n, Host: "127.0.0.1", Port: port}); err != nil {
			t.Fatal(err)
		}
	}
	rec := storeRecords{store}
	s := newScreenEngine(t, true)
	s.e.SetWorldRecords(rec)
	answer := func() {
		for _, q := range s.e.PendingPermissions() {
			_ = s.e.AnswerPermission(q.ID, "once")
		}
	}
	connect := func(n string) {
		t.Helper()
		if _, err := s.e.Connect(WorldSpec{Name: n, Host: "127.0.0.1", Port: port}); err != nil {
			t.Fatal(err)
		}
		eventually(t, s.r, n+" greets", func() bool { answer(); return s.r.has(n + "|game|Welcome to the test game") })
	}
	connect("mush")
	s.link("mush", pkg)
	s.e.PlayerSend("mush", "/package -g -e "+id)
	eventually(t, s.r, "the extension is on", func() bool { answer(); return len(s.e.WorldFields()) == 2 })
	if err := rec.SetWorldExt("a", id+".layout", "night"); err != nil {
		t.Fatal(err)
	}
	if err := rec.SetWorldExt("a", "other/ext.layout", "theirs"); err != nil {
		t.Fatal(err)
	}

	s.e.PlayerSend("mush", "/package -g -d "+id)
	eventually(t, s.r, "the fields are gone with it", func() bool { return len(s.e.WorldFields()) == 0 })

	w := rec.find("a")
	w.Name, w.Ext = "b2", nil // an edit and a rename, from a form that knows nothing of extensions
	if _, err := store.SaveWorld(w); err != nil {
		t.Fatal(err)
	}
	connect("b")
	time.Sleep(300 * time.Millisecond)
	got := rec.find("b2").Ext
	if got[id+".layout"] != "night" || got["other/ext.layout"] != "theirs" || len(got) != 2 {
		t.Fatalf("values while the extension was off: %v", got)
	}
	if v, _ := rec.WorldExt("b", id+".runs"); v != nil {
		t.Fatalf("something ran while the extension was off: %v", v)
	}

	s.e.PlayerSend("mush", "/package -g -e "+id)
	eventually(t, s.r, "the extension is back", func() bool {
		for _, c := range s.e.PendingPackageConsents() {
			_ = s.e.AnswerPackageConsent(c.ID, true)
		}
		answer()
		return len(s.e.WorldFields()) == 2
	})
	if got := rec.find("b2").Ext; got[id+".layout"] != "night" || got["other/ext.layout"] != "theirs" || len(got) != 2 {
		t.Fatalf("values after it came back: %v", got)
	}
}
