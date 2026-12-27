// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package headless

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/ui"
)

type rec struct {
	mu      sync.Mutex
	reports []Report
	events  []string
}

func (r *rec) report(x Report) {
	r.mu.Lock()
	r.reports = append(r.reports, x)
	r.mu.Unlock()
}

func (r *rec) Emit(name string, data any) {
	b, err := json.Marshal(data)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		name += " " + err.Error()
	}
	r.events = append(r.events, name+" "+string(b))
}

// take returns the reports since the last take, as "send x" or "log level text".
func (r *rec) take() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, x := range r.reports {
		out = append(out, strings.Join(strings.Fields(x.Kind+" "+x.Level+" "+x.Text), " "))
	}
	r.reports = nil
	return out
}

func (r *rec) waitEvent(t *testing.T, part string) {
	t.Helper()
	for range 200 {
		r.mu.Lock()
		ok := slices.ContainsFunc(r.events, func(e string) bool { return strings.Contains(e, part) })
		r.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no event with %q:\n%s", part, strings.Join(r.events, "\n"))
}

func newHost(t *testing.T) (*Host, *rec) {
	t.Helper()
	r := &rec{}
	h, err := New(Options{Emit: r, Report: r.report})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	return h, r
}

func folder(t *testing.T, version string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files[ManifestName] = `{"format":1,"id":"dev/demo/widget","kind":"world","version":"` + version + `","title":"W",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"permissions":[{"name":"send"},{"name":"lines"},{"name":"input"},{"name":"ui:commands"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1},{"lang":"js","file":"main.js","priority":2}]}`
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const luaWidget = `
return { start = function(api)
  for _, e in ipairs({"install", "enable", "disable", "remove"}) do
    api:on(e, function() api:log("info", "event " .. e) end)
  end
  api:on("upgrade", function(v) api:log("info", "upgrade " .. v.from .. " " .. v.to) end)
  api:on("connect", function() api:log("info", "connected") end)
  api:on("disconnect", function() api:log("info", "disconnected") end)
  api:log("info", "read " .. api:read("data.txt") .. " " .. #api:read("bin.dat") .. " " .. tostring(api:read("../x")) .. " " .. tostring(api:read("nothing")))
  api.storage:set("n", (api.storage:get("n") or 0) + 1)
  api.storage:set("o", {a = "b"})
  api.storage:delete("gone")
  api:log("info", "storage " .. api.storage:get("n") .. " " .. api.storage:get("o").a .. " " .. tostring(api.storage:get("gone")))
  api:on("command", "hello", function(rest) api:send("said " .. rest) end)
  api:on("input", function(text)
    if text == "drop" then return false end
    if text == "swap" then return "swapped" end
  end)
  api:on("line", function(text) api:log("info", "saw " .. text) end)
  api:on("prompt", function(text) api:log("info", "prompt " .. text) end)
  local bad = 0
  api:on("line", function() bad = bad + 1 api:log("info", "bad " .. bad) error("boom") end)
  local gone = api:on("line", function() api:log("info", "removed listener ran") end)
  api:off(gone)
  api:log("info", "short timer " .. tostring((pcall(function() api:timer(10, function() end) end))))
  api:timer(60, function() api:log("info", "tick") end)
  api:timer(5000, function() api:log("info", "late tick") end)
  local p = api:panel({x = 1, y = 2, w = 9000, h = 40, text = "<b>literal"})
  p.text("panel changed")
  api:log("info", "data " .. tostring(api:data("Char.Vitals")))
  api:send("from-start")
  api:send("verb", {})
  local raw = wpmu.ui._raw
  local cb = raw.callback(function(e) api:log("info", "clicked " .. e.node) api:send("clicked") end)
  raw.wm.window({id = "mine", title = "Mine"}, {id = "root", widget = "stack", children = {
    {id = "b", widget = "button", props = {text = "GO"}, on = {click = {callback = cb}}},
    {id = "c", widget = "button", props = {text = "REST"}, on = {click = {command = "rest"}}},
  }})
end }`

const jsWidget = `
export function start(api) {
  for (const e of ["install", "enable", "disable", "remove"]) api.on(e, () => api.log("info", "event " + e));
  api.on("upgrade", (v) => api.log("info", "upgrade " + v.from + " " + v.to));
  api.on("connect", () => api.log("info", "connected"));
  api.on("disconnect", () => api.log("info", "disconnected"));
  const show = (v) => v === null ? "nil" : v;
  api.log("info", "read " + api.read("data.txt") + " " + api.read("bin.dat").length + " " + show(api.read("../x")) + " " + show(api.read("nothing")));
  api.storage.set("n", (api.storage.get("n") || 0) + 1);
  api.storage.set("o", { a: "b" });
  api.storage.delete("gone");
  api.log("info", "storage " + api.storage.get("n") + " " + api.storage.get("o").a + " " + show(api.storage.get("gone")));
  api.on("command", "hello", (rest) => api.send("said " + rest));
  api.on("input", (text) => {
    if (text === "drop") return false;
    if (text === "swap") return "swapped";
  });
  api.on("line", (text) => api.log("info", "saw " + text));
  api.on("prompt", (text) => api.log("info", "prompt " + text));
  let bad = 0;
  api.on("line", () => { bad++; api.log("info", "bad " + bad); throw new Error("boom"); });
  const gone = api.on("line", () => api.log("info", "removed listener ran"));
  api.off(gone);
  let short = true;
  try { api.timer(10, () => {}); } catch (e) { short = false; }
  api.log("info", "short timer " + short);
  api.timer(60, () => api.log("info", "tick"));
  api.timer(5000, () => api.log("info", "late tick"));
  const p = api.panel({ x: 1, y: 2, w: 9000, h: 40, text: "<b>literal" });
  p.text("panel changed");
  api.log("info", "data " + show(api.data("Char.Vitals")));
  api.send("from-start");
  api.send("verb", {});
  const raw = wpmu.ui._raw;
  const cb = raw.callback((e) => { api.log("info", "clicked " + e.node); api.send("clicked"); });
  raw.wm.window({ id: "mine", title: "Mine" }, { id: "root", widget: "stack", children: [
    { id: "b", widget: "button", props: { text: "GO" }, on: { click: { callback: cb } } },
    { id: "c", widget: "button", props: { text: "REST" }, on: { click: { command: "rest" } } },
  ] });
}`

// run drives the widget and returns everything it reported, errors reduced to a mark: their text
// is each language's own.
func run(t *testing.T, lang string) []string {
	h, r := newHost(t)
	files := func() map[string]string {
		return map[string]string{"main.lua": luaWidget, "main.js": jsWidget, "data.txt": "mine", "bin.dat": "\xff\x00\xfe"}
	}
	info, err := h.Load(Spec{Dir: folder(t, "1.0.0", files()), Lang: lang})
	if err != nil {
		t.Fatal(lang, err, r.take())
	}
	if info.Lang != lang || info.ID != "dev/demo/widget" {
		t.Fatalf("%+v", info)
	}
	var out []string
	take := func(step string) {
		out = append(out, "-- "+step)
		for _, s := range r.take() {
			if strings.HasPrefix(s, "log error") {
				// an error may be reported in more lines than one
				if s = "log error"; out[len(out)-1] == s {
					continue
				}
			}
			out = append(out, s)
		}
	}
	take("load")
	r.waitEvent(t, "panel changed")
	// the script makes the window just after its panel text changes: under load the first read of
	// the head's model can come before it, so wait for it (a few seconds at most)
	var tree string
	var snap ui.Snapshot
	for deadline := time.Now().Add(5 * time.Second); tree == ""; {
		snap, _ = h.Head().Model()
		for _, ts := range snap.Trees {
			if ts.Surface.Title == "Mine" {
				tree = ts.ID
			}
		}
		if tree == "" {
			if time.Now().After(deadline) {
				t.Fatalf("%s: the window is not in the head's model: %+v", lang, snap.Trees)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	time.Sleep(200 * time.Millisecond)
	take("timer")
	send := func(m Message) {
		if err := h.Handle(m); err != nil {
			t.Fatal(lang, err)
		}
	}
	send(Message{Type: MsgConnect})
	send(Message{Type: MsgDisconnect})
	take("connection")
	for i := range 4 {
		send(Message{Type: MsgGameLine, Text: "line" + string(rune('1'+i))})
	}
	send(Message{Type: MsgGameLine, Text: ">", Prompt: true})
	take("lines")
	r.waitEvent(t, "line4")
	for _, s := range []string{"hello there friend", "hello", "drop", "swap", "look"} {
		if err := h.Line(s); err != nil {
			t.Fatal(err)
		}
	}
	take("typed")
	for _, node := range []ui.NodeID{"b", "c"} {
		if err := h.Activate(gui.Activation{Tree: tree, Node: string(node), Event: "click"}); err != nil {
			t.Fatal(err)
		}
	}
	take("clicks")
	if err := h.Resize(60, 20); err != nil {
		t.Fatal(err)
	}
	r.waitEvent(t, `"w":60`)
	// a new version in the same Host: disable, upgrade, the storage kept
	if _, err := h.Load(Spec{Dir: folder(t, "2.0.0", files()), Lang: lang}); err != nil {
		t.Fatal(err)
	}
	take("upgrade")
	if err := h.Unload(true); err != nil {
		t.Fatal(err)
	}
	take("remove")
	for _, w := range h.wm.Windows("") {
		if w.Owner != "engine" {
			t.Errorf("%s: a window stayed: %s", lang, w.Spec.ID)
		}
	}
	// nothing of it hears anything any more
	send(Message{Type: MsgConnect})
	send(Message{Type: MsgGameLine, Text: "after"})
	_ = h.Line("hello again")
	_ = h.Line("drop")
	take("after")
	// without permissions nothing reaches the game or reads it
	if _, err := h.Load(Spec{Dir: folder(t, "1.0.0", map[string]string{"main.lua": luaDenied, "main.js": jsDenied}), Lang: lang, Allow: []string{}}); err != nil {
		t.Fatal(lang, err, r.take())
	}
	take("denied")
	return out
}

const luaDenied = `
function start(api)
  local try = function(name, f) api:log("info", name .. " " .. tostring((pcall(f)))) end
  try("send", function() api:send("a") end)
  try("line", function() api:on("line", function() end) end)
  try("input", function() api:on("input", function() end) end)
  try("command", function() api:on("command", "x", function() end) end)
  try("gnext", function() gnext:send("c") end)
  local window = wpmu.ui._raw.wm.window({id = "w"}, {id = "c", widget = "button", props = {text = "G"}, on = {click = {command = "rest"}}})
end`

const jsDenied = `
export function start(api) {
  const attempt = (name, f) => { let ok = true; try { f(); } catch (e) { ok = false; } api.log("info", name + " " + ok); };
  attempt("send", () => api.send("a"));
  attempt("line", () => api.on("line", () => {}));
  attempt("input", () => api.on("input", () => {}));
  attempt("command", () => api.on("command", "x", () => {}));
  attempt("gnext", () => gnext.send("c"));
  wpmu.ui._raw.wm.window({ id: "w" }, { id: "c", widget: "button", props: { text: "G" }, on: { click: { command: "rest" } } });
}`

func TestLuaAndJavaScriptBehaveAlike(t *testing.T) {
	lua, js := run(t, "lua"), run(t, "js")
	if !slices.Equal(lua, js) {
		t.Errorf("they differ.\nlua:\n%s\n\njs:\n%s", strings.Join(lua, "\n"), strings.Join(js, "\n"))
	}
	all := "\n" + strings.Join(lua, "\n") + "\n"
	for _, want := range []string{
		"log info read mine 3 nil nil", "log info storage 1 b nil", "log info event install", "log info event enable",
		"log info short timer false", "log info data nil", "send from-start", "send verb", "log info tick",
		"log info connected", "log info disconnected", "log info saw line1", "log info bad 3", "log info prompt >",
		"send said there friend", "\nsend said\n", "send swapped", "send look", "log info clicked b", "send clicked", "send rest",
		"log info event disable", "log info upgrade 1.0.0 2.0.0", "log info storage 2 b nil", "log info event remove",
		"Core.Supports.Set [\"Char 1\",\"Room 1\",\"Comm 1\",\"Core 1\",\"Group 1\",\"Client.Media 1\"]\nsend hello again\nsend drop\n", "log info send false", "log info line false", "log info input false",
		"log info command false", "log info gnext false",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	for _, not := range []string{"bad 4", "late tick", "removed listener ran", "send drop\nsend swap"} {
		if strings.Contains(all[:strings.Index(all, "-- after")], not) {
			t.Errorf("unexpected %q", not)
		}
	}
}

func TestFailedLoadLeavesNothing(t *testing.T) {
	for _, lang := range []string{"lua", "js"} {
		h, r := newHost(t)
		dir := folder(t, "1.0.0", map[string]string{
			"main.lua": `function start(api) api:panel({text = "x"}) error("no") end`,
			"main.js":  `export function start(api) { api.panel({ text: "x" }); throw new Error("no"); }`,
		})
		if _, err := h.Load(Spec{Dir: dir, Lang: lang}); err == nil {
			t.Fatal(lang, "loaded", r.take())
		}
		for _, w := range h.wm.Windows("") {
			if w.Owner != "engine" {
				t.Errorf("%s: a window stayed: %s", lang, w.Spec.ID)
			}
		}
		h.Close()
		if err := h.Line("x"); err == nil {
			t.Error("a closed host took input")
		}
	}
}
