// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package headless

// The client's own cairn (pkg/stdlib): a package asks for it in its manifest, or not at all, and
// carries no copy.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
	"github.com/waypointmu/waypointmu/ui/mud3d"
)

const cairnShip = `<gmcp><routes><route kind="room" view="v"/></routes><views><view name="v"><layout file="v.xml" requires=""/></view></views></gmcp>`
const cairnScreen = `<layout id="v" version="1"><screen id="v"><viewscreen id="vs" fallback="label" label="Ahead"/><textport/></screen></layout>`

const cairnLua = `local cairn = require("cairn")
function start(api)
  local ship = cairn.mud3d.view({ model = "ship.mud3d", heading = 30, size = 400 })
  cairn.wm:window({ id = "viewscreen", role = "viewscreen" }, ship)
  api:log("info", "cairn " .. cairn.version .. " " .. tostring(require("cairn.mud3d") == cairn.mud3d))
end`

const cairnJS = `import * as cairn from "cairn";
export function start(api) {
  const ship = cairn.mud3d.view({ model: "ship.mud3d", heading: 30, size: 400 });
  cairn.wm.window({ id: "viewscreen", role: "viewscreen" }, ship);
  api.log("info", "cairn " + cairn.version + " true");
}`

func TestBuiltInCairnDrawsAShip(t *testing.T) {
	ship, _ := m3Files(t)
	for lang, code := range map[string]string{"lua": cairnLua, "js": cairnJS} {
		for name, libraries := range map[string]string{"declared": `,"libraries":[{"id":"cairn","version":"^0.9"}]`, "undeclared": ""} {
			t.Run(lang+" "+name, func(t *testing.T) {
				dir := packDir(t, map[string]string{
					"mudpackage.json": strings.Replace(manifest("dev/trek/view", "world", lang, ""), `"priority":1`, `"priority":1`+libraries, 1),
					"main." + lang:    code, "ship.mud3d": string(ship), "gmcp.xml": cairnShip, "v.xml": cairnScreen,
				})
				r := &rec{}
				caps := gplus.Caps{Client: "t", Surface: gplus.Desktop, Classes: []string{"graphical"}, Widgets: []string{"viewscreen"},
					Features: gplus.BaseFeatures}
				h, err := New(Options{Emit: r, Report: r.report, Presentation: caps})
				if err != nil {
					t.Fatal(err)
				}
				defer h.Close()
				if _, err := h.Load(Spec{Dir: dir}); err != nil {
					t.Fatal(err)
				}
				if err := h.Handle(Message{Type: MsgGMCP, Name: "Player.Place", Data: json.RawMessage(`{"places":[{"kind":"room","id":"1"}]}`)}); err != nil {
					t.Fatal(err)
				}
				var node gplus.Node
				if err := h.Presented(func(w *gplus.World) { node = *w.Model().Screens[0].Nodes[0] }); err != nil {
					t.Fatal(err)
				}
				if node.Widget != "viewscreen" || !slices.Equal(node.Hosts, []string{"dev/trek/view"}) {
					t.Errorf("viewscreen: %+v", node)
				}
				picture := waitPictures(t, r, 1)[0]
				if _, err := mud3d.Shared.Request(picture + "&w=320"); err != nil || !strings.Contains(picture, "az=30") {
					t.Errorf("%q: %v", picture, err)
				}
				want := "log info cairn " + stdlib.Sources[lang].Version + " true"
				if logs := r.take(); !slices.Contains(logs, want) {
					t.Errorf("no %q in %q", want, logs)
				}
			})
		}
	}
}

// Each package runs a cairn of its own, and a copy inside a package is not used for it.
func TestBuiltInCairnIsPerPackage(t *testing.T) {
	for lang, code := range map[string][2]string{
		"lua": {`local cairn = require("cairn")
function start(api) cairn.leak = "a" cairn.Label = nil wpmu.ui.leak = "a" api:log("info", "set") end`,
			`local cairn = require("cairn")
function start(api) api:log("info", "saw " .. tostring(cairn.leak) .. " " .. tostring(cairn.Label ~= nil) .. " " .. tostring(wpmu.ui.leak) .. " " .. tostring(cairn.who)) end`},
		"js": {`import * as cairn from "cairn";
export function start(api) { cairn.mud3d.leak = "a"; wpmu.ui.leak = "a"; api.log("info", "set"); }`,
			`import * as cairn from "cairn";
export function start(api) { api.log("info", "saw " + (cairn.mud3d.leak ?? "nil") + " " + (cairn.Label !== undefined) + " " + (wpmu.ui.leak ?? "nil") + " " + (cairn.who ?? "nil")); }`},
	} {
		t.Run(lang, func(t *testing.T) {
			pack := func(id, main string) string {
				// a folder with its own copy, which the client does not use
				dir := packDir(t, map[string]string{"mudpackage.json": manifest(id, "world", lang, ""), "main." + lang: main,
					"cairn." + lang: map[string]string{"lua": `return { who = "own" }`, "js": `export const who = "own";`}[lang],
					"gmcp.xml":      `<gmcp/>`})
				return dir
			}
			h, r := newHost(t)
			if _, err := h.Load(Spec{Dir: pack("trek/a", code[0]), With: []Spec{{Dir: pack("trek/b", code[1])}}}); err != nil {
				t.Fatal(err)
			}
			logs := r.take()
			set, saw := slices.Index(logs, "log info set"), slices.Index(logs, "log info saw nil true nil nil")
			if set < 0 || saw < 0 || saw < set {
				t.Errorf("%q", logs)
			}
		})
	}
}

// A library a host gives the package (a newer one it downloaded) serves instead of the client's.
func TestANewerCairnGivenToThePackage(t *testing.T) {
	for lang, f := range map[string]struct{ module, source, main string }{
		"lua": {"cairn/init.lua", `return { version = "9.0.0" }`, `local cairn = require("cairn")
function start(api) api:log("info", cairn.version .. " " .. tostring(pcall(require, "cairn.mud3d"))) end`},
		"js": {"cairn.js", `export const version = "9.0.0";`, `import * as cairn from "cairn";
export function start(api) { api.log("info", cairn.version + " false"); }`},
	} {
		t.Run(lang, func(t *testing.T) {
			lib := t.TempDir()
			writeFile(t, lib, f.module, f.source)
			h, r := newHost(t)
			dir := folder(t, "1.0.0", map[string]string{"main." + lang: f.main})
			if _, err := h.Load(Spec{Dir: dir, Lang: lang, Libraries: []gmcpkg.Library{{Name: "cairn", Lang: lang, Dir: lib, Module: f.module}}}); err != nil {
				t.Fatal(err)
			}
			if logs := r.take(); !slices.Contains(logs, "log info 9.0.0 false") {
				t.Errorf("%q", logs)
			}
		})
	}
}

func writeFile(t *testing.T, dir, name, text string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
