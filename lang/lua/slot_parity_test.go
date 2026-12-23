// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package lua

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/perm"
)

// slotspec is the Lua binding's copy of the JS slot checks until the JS binding calls it. This
// holds the two together: the same spec gives the same entry or the same error in both languages.
func TestSlotSpecParityWithJS(t *testing.T) {
	cases := []struct{ name, js, lua string }{
		{"buttons", `{title: "Exits", order: 2, items: [{id: "n", label: "North\u0007", hint: "go", primary: true, run() {}}, {id: "s", label: "South", disabled: true, run() {}}]}`,
			`{title = "Exits", order = 2, items = {{id = "n", label = "North\7", hint = "go", primary = true, run = function() end}, {id = "s", label = "South", disabled = true, run = function() end}}}`},
		{"layout", `{layout: "<hbox gap='2'><label text='HP {hp}'/><gauge value='{hp}' max='20'/><button id='b' text='Go'/></hbox>", bindings: {hp: 7}, onEvent() {}}`,
			`{layout = "<hbox gap='2'><label text='HP {hp}'/><gauge value='{hp}' max='20'/><button id='b' text='Go'/></hbox>", bindings = {hp = 7}, onEvent = function() end}`},
		{"empty", `{items: []}`, `{items = {}}`},
		{"neither", `{}`, `{}`},
		{"both", `{layout: "<hbox/>", items: []}`, `{layout = "<hbox/>", items = {}}`},
		{"badElement", `{layout: "<script/>"}`, `{layout = "<script/>"}`},
		{"badAttr", `{layout: "<label color='red'/>"}`, `{layout = "<label color='red'/>"}`},
		{"buttonNeedsOnEvent", `{layout: "<button id='a' text='A'/>"}`, `{layout = "<button id='a' text='A'/>"}`},
		{"longLabel", `{items: [{id: "a", label: "` + strings.Repeat("w", 25) + `", run() {}}]}`, `{items = {{id = "a", label = "` + strings.Repeat("w", 25) + `", run = function() end}}}`},
		{"dupIds", `{items: [{id: "a", label: "A", run() {}}, {id: "a", label: "B", run() {}}]}`, `{items = {{id = "a", label = "A", run = function() end}, {id = "a", label = "B", run = function() end}}}`},
		{"badOrder", `{order: "high", items: []}`, `{order = "high", items = {}}`},
		{"look", `{variant: "pills", caption: "Cobranet", fill: true, wrap: true, items: [{id: "l", label: "Look", icon: "eye", group: "c", role: "secondary", hue: "accent", run() {}}, {id: "d", kind: "divider"}, {id: "n", label: "N", role: "ghost", hue: "tertiary", active: true, fold: true, run() {}}, {id: "g", kind: "spacer"}, {id: "m", label: "Set", menu: true, run() {}}]}`,
			`{variant = "pills", caption = "Cobranet", fill = true, wrap = true, items = {{id = "l", label = "Look", icon = "eye", group = "c", role = "secondary", hue = "accent", run = function() end}, {id = "d", kind = "divider"}, {id = "n", label = "N", role = "ghost", hue = "tertiary", active = true, fold = true, run = function() end}, {id = "g", kind = "spacer"}, {id = "m", label = "Set", menu = true, run = function() end}}}`},
		{"density", `{density: "comfortable", height: 40, items: []}`, `{density = "comfortable", height = 40, items = {}}`},
		{"badDensity", `{density: "huge", items: []}`, `{density = "huge", items = {}}`},
		{"badHeight", `{height: 99, items: []}`, `{height = 99, items = {}}`},
		{"badRole", `{items: [{id: "a", label: "A", role: "loud", run() {}}]}`, `{items = {{id = "a", label = "A", role = "loud", run = function() end}}}`},
		{"badVariant", `{variant: "square", items: []}`, `{variant = "square", items = {}}`},
		{"badKind", `{items: [{id: "a", kind: "wall"}]}`, `{items = {{id = "a", kind = "wall"}}}`},
		{"badBinding", `{layout: "<label text='x'/>", bindings: {"bad name": 1}}`, `{layout = "<label text='x'/>", bindings = {["bad name"] = 1}}`},
	}
	var jsCalls, luaCalls strings.Builder
	for _, c := range cases {
		jsCalls.WriteString(`try { wpmu.ui.slot.set("status.left", "e", ` + c.js + `); wpmu.log.info("ok"); wpmu.ui.slot.remove("status.left", "e"); } catch (e) { wpmu.log.info("err:" + e.message); }` + "\n")
		luaCalls.WriteString(`do local ok, err = wpmu.ui.slot.set("status.left", "e", ` + c.lua + `)
if ok then wpmu.log.info("ok") wpmu.ui.slot.remove("status.left", "e") else wpmu.log.info("err:" .. err) end end` + "\n")
	}
	// JS
	clk := core.NewFakeClock(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	loop := core.NewLoop(core.LoopOptions{Clock: clk, Workers: core.InlineWorkers})
	t.Cleanup(func() { _ = loop.Close() })
	var jsOut []string
	var jsView []string
	var rs *js.Runtimes
	rs, err := js.New(js.Options{Loop: loop, Front: "gui", Log: func(level, pkg, text string) {
		jsOut = append(jsOut, text)
		if text == "ok" {
			b, _ := json.Marshal(rs.Slots("w"))
			jsView = append(jsView, string(b))
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rs.Close)
	var lerr error
	rs.World("w").Load(perm.Principal{Kind: perm.WorldPkg, ID: "console"},
		js.Package{Files: map[string]string{"main.js": "export function start() {\n" + jsCalls.String() + "}"}, Entry: "main.js"},
		func(_ *js.Realm, err error) { lerr = err })
	loop.RunUntilIdle()
	if lerr != nil {
		t.Fatal(lerr)
	}
	// Lua
	r, h := newRT(t, Options{Front: "gui"})
	if err := r.Exec("w", luaCalls.String()); err != nil {
		t.Fatal(err)
	}
	luaOut := strings.Split(strings.TrimSpace(h.logText()), "\n")
	strip := regexp.MustCompile(`^err:(wpmu\.ui\.slot\.set: )?`)
	if len(jsOut) != len(cases) || len(luaOut) != len(cases) {
		t.Fatalf("results: js %d lua %d: %v / %v", len(jsOut), len(luaOut), jsOut, luaOut)
	}
	for i, c := range cases {
		j, l := strip.ReplaceAllString(jsOut[i], "err:"), strip.ReplaceAllString(luaOut[i], "err:")
		if j != l {
			t.Errorf("%s:\n  js  %s\n  lua %s", c.name, jsOut[i], luaOut[i])
		}
	}
	_ = jsView
}
