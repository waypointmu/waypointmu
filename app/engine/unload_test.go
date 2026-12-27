// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/ui"
)

const unloadLua = `
local function try(name, f) local ok, a, b = pcall(f); if not ok then wpmu.echo("lua-no " .. name .. ": " .. tostring(a)) elseif a == nil and b then wpmu.echo("lua-no " .. name .. ": " .. tostring(b)) else wpmu.echo("lua-ok " .. name) end return a end
function start(api)
  try("alias", function() return wpmu.alias{match="^luaalias$", fn=function() wpmu.echo("HEARD lua alias") end} end)
  try("trigger", function() return wpmu.trigger{match="poke", fn=function() wpmu.echo("HEARD lua trigger") end} end)
  try("timer", function() return wpmu.timer{every=100, fn=function() wpmu.echo("HEARD lua timer") end} end)
  try("input", function() return wpmu.on("input", function(t) if t == "hook" then wpmu.echo("HEARD lua input") end end) end)
  try("key", function() return wpmu.keys.bind("F7", function() end) end)
  try("window", function() return wpmu.ui.window{id="luawin", title="L", body={type="text", text="hi"}} end)
  try("panel", function() return api.panel{text="lua panel"} end)
  try("bar", function() return wpmu.ui.bar.set("luabar", {items={{id="a", label="A", run=function() end}}}) end)
  try("menu", function() return wpmu.ui.menu.add{path="Lua/Item", fn=function() end} end)
  try("command", function() return api.on("command", "/luacmd", function() end) end)
  try("theme", function() return wpmu.theme.register{id="luatheme", name="Lua", base="dark", colors={accent="#ff0000"}} end)
  try("widget", function() return wpmu.widgets.set{id="luawidget", title="W", body={type="text", text="w"}} end)
  try("publish", function() return gnext:publish("hud", {hp=70}) end)
  try("present", function() return gnext:present({{kind="room", id="bridge"}}) end)
  try("form", function() return wpmu.dialog.form({id="luaform", title="F", fields={{id="n", kind="text", label="N"}}}, function() end) end)
end`

const unloadJS = `
const tryIt = (name, f) => { try { f(); wpmu.echo("js-ok " + name); } catch (e) { wpmu.echo("js-no " + name + ": " + e); } };
export function start(api) {
  tryIt("trigger", () => api.on("line", (l) => { if (String(l.text ?? l).includes("poke")) wpmu.echo("HEARD js trigger"); }));
  tryIt("timer", () => api.timer(100, () => wpmu.echo("HEARD js timer"), {repeat: true}));
  tryIt("input", () => api.on("input", (t) => { if (String(t.text ?? t) === "hook") wpmu.echo("HEARD js input"); }));
  tryIt("key", () => wpmu.keys.bind("F8", () => {}));
  tryIt("panel", () => api.panel({text: "js panel"}));
  tryIt("bar", () => wpmu.ui.bar.set("jsbar", {items: [{id: "a", label: "A", run() {}}]}));
  tryIt("menu", () => wpmu.ui.menu.add({path: "JS/Item", fn() {}}));
  tryIt("theme", () => wpmu.theme.register({id: "jstheme", name: "JS", base: "dark", colors: {accent: "#00ff00"}}));
  tryIt("widget", () => wpmu.widgets.set({id: "jswidget", title: "W", body: {type: "text", text: "w"}}));
}`

// leftBehind is everything the engine still holds that dev/me/all made.
func leftBehind(s screenTest) (left []string) {
	v, _ := s.e.GplusState("gm")
	if v.Model != nil && len(v.Model.Screens) > 0 {
		left = append(left, "gplus screen ("+v.Model.Presentation+")")
	}
	_ = s.e.Do(func() {
		for world, m := range s.e.sc.wms {
			for _, w := range m.Windows(ui.Owner("host")) {
				if strings.Contains(string(w.Owner), "dev/me/all") {
					left = append(left, "window "+w.Spec.ID+" in "+world+" owned by "+string(w.Owner))
				}
			}
			for _, c := range m.Commands().List() {
				if strings.Contains(string(c.Owner), "dev/me/all") {
					left = append(left, fmt.Sprint("command ", c.ID))
				}
			}
		}
		for _, e := range s.e.sc.slots.Slots("gm") {
			left = append(left, "slot entry "+e.Package+" "+e.ID)
		}
		for _, ch := range s.e.sc.keys.Chords("gm") {
			left = append(left, "key "+ch)
		}
	})
	slices.Sort(left)
	return left
}

// Unloading a package leaves nothing of it behind: uninstall, disable. Not checked yet: the themes it
// registered and its place in the saved layouts.
func TestUnloadLeavesNothing(t *testing.T) {
	for _, op := range []string{"uninstall", "disable"} {
		t.Run(op, func(t *testing.T) {
			s := newScreenEngine(t, false)
			conn, _ := heardGame(t, s, "gm")
			key, err := gmcpkg.NewKey()
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			for name, text := range map[string]string{
				"mudpackage.json": `{"format":1,"id":"dev/me/all","kind":"world","version":"1.0.0","title":"All","scope":"world",
				  "targets":[{"platform":"waypointmu-client","versions":">=0.0.0","sandbox":"enforced"},
				    {"platform":"gnext","versions":"1","features":["gnext-api-1","GNext.Layout"],"sandbox":"enforced"}],
				  "permissions":[{"name":"lines","reason":"r"},{"name":"send","reason":"r"},{"name":"input","reason":"r"},
				    {"name":"waypointmu-engine/ui:screen","reason":"r"},{"name":"waypointmu-engine/ui:bar","reason":"r"},{"name":"waypointmu-engine/ui:theme","reason":"r"},{"name":"waypointmu-engine/ui:widgets","reason":"r"},{"name":"waypointmu-engine/command:luacmd","reason":"r"}],
				  "profiles":{"gmcp-plus":{"file":"gmcp.xml"}},
				  "entries":[{"lang":"lua","file":"main.lua","priority":1,"requires":["entry-also"],"also":[{"lang":"js","file":"main.js"}]}]}`,
				"gmcp.xml": `<gmcp format="1"><routes><route kind="room" view="hud"/></routes>
				  <views><view name="hud"><layout file="hud.layout.xml" requires=""/></view></views></gmcp>`,
				"hud.layout.xml": `<layout format="1" id="hud" version="1"><screen id="hud">
				  <bar id="hp" value="{@hud:hp}" max="100" label="HP"/><textport/></screen></layout>`,
				"main.lua": unloadLua, "main.js": unloadJS,
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			b, err := gmcpkg.Pack(dir, key, nil, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() {
				_, err := s.e.PackageInstallData("gm", "p.mudcpk", base64.StdEncoding.EncodeToString(b))
				done <- err
			}()
			eventually(t, s.r, "the install question", func() bool {
				select {
				case err := <-done:
					t.Fatal("install:", err)
				default:
				}
				return len(s.e.PendingPackageConsents()) > 0
			})
			if err := s.e.AnswerPackageConsent(s.e.PendingPackageConsents()[0].ID, true); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			// say yes to everything the package asks while it runs (it is started again)
			for quiet := time.Now(); time.Since(quiet) < time.Second; time.Sleep(20 * time.Millisecond) {
				if q := s.e.PendingPackageConsents(); len(q) > 0 {
					_ = s.e.AnswerPackageConsent(q[0].ID, true)
					quiet = time.Now()
				}
				for _, q := range s.e.PendingPermissions() {
					_ = s.e.AnswerPermission(q.ID, "always")
					quiet = time.Now()
				}
			}
			eventually(t, s.r, "both entries", func() bool {
				return strings.Contains(s.r.dump(), "js-ok widget") || strings.Contains(s.r.dump(), "js-no widget")
			})
			for _, l := range strings.Split(s.r.dump(), "\n") {
				if strings.Contains(l, "-ok ") || strings.Contains(l, "-no ") {
					t.Log(l)
				}
			}
			t.Log("before:", strings.Join(leftBehind(s), "; "))

			s.e.PackageCommand("gm", "/package "+map[string]string{"uninstall": "uninstall", "disable": "-d"}[op]+" dev/me/all")
			time.Sleep(500 * time.Millisecond)
			mark := len(s.r.dump())
			conn.Write([]byte("poke\r\n"))
			for _, line := range []string{"luaalias", "jsalias", "hook"} {
				s.e.Head().SendLine("gm", line)
			}
			time.Sleep(500 * time.Millisecond)
			for _, l := range strings.Split(s.r.dump()[mark:], "\n") {
				if strings.Contains(l, "HEARD") {
					t.Error("still running:", l)
				}
			}
			for _, l := range leftBehind(s) {
				t.Error("left behind:", l)
			}
			t.Log(s.r.dump()[max(0, mark-200):mark])
		})
	}
}
