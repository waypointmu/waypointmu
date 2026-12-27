// SPDX-License-Identifier: GPL-3.0-or-later

package headless

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/waypointmu/gplus"
)

const lampArt = `{"format":1,"viewBox":[0,0,10,10],"layers":[
 {"id":"band","box":[0,0,10,10],"svg":"<rect width='10' height='10' fill='{{fill}}'/>","slots":{"fill":{"default":"#000"}}}]}`

func packDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func manifest(id, kind, lang, extra string) string {
	entries := ""
	if lang != "" {
		entries = `"entries":[{"lang":"` + lang + `","file":"main.` + lang + `","priority":1}],`
	}
	return `{"format":1,"id":"` + id + `","kind":"` + kind + `","version":"1.2.0","title":"t","scope":"world",
	  "targets":[{"platform":"gnext","versions":"1","features":["GNext.Layout","linked"],"sandbox":"enforced"}],
	  ` + entries + extra + `"profiles":{"gmcp-plus":{"file":"gmcp.xml"}}}`
}

const needsBasic = `"requires":[{"id":"dev/trek/basic","version":"^1.0"}],`

var baseScripts = map[string]string{
	"lua": `local gn
function start(api)
  gn = api
  api.storage:set("owner", "basic")
  api:publish("Helm", { speed = 4 })
  api:on("data", "UI", function(doc)
    if doc.target then api:log("info", "base saw target " .. doc.target) end
    if doc.faster then api:publish("Helm", { speed = 9 }) end
  end)
end
function headingText(data) return "course " .. tostring((data.Helm or {}).speed) end
function lampColor(data, ctx) return "@color.accent" end
function salute(who) gn:send("say.salute", { who = who }); return "saluted " .. tostring(who) end
function speedChanged(node, c) gn:log("info", "base on-change " .. node .. " " .. c.from .. ">" .. c.to) end
function bumpArgs(data, event) return { by = data.Helm.speed, from = event.id } end
function stored() return gn.storage:get("owner") end
`,
	"js": `let gn;
export function start(api) {
  gn = api;
  api.storage.set("owner", "basic");
  api.publish("Helm", { speed: 4 });
  api.on("data", "UI", (doc) => {
    if (doc.target) api.log("info", "base saw target " + doc.target);
    if (doc.faster) api.publish("Helm", { speed: 9 });
  });
}
export function headingText(data) { return "course " + (data.Helm || {}).speed; }
export function lampColor() { return "@color.accent"; }
export function salute(who) { gn.send("say.salute", { who: who }); return "saluted " + who; }
export function speedChanged(node, c) { gn.log("info", "base on-change " + node + " " + c.from + ">" + c.to); }
export function bumpArgs(data, event) { return { by: data.Helm.speed, from: event.id }; }
export function stored() { return gn.storage.get("owner"); }
function hidden() { return "not exported"; }
`,
}

var lookScripts = map[string]string{
	"lua": `local basic = require("@dev/trek/basic")
local format = require("@dev/trek/basic/format")
function start(api)
  local n = (api.storage:get("starts") or 0) + 1
  api.storage:set("starts", n)
  api:log("info", "klingon start " .. n .. " speed " .. tostring((api:data("Helm") or {}).speed))
  api:log("info", basic.salute("worf"))
  api:log("info", "copy " .. format.shout("qapla"))
  api:log("info", "has start " .. tostring(basic.start ~= nil) .. " require " .. tostring(basic.require ~= nil) .. " hidden " .. tostring(basic.hidden ~= nil))
  api:log("info", "own send " .. tostring(pcall(function() assert(api:send("say.own", {})) end)))
  api:log("info", "function argument " .. tostring((pcall(basic.salute, function() end))))
  api:log("info", "own storage " .. tostring(api.storage:get("owner")) .. " theirs " .. tostring(basic.stored()))
  api:publish("Clan", { n = n })
end
function warcry() return "Qapla!" end
`,
	"js": `import basic, { salute } from "@dev/trek/basic";
import { shout } from "@dev/trek/basic/format";
export function start(api) {
  const n = (api.storage.get("starts") || 0) + 1;
  api.storage.set("starts", n);
  api.log("info", "klingon start " + n + " speed " + (api.data("Helm") || {}).speed);
  api.log("info", salute("worf"));
  api.log("info", "copy " + shout("qapla"));
  api.log("info", "has start " + ("start" in basic) + " require " + ("require" in basic) + " hidden " + ("hidden" in basic));
  let own = true; try { api.send("say.own", {}); } catch (e) { own = false; }
  api.log("info", "own send " + own);
  let fn = true; try { salute(() => 1); } catch (e) { fn = false; }
  api.log("info", "function argument " + fn);
  api.log("info", "own storage " + (api.storage.get("owner") || "nil") + " theirs " + basic.stored());
  api.publish("Clan", { n: n });
}
export function warcry() { return "Qapla!"; }
`,
}

func basicPack(t *testing.T, lang string) string {
	return packDir(t, map[string]string{
		"mudpackage.json": manifest("dev/trek/basic", "world", lang, `"permissions":[{"name":"send","reason":"r"}],`),
		"main." + lang:    baseScripts[lang],
		"format.lua":      `return { shout = function(s) return string.upper(s) end }`,
		"format.js":       `export function shout(s) { return s.toUpperCase(); }`,
		"gmcp.xml": `<gmcp><subscribe pkg="Ship.Status"/><widget-defs file="defs.xml"/>
		  <routes><route kind="ship" view="frame" region="chrome"/><route kind="console" view="helm"/>
		    <route kind="console" view="log"/></routes>
		  <views><view name="frame"><layout file="frame.xml" requires=""/></view>
		    <view name="helm" reads="Ship.Status"><layout file="helm.xml" requires="linked"/></view>
		    <view name="log"><layout file="log.xml" requires=""/></view></views></gmcp>`,
		"frame.xml": `<layout id="frame" version="1"><tokens><token name="color.accent" value="#0000ff"/><token name="color.back" value="#000000"/></tokens>
		  <screen id="frame"><slot region="main"/><textport/></screen></layout>`,
		"helm.xml": `<layout id="helm" version="1"><screen id="helm" title="Helm"><label id="title" text="base helm"/></screen></layout>`,
		"log.xml":  `<layout id="log" version="1"><screen id="log" title="Ship log"><label id="title" text="base log"/></screen></layout>`,
		"defs.xml": `<widget-defs><widget-def id="trek.lamp" fallback="label"><art src="lamp.mudart"/><prop name="value"/>
		  <part ref="band" fill="{fn:lampColor}"/></widget-def></widget-defs>`,
		"lamp.mudart": lampArt,
	})
}

func klingonPack(t *testing.T, lang string) string {
	return packDir(t, map[string]string{
		"mudpackage.json": manifest("dev/trek/klingon", "world", lang, needsBasic),
		"main." + lang:    lookScripts[lang],
		"gmcp.xml": `<gmcp><look id="klingon" title="Klingon"/><routes><route kind="console" view="helm"/></routes>
		  <views><view name="helm" reads="Ship.Status"><layout file="helm.xml" requires="linked"/></view></views></gmcp>`,
		"helm.xml": `<layout id="khelm" version="1"><tokens><token name="color.back" value="#330000"/></tokens><screen id="helm" title="Bridge">
		  <label id="title" text="KLINGON helm"/>
		  <label id="speed" text="{@Helm:speed}" on-change="speedChanged"/>
		  <label id="course" text="{fn:headingText}"/>
		  <label id="cry" text="{fn:warcry}"/>
		  <label id="accent" text="@color.accent"/>
		  <label id="back" text="@color.back"/>
		  <label id="builtin" text="{fn:require}"/>
		  <label id="start" text="{fn:start}"/>
		  <trek.lamp id="lamp" value="1"/>
		  <button id="go" text="Go"><on event="click" cmd="helm.bump" args="{fn:bumpArgs}"/></button>
		  <button id="aim" text="Aim"><on event="click" set="UI:target" to="t1"/></button>
		  <button id="faster" text="Faster"><on event="click" set="UI:faster" to="yes"/></button>
		  <button id="log" text="Log"><on event="click" show="log"/></button>
		  <label id="nav" text="{@Nav:views.1.title}"/>
		</screen></layout>`,
	})
}

func romulanSkin(t *testing.T) string {
	return packDir(t, map[string]string{
		"mudpackage.json": manifest("dev/trek/romulan", "skin", "", needsBasic),
		"gmcp.xml": `<gmcp><look id="romulan" title="Romulan"/><routes><route kind="console" view="helm"/></routes>
		  <views><view name="helm"><layout file="helm.xml" requires=""/></view></views></gmcp>`,
		"helm.xml": `<layout id="rhelm" version="1"><screen id="helm"><label id="title" text="ROMULAN helm"/>
		  <label id="course" text="{fn:headingText}"/><label id="speed" text="{@Helm:speed}"/></screen></layout>`,
	})
}

func TestLinkedPackages(t *testing.T) {
	for _, langs := range [][2]string{{"lua", "lua"}, {"js", "js"}, {"lua", "js"}, {"js", "lua"}} {
		t.Run(langs[0]+" base "+langs[1]+" look", func(t *testing.T) { linkedRun(t, langs[0], langs[1]) })
	}
}

func linkedRun(t *testing.T, baseLang, lookLang string) {
	var mu sync.Mutex
	var reports []string
	h, err := New(Options{Emit: discard{}, Report: func(r Report) {
		mu.Lock()
		defer mu.Unlock()
		reports = append(reports, r.Kind+" "+r.Package+": "+r.Text)
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	said := func(sub string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, r := range reports {
			if strings.Contains(r, sub) {
				n++
			}
		}
		return n
	}
	all := func() string {
		mu.Lock()
		defer mu.Unlock()
		return strings.Join(reports, "\n")
	}
	info, err := h.Load(Spec{Dir: klingonPack(t, lookLang), Allow: []string{},
		With: []Spec{{Dir: basicPack(t, baseLang)}, {Dir: romulanSkin(t)}}})
	if err != nil {
		if strings.Contains(err.Error(), "JavaScript") {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	if !slices.Equal(info.Linked, []string{"dev/trek/basic"}) || info.Look != "klingon" {
		t.Fatalf("info %+v", info)
	}
	send := func(m Message) {
		t.Helper()
		if err := h.Handle(m); err != nil {
			t.Fatal(err, "\n", all())
		}
	}
	place := func(theme string) {
		t.Helper()
		send(Message{Type: MsgGMCP, Name: "Player.Place", Data: json.RawMessage(
			`{"places":[{"kind":"ship","id":"bk","theme":"` + theme + `"},{"kind":"console","id":"helm"}]}`)})
	}
	var model *gplus.Model
	texts := func() map[string]any {
		t.Helper()
		out := map[string]any{}
		if err := h.Presented(func(w *gplus.World) {
			model = w.Model()
			var walk func(l []*gplus.Node)
			walk = func(l []*gplus.Node) {
				for _, n := range l {
					out[n.ID] = n.Props["text"]
					if n.Drawing != nil {
						out[n.ID] = n.Drawing
					}
					walk(n.Children)
					if n.Slot != nil {
						walk(n.Slot.Nodes)
					}
				}
			}
			for _, s := range model.Screens {
				walk(s.Nodes)
			}
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	click := func(id string) {
		t.Helper()
		send(Message{Type: MsgLayout, Layout: &gplus.Event{Target: id, Event: "click"}})
	}

	// no theme: the base's screens, and the look package's code does not run
	place("")
	if got := texts(); got["main/title"] != "base helm" || said("klingon start") != 0 {
		t.Fatal("plain:", got, all())
	}

	// the klingon ship: its screens, its code, the base's data, widgets, functions and colours
	place("klingon")
	got := texts()
	for id, want := range map[string]any{"main/title": "KLINGON helm", "main/speed": "4", "main/course": "course 4",
		"main/cry": "Qapla!", "main/accent": "#0000ff", "main/back": "#330000", "main/builtin": nil, "main/start": nil,
		"main/nav": "Ship log"} {
		w := want
		if w == nil {
			w = ""
		}
		if g := got[id]; g != w && !(want == nil && g == nil) {
			t.Errorf("%s = %#v, want %#v", id, g, want)
		}
	}
	lamp, ok := got["main/lamp"].(*gplus.Drawing)
	if !ok || lamp.Package != "dev/trek/basic" {
		t.Fatalf("the base's widget: %#v", got["main/lamp"])
	}
	if f := lamp.State.Parts.(map[string]any)["band"].(map[string]any)["fill"]; f != "#0000ff" {
		t.Error("the base's definition function and token:", f)
	}
	var nav []string
	for _, n := range model.Nav {
		nav = append(nav, n.Package+" "+n.Name)
	}
	if want := []string{"dev/trek/klingon helm", "dev/trek/basic log"}; !slices.Equal(nav, want) {
		t.Error("nav", nav)
	}
	for _, want := range []string{
		"klingon start 1 speed 4", "saluted worf", "copy QAPLA",
		"has start false require false hidden false",
		"own send false",          // the look package was given no send
		`"cmd":"say.salute"`,      // yet the base sends, with its own rights
		"function argument false", // no function crosses
		"own storage nil theirs basic",
	} {
		if said(want) == 0 {
			t.Error("no", want)
		}
	}
	if said(`"cmd":"say.own"`) != 0 {
		t.Error("the look package sent without the permission")
	}

	// a command whose arguments the base's function makes
	click("main/go")
	if said(`"cmd":"helm.bump"`) == 0 || said(`"by":4`) == 0 {
		t.Error("no bump")
	}
	// one UI: the base's script hears what the look's screen sets
	click("main/aim")
	if said("base saw target t1") == 0 {
		t.Error("UI is not shared")
	}
	// the base publishes again; the look's on-change runs in the base
	click("main/faster")
	if got := texts(); got["main/speed"] != "9" || got["main/course"] != "course 9" || said("base on-change speed 4>9") == 0 {
		t.Error("republish:", got["main/speed"], got["main/course"])
	}
	// show of a view the look does not have opens the base's, drawn as the base's
	click("main/log")
	if got := texts(); got["main/title"] != "base log" || model.Screens[0].Package != "dev/trek/basic" {
		t.Error("show:", got["main/title"])
	}

	// leaving: the code stops, the base's screens return
	place("")
	if got := texts(); got["main/title"] != "base helm" || said("look package stopped") != 1 {
		t.Fatal("left:", got["main/title"], all())
	}
	// a code-free skin over the same base
	place("romulan")
	if got := texts(); got["main/title"] != "ROMULAN helm" || got["main/course"] != "course 9" || got["main/speed"] != "9" {
		t.Error("skin:", got)
	}
	// the player's own look wins over the place, and the code starts afresh with its storage
	send(Message{Type: MsgLook, Text: "klingon"})
	if got := texts(); got["main/title"] != "KLINGON helm" || said("klingon start 2 speed 9") != 1 {
		t.Fatal("chosen:", got["main/title"], all())
	}
	send(Message{Type: MsgLook, Text: "auto"})
	if got := texts(); got["main/title"] != "ROMULAN helm" || said("look package stopped") != 2 {
		t.Error("auto:", got["main/title"])
	}
	if t.Failed() {
		t.Log(all())
	}
}
