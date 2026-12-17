// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/ui"
)

// mudletLuaForTest finds a mudlet-lua library: $WPMU_MUDLET_LUA, $WPMU_SCRIPTLIBS, else the copy
// waypointmu's tests use (in the module cache). The test is skipped without one.
func mudletLuaForTest(t *testing.T) string {
	t.Helper()
	if d := os.Getenv("WPMU_MUDLET_LUA"); d != "" {
		return d
	}
	if d := os.Getenv("WPMU_SCRIPTLIBS"); d != "" {
		for _, c := range []string{filepath.Join(d, "mudlet-lua"), filepath.Join(d, "mudlet-lua", "files")} {
			if fileExists(filepath.Join(c, "lua", "LuaGlobal.lua")) {
				return c
			}
		}
	}
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/waypointmu/waypointmu").Output()
	if err == nil {
		d := filepath.Join(strings.TrimSpace(string(out)), "lang", "lua", "mudlet", "testdata", "mudlet-lua")
		if fileExists(filepath.Join(d, "lua", "LuaGlobal.lua")) {
			return d
		}
	}
	t.Skip("no mudlet-lua library (set WPMU_MUDLET_LUA)")
	return ""
}

const testPkgXML = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE MudletPackage>
<MudletPackage version="1.001">
<TriggerPackage>
 <Trigger isActive="yes" isFolder="no"><name>hull</name><script>selectString("breached", 1) fg("red") resetFormat() hullSeen = true</script>
  <regexCodeList><string>hull is breached</string></regexCodeList><regexCodePropertyList><integer>0</integer></regexCodePropertyList></Trigger>
</TriggerPackage>
<AliasPackage><Alias isActive="yes" isFolder="no"><name>al</name><script>send("said " .. matches[2])</script><command></command><regex>^s (.+)$</regex></Alias></AliasPackage>
<ScriptPackage><Script isActive="yes" isFolder="no"><name>ui</name><script>
createLabel("pkglabel", 10, 20, 100, 30, 1)
echo("pkglabel", "Hello")
setLabelClickCallback("pkglabel", function(ev) send("clicked " .. ev.button .. " " .. ev.x) end)
setBorderTop(40)
cecho("&lt;green&gt;installed ok\n")
echoLink("press me", [[send("linked")]], "a hint")
echo("\n")
</script><eventHandlerList/></Script></ScriptPackage>
<KeyPackage><Key isActive="yes" isFolder="no"><name>k</name><script>send("f1 pressed")</script><command></command><keyCode>16777264</keyCode><keyModifier>0</keyModifier></Key></KeyPackage>
</MudletPackage>`

func newMudletEngine(t *testing.T) (*Engine, *recorder) {
	t.Helper()
	t.Setenv("WPMU_MUDLET_LUA", mudletLuaForTest(t))
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: t.TempDir(), DataDir: t.TempDir(), NoRC: true, TFLib: os.Getenv("TFLIBDIR")})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	return e, r
}

// answerConsents says yes to every install question until stop is closed, recording them.
func answerConsents(e *Engine, stop chan struct{}, seen chan<- PkgConsent) {
	for {
		select {
		case <-stop:
			return
		case <-time.After(10 * time.Millisecond):
		}
		for _, q := range e.PendingPackageConsents() {
			select {
			case seen <- q:
			default:
			}
			_ = e.AnswerPackageConsent(q.ID, true)
		}
	}
}

// mudletTree finds the tree of a Mudlet window (owner mudlet:<world>) in the engine's model.
func mudletTree(e *Engine, world, window string) (ui.TreeSnapshot, bool) {
	var out ui.TreeSnapshot
	found := false
	_ = e.Do(func() {
		if e.sc == nil {
			return
		}
		m := e.sc.wms[world]
		if m == nil {
			return
		}
		tid, ok := m.WindowTree(window)
		if !ok {
			return
		}
		for _, t := range e.sc.trees.Snapshot("").Trees {
			if string(t.ID) == tid && string(t.Owner) == "mudlet:"+world {
				out, found = t, true
			}
		}
	})
	return out, found
}

func findNode(n *ui.Node, id string) *ui.Node {
	if n == nil {
		return nil
	}
	if string(n.ID) == id {
		return n
	}
	for _, c := range n.Children {
		if f := findNode(c, id); f != nil {
			return f
		}
	}
	return nil
}

// A world in Mudlet mode: a package from a .xml file is installed after consent, runs (trigger
// styling the line, alias, label with a click callback, a Mudlet link, a key binding), is drawn as
// the "mudlet" layer window, and an uninstall leaves nothing behind.
func TestMudletModePackage(t *testing.T) {
	g := newFakeGame(t)
	e, r := newMudletEngine(t)
	e.Exec("", "/set lua_mode=mudlet") // a quick connect: the TF variable (a saved world: Preferences > Scripting)
	if _, err := e.Connect(WorldSpec{Name: "mud", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("mud|game|Welcome to the test game.") })

	xml := filepath.Join(t.TempDir(), "uitest.xml")
	if err := os.WriteFile(xml, []byte(testPkgXML), 0o644); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	seen := make(chan PkgConsent, 4)
	go answerConsents(e, stop, seen)
	defer close(stop)
	msg, err := e.PackageInstall("mud", xml, "")
	if err != nil {
		t.Fatalf("install: %v (%s)\n%s", err, msg, r.dump())
	}
	select {
	case q := <-seen:
		if q.World != "mud" || q.Warn == "" || q.SHA256 == "" || q.Size == 0 || !strings.Contains(q.Source, "uitest.xml") {
			t.Errorf("consent %+v", q)
		}
	default:
		t.Error("the install was not put to the player")
	}
	if !e.isMudletSync("mud") {
		t.Fatalf("mud does not run Mudlet mode\n%s", r.dump())
	}
	eventually(t, r, "cecho", func() bool { return r.has("mud|system|installed ok") })

	// the Mudlet link reached the window as a link of kind mudlet; a click runs it
	href := ""
	eventually(t, r, "mudlet link", func() bool {
		for _, b := range r.named("lines") {
			for _, l := range b.([]any) {
				for _, s := range l.(map[string]any)["spans"].([]any) {
					m := s.(map[string]any)
					if m["linkKind"] == "mudlet" && m["s"] == "press me" {
						href, _ = m["link"].(string)
					}
				}
			}
		}
		return href != ""
	})
	if err := e.MudletLink("mud", href, 0); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "link sent", func() bool { return g.received("linked") })

	// the trigger styled the game line
	g.mu.Lock()
	g.conn.Write([]byte("The hull is breached again.\r\n"))
	g.mu.Unlock()
	eventually(t, r, "styled line", func() bool {
		for _, b := range r.named("lines") {
			for _, l := range b.([]any) {
				for _, s := range l.(map[string]any)["spans"].([]any) {
					m := s.(map[string]any)
					if m["s"] == "breached" && m["fg"] != nil {
						return true
					}
				}
			}
		}
		return false
	})

	// the alias and the key binding
	e.Head().SendLine("mud", "s hello")
	eventually(t, r, "alias", func() bool { return g.received("said hello") })
	if !e.MudletKey("mud", 0x01000030, 0) {
		t.Error("F1 not taken by the package's key")
	}
	eventually(t, r, "key", func() bool { return g.received("f1 pressed") })

	// the layer window: the label at its px place, the border as the inset
	var tree ui.TreeSnapshot
	eventually(t, r, "layer window", func() bool {
		var ok bool
		tree, ok = mudletTree(e, "mud", "mudlet")
		return ok
	})
	if tree.Root == nil || tree.Root.Widget != "layer" {
		t.Fatalf("root %+v", tree.Root)
	}
	if in, ok := tree.Root.Props["inset"].(map[string]ui.Value); !ok || in["top"] != float64(40) {
		t.Errorf("inset %v", tree.Root.Props["inset"])
	}
	lab := findNode(tree.Root, "w:pkglabel")
	if lab == nil || lab.Widget != "label" || lab.Layout.X != "10px" || lab.Layout.W != "100px" || lab.On["click"].Callback == "" {
		t.Fatalf("label %+v", lab)
	}
	// a click from the window goes to the label's callback
	e.Head().Activate("mud", gui.Activation{Tree: string(tree.ID), Node: "w:pkglabel", Event: "click",
		Value: map[string]any{"x": float64(5), "y": float64(6), "globalX": float64(15), "globalY": float64(26), "button": "LeftButton"}})
	eventually(t, r, "label click", func() bool { return g.received("clicked LeftButton 5") })

	// the session says it runs Mudlet mode
	ss, _ := e.Sessions()
	if len(ss) != 1 || !ss[0].Mudlet {
		t.Errorf("sessions %+v", ss)
	}
	list := e.PackageList("mud")
	if len(list) != 1 || list[0].Name != "uitest" || !list[0].Enabled || list[0].Running["triggers"] != 1 {
		t.Fatalf("list %+v", list)
	}
	// the files are where wpmu keeps them
	if _, err := os.Stat(filepath.Join(e.data, "packages", "mud", "index.json")); err != nil {
		t.Error(err)
	}

	// disable, enable, reload, uninstall
	for _, a := range []string{"disable", "enable", "reload"} {
		if _, err := e.PackageAction("mud", a, "uitest"); err != nil {
			t.Fatalf("%s: %v", a, err)
		}
	}
	if _, err := e.PackageAction("mud", "uninstall", "uitest"); err != nil {
		t.Fatal(err)
	}
	if left := e.PackageLeft("mud", "uitest"); len(left) != 0 {
		t.Errorf("left after uninstall: %v", left)
	}
	if _, ok := mudletTree(e, "mud", "mudlet"); ok {
		if tr, _ := mudletTree(e, "mud", "mudlet"); findNode(tr.Root, "w:pkglabel") != nil {
			t.Error("the label outlived its package")
		}
	}
}

// linkSpans counts the spans of kind mudlet with text s the window was sent.
func linkSpans(r *recorder, s string) int {
	n := 0
	for _, b := range r.named("lines") {
		for _, l := range b.([]any) {
			for _, sp := range l.(map[string]any)["spans"].([]any) {
				m := sp.(map[string]any)
				if m["linkKind"] == "mudlet" && m["s"] == s {
					n++
				}
			}
		}
	}
	return n
}

// A folder linked into a Mudlet-mode world, with its Lua not started yet or running: the
// package's echoLink shows once, at the first link.
func TestMudletLinkEchoes(t *testing.T) {
	for _, started := range []bool{false, true} {
		t.Run(map[bool]string{false: "cold", true: "started"}[started], func(t *testing.T) {
			g := newFakeGame(t)
			e, r := newMudletEngine(t)
			e.Exec("", "/set lua_mode=mudlet")
			if _, err := e.Connect(WorldSpec{Name: "mud", Host: "127.0.0.1", Port: g.port()}); err != nil {
				t.Fatal(err)
			}
			eventually(t, r, "greeting", func() bool { return r.has("mud|game|Welcome to the test game.") })
			if started {
				e.Exec("mud", `/lua echo("STARTED\n")`)
				eventually(t, r, "lua started", func() bool { return r.has("STARTED") })
			}
			dir := filepath.Join(t.TempDir(), "linkpkg")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			xml := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE MudletPackage>
<MudletPackage version="1.001"><ScriptPackage><Script isActive="yes" isFolder="no"><name>hello</name><script>
cecho("&lt;green&gt;plain hello\n")
echoLink("press me", [[send("linked")]], "a hint")
</script><eventHandlerList/></Script></ScriptPackage></MudletPackage>`
			if err := os.WriteFile(filepath.Join(dir, "linkpkg.xml"), []byte(xml), 0o644); err != nil {
				t.Fatal(err)
			}
			stop := make(chan struct{})
			go answerConsents(e, stop, make(chan PkgConsent, 4))
			defer close(stop)
			if msg, err := e.PackageLink("mud", dir); err != nil {
				t.Fatalf("link: %v (%s)\n%s", err, msg, r.dump())
			}
			eventually(t, r, "the link", func() bool { return linkSpans(r, "press me") > 0 })
			time.Sleep(50 * time.Millisecond)
			if n := linkSpans(r, "press me"); n != 1 {
				t.Errorf("the link shows %d times\n%s", n, r.dump())
			}
		})
	}
}

// The window learns which keys a world's Mudlet bindings take: MudletKeyBindings, and the
// "mudletkeys" event when a script binds or drops a key.
func TestMudletKeyBindingsEvent(t *testing.T) {
	g := newFakeGame(t)
	e, r := newMudletEngine(t)
	e.Exec("", "/set lua_mode=mudlet")
	if _, err := e.Connect(WorldSpec{Name: "mud", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("mud|game|Welcome to the test game.") })
	e.Exec("mud", `/lua tk = tempKey(mudlet.keymodifier.Control, mudlet.key.K, function() send("ctrl k") end)`)
	want := [2]int{'K', 0x04000000}
	if got := e.MudletKeyBindings("mud"); len(got) != 1 || got[0] != want {
		t.Fatalf("bindings %v", got)
	}
	last := func() []any {
		ev := r.named("mudletkeys")
		if len(ev) == 0 {
			return nil
		}
		m, _ := ev[len(ev)-1].(map[string]any)
		k, _ := m["keys"].([]any)
		return k
	}
	eventually(t, r, "mudletkeys event", func() bool { return len(last()) == 1 })
	if !e.MudletKey("mud", 'K', 0x04000000) {
		t.Error("the bound key was not taken")
	}
	eventually(t, r, "key ran", func() bool { return g.received("ctrl k") })
	e.Exec("mud", `/lua killKey(tk)`)
	eventually(t, r, "mudletkeys after killKey", func() bool { return last() != nil && len(last()) == 0 })
}

// Widget events of another owner are not the Mudlet layer's; a world without Mudlet mode has none.
func TestMudletRouting(t *testing.T) {
	e, _ := newMudletEngine(t)
	var took, other bool
	_ = e.Do(func() {
		took = e.mudletUIEvent("mudlet:nowhere", ui.Event{Callback: "label:x:click"})
		other = e.mudletUIEvent("js:pkg", ui.Event{})
	})
	if !took || other {
		t.Errorf("routing: mudlet owner %v, other owner %v", took, other)
	}
	if err := e.MudletLink("nowhere", "mudlet:1", 0); err == nil {
		t.Error("a link of a world without Mudlet mode ran")
	}
	if e.MudletKey("nowhere", 0x01000030, 0) {
		t.Error("a key went to a world without Mudlet mode")
	}
}

// MudletFile serves pictures of the world's Mudlet home and nothing outside it.
func TestMudletFile(t *testing.T) {
	e, _ := newMudletEngine(t)
	home := e.mudletHome("w")
	_ = os.MkdirAll(filepath.Join(home, "img"), 0o755)
	png := []byte("\x89PNG\r\n\x1a\nxx")
	_ = os.WriteFile(filepath.Join(home, "img", "a.png"), png, 0o644)
	_ = os.WriteFile(filepath.Join(home, "secret.txt"), []byte("no"), 0o644)
	for _, p := range []string{"img/a.png", "/profile/img/a.png", filepath.Join(home, "img", "a.png")} {
		if u, err := e.MudletFile("w", p); err != nil || !strings.HasPrefix(u, "data:image/png;base64,") {
			t.Errorf("%s: %v %q", p, err, u)
		}
	}
	outside := filepath.Join(t.TempDir(), "b.png")
	_ = os.WriteFile(outside, png, 0o644)
	for _, p := range []string{"secret.txt", "../../b.png", outside, "img/../../x.png"} {
		if _, err := e.MudletFile("w", p); err == nil {
			t.Errorf("%s was served", p)
		}
	}
}

// isMudletSync is isMudlet from outside the loop.
func (e *Engine) isMudletSync(world string) bool {
	on := false
	_ = e.Do(func() { on = e.isMudlet(world) })
	return on
}
