// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/trigger"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

type memStore map[string]json.RawMessage

func (m memStore) Get(k string) (json.RawMessage, error) { return m[k], nil }
func (m memStore) Set(k string, v json.RawMessage) error {
	if v == nil {
		delete(m, k)
	} else {
		m[k] = v
	}
	return nil
}

type stdRig struct {
	t     *testing.T
	r     *Runtime
	h     *fakeHost
	m     *wm.WM
	trees *ui.Trees
	store memStore
	last  string
	dir   string
}

func newStdRig(t *testing.T) *stdRig {
	h := newFakeHost()
	g := &stdRig{t: t, h: h, r: New(h, Options{Clock: h}), store: memStore{}, dir: t.TempDir()}
	g.trees = ui.NewTrees(ui.Options{})
	m, err := wm.New(wm.Options{Trees: g.trees, Session: "w"})
	if err != nil {
		t.Fatal(err)
	}
	g.m = m
	g.r.SetWM(func(string) *wm.WM { return m })
	t.Cleanup(g.r.Close)
	return g
}

func (g *stdRig) load(id string, allowed []string, src string) error {
	return g.r.LoadStd(PackageInfo{ID: id, Version: "1.0.0", World: "w", Dir: g.dir, Entry: "main.lua",
		Allowed: func(p string) bool { return slices.Contains(allowed, p) }, Storage: g.store,
		LastRun: func() string { return g.last }, SetLastRun: func(v string) { g.last = v }}, src)
}

func (g *stdRig) logs() string {
	var b strings.Builder
	for _, l := range g.h.logs {
		b.WriteString(l.text + "\n")
	}
	return b.String()
}

// Without "send" nothing a package has reaches the game: the core API, wpmu, gnext and TF.
func TestStdSendNeedsPermission(t *testing.T) {
	g := newStdRig(t)
	err := g.load("demo/quiet", nil, `
function start(api)
  local ok, err = pcall(function() api:send("a") end)
  api:log("info", "api " .. tostring(ok) .. " " .. tostring(err))
  local r, why = wpmu.send("b")
  api:log("info", "wpmu " .. tostring(r) .. " " .. tostring(why))
  api:log("info", "gnext " .. tostring((pcall(function() gnext:send("c") end))))
  api:log("info", "tf " .. tostring((wpmu.tf("/send d"))))
  api:log("info", "line " .. tostring((pcall(api.on, "line", function() end))))
  api:log("info", "input " .. tostring((pcall(wpmu.alias, {match = "x", fn = function() end}))))
  api:log("info", "panel " .. tostring((pcall(wpmu.ui.window, {id = "p", body = {type = "button", send = "e"}}))))
end`)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.h.sends) != 0 || len(g.h.tf) != 0 {
		t.Fatalf("sent %v %v", g.h.sends, g.h.tf)
	}
	for _, want := range []string{"api false", `needs the "send" permission`, "wpmu nil", "gnext false", "tf nil", "line false", "input false", "panel false"} {
		if !strings.Contains(g.logs(), want) {
			t.Errorf("missing %q in:\n%s", want, g.logs())
		}
	}
}

func TestStdCoreAPI(t *testing.T) {
	g := newStdRig(t)
	if err := os.WriteFile(filepath.Join(g.dir, "data.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/hosts", filepath.Join(g.dir, "out")); err != nil {
		t.Fatal(err)
	}
	src := `
return { start = function(api)
  for _, e in ipairs({"install", "upgrade", "enable", "disable", "remove"}) do
    api:on(e, function() api:log("info", "event " .. e) end)
  end
  api.log("info", "read " .. tostring(api.read("data.txt")) .. " " .. tostring(api:read("../x")) .. " " .. tostring(api:read("out")))
  api.storage.set("n", (api.storage:get("n") or 0) + 1)
  api:on("command", "hello", function(rest) api:send("said " .. rest) end)
  api:on("line", function(text) api:log("info", "saw " .. text) end)
  api:timer(100, function() api:log("info", "tick") end)
  local p = api:panel({x = 1, y = 2, w = 9000, h = 40, text = "<b>literal"})
  p.text("changed")
end }`
	if err := g.load("demo/core", []string{"send", "lines", "ui:commands"}, src); err != nil {
		t.Fatal(err)
	}
	if got := g.logs(); !strings.Contains(got, "read mine nil nil") || !strings.Contains(got, "event install") || !strings.Contains(got, "event enable") {
		t.Fatal(got)
	}
	if string(g.store["n"]) != "1" || g.last != "1.0.0" {
		t.Fatalf("storage %s, last %q", g.store["n"], g.last)
	}
	if !g.r.OnInput("w", "hello there") {
		t.Fatal("the command was not taken")
	}
	if len(g.h.sends) != 1 || g.h.sends[0] != (sent{"w", "said there"}) {
		t.Fatalf("sends %v", g.h.sends)
	}
	if n := len(g.m.Windows("pkg:demo/core")); n != 2 { // the console and the panel
		t.Fatalf("%d windows", n)
	}
	g.r.EndPackage("pkg:demo/core", true)
	g.r.Unload("pkg:demo/core")
	if got := g.logs(); !strings.Contains(got, "event disable") || !strings.Contains(got, "event remove") || g.last != "" {
		t.Fatal(g.last, got)
	}
	if n := len(g.m.Windows("pkg:demo/core")); n != 1 {
		t.Fatalf("%d windows after unload", n)
	}
	if g.r.OnInput("w", "hello again") {
		t.Fatal("the command outlived the package")
	}
	g.h.advance(time.Second)
	if strings.Contains(g.logs(), "tick") {
		t.Fatal("the timer outlived the package")
	}
}

// The primitives under cairn: a window with a callback, belonging to its package alone and gone
// with it.
func TestStdRawWindow(t *testing.T) {
	g := newStdRig(t)
	if err := g.load("demo/ui", nil, `
function start(api)
  local raw = wpmu.ui._raw
  local cb = raw.callback(function(e) api:log("info", "clicked " .. e.node) end)
  raw.wm.on(function(e) api:log("info", "wm " .. e.kind) end)
  local win = raw.wm.window({id = "mine", title = "Mine"}, {id = "root", widget = "stack", children = {
    {id = "b", widget = "button", props = {text = "GO"}, on = {click = {callback = cb}, show = {callback = cb}}},
    {id = "empty", widget = "stack", children = {}},
    {id = "l", widget = "list", props = {rows = {}, columns = {}}},
  }})
  raw.wm.patch(win.tree, {{op = "set_prop", node = "l", prop = "rows", value = {}}})
  raw.wm.data.set("a.b", 7)
  raw.wm.screen("extra")
  raw.wm.theme.extend("plain", "mytheme", {})
  api:log("info", "data " .. raw.wm.data.get("a.b") .. " windows " .. #raw.wm.info().windows .. " " .. table.concat(raw.expr.functions, ","))
end`); err != nil {
		t.Fatal(err, g.logs())
	}
	if !strings.Contains(g.logs(), "data 7 windows 2") {
		t.Fatal(g.logs())
	}
	var tree string
	for _, w := range g.m.Windows("") {
		if w.Spec.ID == "mine" {
			tree = w.Tree
			if w.Owner != "pkg:demo/ui" {
				t.Fatalf("owner %q", w.Owner)
			}
		}
	}
	if err := g.trees.Emit(tree, "b", "click", nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(g.logs(), "clicked b") {
		t.Fatal(g.logs())
	}
	if err := g.load("demo/other", nil, `
function start(api)
  local ok = pcall(wpmu.ui._raw.wm.op, "mine", "close")
  api:log("info", "other may close: " .. tostring(ok))
end`); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(g.logs(), "other may close: false") {
		t.Fatal(g.logs())
	}
	g.r.Unload("pkg:demo/ui")
	if _, ok := g.m.ThemeByName("mytheme"); ok {
		t.Error("the theme stayed")
	}
	for _, s := range g.m.Screens() {
		if s.Name == "extra" {
			t.Error("the screen stayed")
		}
	}
	for _, w := range g.m.Windows("") {
		if w.Spec.ID == "mine" {
			t.Error("the window stayed")
		}
	}
}

// Compiled art: the engine reads the package's .mudart, the frame goes on a canvas, a click on it
// reaches the callback; nothing outside the package is read.
func TestStdMudartCanvas(t *testing.T) {
	g := newStdRig(t)
	art := `{"format":1,"viewBox":[0,0,10,10],"layers":[
	  {"id":"a","box":[0,0,10,10],"svg":"<text fill=\"{{fill}}\">{{text}}</text>","slots":{"fill":"red","text":"x"}},
	  {"id":"p","box":[0,0,5,5],"png":"p.png"}]}`
	for name, body := range map[string]string{"a.mudart": art, "p.png": "PNG"} {
		if err := os.WriteFile(filepath.Join(g.dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.load("demo/art", nil, `
function start(api)
  local raw = wpmu.ui._raw
  local f = raw.mudart.frame("a.mudart", {parts = {a = {text = "<hi>"}}, rows = {}, hits = {a = {value = "v"}}})
  api:log("info", "draws " .. tostring(raw.canvas()) .. " layers " .. #f.layers .. " " .. f.layers[1].svg .. " " .. f.layers[2].png)
  api:log("info", "outside " .. tostring((pcall(raw.mudart.frame, "../a.mudart"))))
  local cb = raw.callback(function(e) api:log("info", "hit " .. e.value.ref) end)
  local win = raw.wm.window({id = "art"}, {id = "c", widget = "canvas", on = {hit = {callback = cb}},
    props = {viewBox = f.viewBox, layers = f.layers, hits = f.hits, boxes = f.boxes, alt = "art"}})
  raw.wm.patch(win.tree, {{op = "set_prop", node = "c", prop = "hits", value = {}}})
end`); err != nil {
		t.Fatal(err, g.logs())
	}
	for _, want := range []string{"draws false", "layers 2", `<text fill="red">&lt;hi&gt;</text>`, "data:image/png;base64,UE5H", "outside false"} {
		if !strings.Contains(g.logs(), want) {
			t.Errorf("missing %q in:\n%s", want, g.logs())
		}
	}
	for _, w := range g.m.Windows("") {
		if w.Spec.ID == "art" {
			if err := g.trees.Emit(w.Tree, "c", "hit", map[string]any{"ref": "a"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !strings.Contains(g.logs(), "hit a") {
		t.Fatal(g.logs())
	}
}

// Compiled art 0.2 through the host functions: states, a played animation, the package's font read
// for the canvas and nothing outside the package.
func TestStdMudartStates(t *testing.T) {
	g := newStdRig(t)
	art := `{"format":1,"viewBox":[0,0,10,10],"fonts":[{"family":"F","file":"f.woff2"}],
	  "layers":[{"id":"a","tags":["t"],"box":[0,0,10,10],"svg":"<rect fill=\"{{fill}}\"/>","slots":{"fill":"#000"}}],
	  "states":{"on":{"tag:t":{"fill":"#f00"}}},
	  "animations":[{"id":"fade","target":"a","slot":"opacity","keys":[[0,0],[100,1]]}]}`
	for name, body := range map[string]string{"a.mudart": art, "f.woff2": "wOF2....", "no.woff2": "<html>"} {
		if err := os.WriteFile(filepath.Join(g.dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.load("demo/art2", nil, `
function start(api)
  local raw = wpmu.ui._raw
  local i = raw.mudart.info("a.mudart")
  api:log("info", "info " .. i.states[1] .. " " .. i.tags[1] .. " " .. i.animations[1].id)
  local f = raw.mudart.frame("a.mudart", {states = {"on"}, animations = {{id = "fade", play = 1}}})
  api:log("info", "frame " .. f.layers[1].svg .. " run " .. f.layers[1].anim.tracks[1].run .. " " .. f.fonts[1].file)
  api:log("info", "cleared " .. raw.mudart.frame("a.mudart", {states = {}}).layers[1].svg)
  local fonts = {f.fonts[1], {family = "G", file = "../a.mudart"}, {family = "H", file = "no.woff2"}, {family = "I", src = "http://x/"}}
  raw.wm.window({id = "art2"}, {id = "c", widget = "canvas", props = {viewBox = f.viewBox, layers = f.layers, fonts = fonts}})
end`); err != nil {
		t.Fatal(err, g.logs())
	}
	for _, want := range []string{"info on t fade", `fill="#f00"`, "run 1 f.woff2", `cleared <svg`, `fill="#000"`} {
		if !strings.Contains(g.logs(), want) {
			t.Errorf("missing %q in:\n%s", want, g.logs())
		}
	}
	for _, w := range g.m.Windows("") {
		if w.Spec.ID != "art2" {
			continue
		}
		tree, ok := g.trees.Tree(w.Tree)
		if !ok {
			t.Fatal("no tree")
		}
		b, _ := json.Marshal(tree)
		out := string(b)
		if !strings.Contains(out, "data:font/woff2;base64,d09GMi4uLi4=") || strings.Count(out, "data:font/") != 1 ||
			strings.Contains(out, "http://x/") || strings.Contains(out, "no.woff2") {
			t.Error(out)
		}
		return
	}
	t.Fatal("no window")
}

// An installed package's effect plays on an ordinary widget of its own window.
func TestStdEffectOnAnOrdinaryNode(t *testing.T) {
	g := newStdRig(t)
	if err := g.load("demo/fx", nil, `
function start(api)
  local raw = wpmu.ui._raw
  raw.wm.window({id = "fx"}, {id = "lamp", widget = "label", props = {text = "x"}})
  raw.anim.effect("lamp", "pulse", {period = 1000})
end`); err != nil {
		t.Fatal(err, g.logs())
	}
	for _, w := range g.m.Windows("") {
		if w.Spec.ID == "fx" {
			s, _ := g.trees.Tree(w.Tree)
			if b, _ := json.Marshal(s.Root); !strings.Contains(string(b), `"effect":{"level":0,"name":"pulse"`) {
				t.Fatalf("not drawn: %s", b)
			}
			return
		}
	}
	t.Fatal("no window", g.logs())
}

// A first-use "input" puts the question and registers a listener that hears nothing until the
// answer is yes; a quiet read needs "send" as well as "lines".
func TestStdInputAskedAtFirstUse(t *testing.T) {
	g := newStdRig(t)
	allowed, asks := []string{"lines"}, 0
	err := g.r.LoadStd(PackageInfo{ID: "dev/demo/ear", Version: "1.0.0", World: "w", Dir: g.dir, Entry: "main.lua",
		Allowed: func(p string) bool { return slices.Contains(allowed, p) },
		Ask:     func(p string) bool { asks++; return p == "input" }}, `
function start(api)
  api:on("input", function(text) api:log("info", "heard " .. text) end)
  wpmu.alias({match = "^hi$", fn = function() api:log("info", "alias ran") end})
  local lines, why = wpmu.session.capture({"look"})
  api:log("info", "capture " .. tostring(lines) .. " " .. tostring(why))
end`)
	if err != nil {
		t.Fatal(err)
	}
	if asks == 0 || !strings.Contains(g.logs(), `capture nil dev/demo/ear needs the "send" permission`) {
		t.Fatalf("asks %d:\n%s", asks, g.logs())
	}
	if g.r.OnInput("w", "hi") || strings.Contains(g.logs(), "heard") || strings.Contains(g.logs(), "alias ran") {
		t.Fatalf("delivered before the answer:\n%s", g.logs())
	}
	allowed = []string{"input"}
	g.r.OnInput("w", "hi")
	if !strings.Contains(g.logs(), "heard hi") && !strings.Contains(g.logs(), "alias ran") {
		t.Fatalf("not delivered after the yes:\n%s", g.logs())
	}
}

// The standard's "input" does not allow sending: that takes "send" (document II, section 3).
func TestStdInputAloneCannotSend(t *testing.T) {
	g := newStdRig(t)
	if err := g.load("demo/typed", []string{"input"}, `
function start(api)
  api:log("info", "api " .. tostring((pcall(api.send, api, "a"))))
  api:log("info", "wpmu " .. tostring((wpmu.send("b"))))
end`); err != nil {
		t.Fatal(err)
	}
	if len(g.h.sends) != 0 || !strings.Contains(g.logs(), "api false") || !strings.Contains(g.logs(), "wpmu nil") {
		t.Fatalf("sent %v\n%s", g.h.sends, g.logs())
	}
}

// A password entry reaches no package's input stage (Lua), and goes to the game as typed.
func TestSecretLinesReachNoHandler(t *testing.T) {
	g := newStdRig(t)
	if err := g.load("demo/logger", []string{"input"}, `
function start(api)
  api:on("input", function(text) api:log("info", "input " .. text) end)
  wpmu.alias({match = "(.*)", fn = function(m) api:log("info", "alias " .. tostring(m[0])); return false end})
end`); err != nil {
		t.Fatal(err)
	}
	reg := trigger.New(trigger.Options{})
	if err := reg.RegisterMatcher(oneRuntime{g.r}); err != nil {
		t.Fatal(err)
	}
	reg.Secret = func(_, text string) bool { return trigger.SecretLine(text, nil) }
	if got, ok := reg.AtSend("w", "w", "connect Bob hunter2"); !ok || got != "connect Bob hunter2" || strings.Contains(g.logs(), "hunter2") {
		t.Fatalf("%q %v %s", got, ok, g.logs())
	}
	reg.AtSend("w", "w", "look")
	if !strings.Contains(g.logs(), "look") {
		t.Fatalf("the rig hears nothing: %s", g.logs())
	}
}

// oneRuntime is the registry's Lua stage over a single runtime.
type oneRuntime struct{ r *Runtime }

func (o oneRuntime) Lang() string                                      { return trigger.LangLua }
func (o oneRuntime) Compile(trigger.Pattern) (trigger.Compiled, error) { return nil, nil }

func (o oneRuntime) Dispatch(kind trigger.Kind, _ []*trigger.Def, c *trigger.Context) bool {
	if kind == trigger.Alias && c.Input != nil && o.r.OnInput(c.World, *c.Input) {
		*c.Input = ""
		return true
	}
	return false
}
