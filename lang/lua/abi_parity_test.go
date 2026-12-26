// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package lua

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/perm"
)

// Entries of the language-neutral table (package abi) run one handler for both languages. This
// runs one scenario through both and compares what each saw: the same values, the same errors.

const abiScenarioJS = `
const canon = (v) => v === null || typeof v !== "object" ? JSON.stringify(v) :
  Array.isArray(v) ? "[" + v.map(canon).join(",") + "]" :
  "{" + Object.keys(v).sort().filter((k) => v[k] !== null).map((k) => JSON.stringify(k) + ":" + canon(v[k])).join(",") + "}";
const calls = [
  () => wpmu.crypto.sha256("abc"),
  () => wpmu.crypto.sha256({ base64: ["YWJj"] }),
  () => wpmu.crypto.sha256({ base64: ["YWI", "Yw=="] }),
  () => wpmu.crypto.sha256(5),
  () => wpmu.crypto.digest("SHA-256", "YWJj"),
  () => wpmu.crypto.digest("MD5", "YWJj"),
  () => wpmu.crypto.random(0),
  () => wpmu.crypto.random(9).length,
  () => wpmu.encoding.base64ToText(["aGk=", "IQ=="]),
  () => wpmu.encoding.base64ToText(7),
  () => wpmu.navigator.info().front,
  () => wpmu.widgets.list(),
  () => wpmu.widgets.list({ world: "elsewhere" }),
  () => wpmu.widgets.list(5),
  () => wpmu.widgets.set("w", "MAP", false),
  () => wpmu.widgets.set(null, "map", true),
  () => wpmu.widgets.set("w", "", true),
  () => wpmu.widgets.set("w", "map"),
  () => wpmu.widgets.rules.get("map"),
  () => wpmu.widgets.rules.get("zzz"),
  () => wpmu.widgets.rules.set("map", {}),
  () => wpmu.perm.has("ui:slot"),
  () => wpmu.supports("widget.box"),
  () => wpmu.line.style({ fg: 1 }),
  () => wpmu.gmcp.on("Char.Vitals", 5),
  () => html.parse("<p>hi").children[0].name,
  () => xml.parse("<a x='1'/>").attrs.x,
  () => json.encode(json.decode('{"b":[],"a":{}}')),
  () => base64.decode(base64.encode("hi")) + hex.encode("hi") + url.encode("a b") + url.parse("h://x/?q=1").params.q + color.hex(1, 2, 3) + color.parse("#000").hex,
];
export async function start() {
  for (const c of calls) {
    try { const v = await c(); wpmu.log.info("ok:" + canon(v === undefined ? true : v)); }
    catch (e) { wpmu.log.info("err:" + e.message); }
  }
}`

const abiScenarioLua = `
local function canon(v)
  if type(v) == "string" then return string.format("%q", v):gsub("\\\n", "\\n") end
  if type(v) ~= "table" then return tostring(v) end
  local keys = {}
  for k in pairs(v) do keys[#keys + 1] = k end
  if #v > 0 or next(v) == nil then
    local out = {}
    for i = 1, #v do out[#out + 1] = canon(v[i]) end
    return "[" .. table.concat(out, ",") .. "]"
  end
  table.sort(keys)
  local out = {}
  for _, k in ipairs(keys) do out[#out + 1] = string.format("%q", k) .. ":" .. canon(v[k]) end
  return "{" .. table.concat(out, ",") .. "}"
end
local function show(v, err)
  if v == nil and err then wpmu.log.info("err:" .. err) else wpmu.log.info("ok:" .. canon(v == nil and true or v)) end
end
show(wpmu.crypto.sha256("abc"))
show(wpmu.crypto.sha256({ base64 = { "YWJj" } }))
show(wpmu.crypto.sha256({ base64 = { "YWI", "Yw==" } }))
show(wpmu.crypto.sha256(5))
show(wpmu.crypto.digest("SHA-256", "YWJj"))
show(wpmu.crypto.digest("MD5", "YWJj"))
show(wpmu.crypto.random(0))
show(#wpmu.crypto.random(9))
show(wpmu.encoding.base64ToText({ "aGk=", "IQ==" }))
show(wpmu.encoding.base64ToText(7))
show(wpmu.navigator.info().front)
show(wpmu.widgets.list())
show(wpmu.widgets.list({ world = "elsewhere" }))
show(wpmu.widgets.list(5))
show(wpmu.widgets.set("w", "MAP", false))
show(wpmu.widgets.set(nil, "map", true))
show(wpmu.widgets.set("w", "", true))
show(wpmu.widgets.set("w", "map"))
show(wpmu.widgets.rules.get("map"))
show(wpmu.widgets.rules.get("zzz"))
show(wpmu.widgets.rules.set("map", {}))
show(wpmu.perm.has("ui:slot"))
show(wpmu.supports("widget.box"))
show(wpmu.line.style({ fg = 1 }))
show(wpmu.gmcp.on("Char.Vitals", 5))
show(html.parse("<p>hi").children[1].name)
show(xml.parse("<a x='1'/>").attrs.x)
show(json.encode(json.decode('{"b":[],"a":{}}')))
show(base64.decode(base64.encode("hi")) .. hex.encode("hi") .. url.encode("a b") .. url.parse("h://x/?q=1").params.q .. color.hex(1, 2, 3) .. color.parse("#000").hex)
`

func TestABITableScenarioSameInBothLanguages(t *testing.T) {
	const rules = `{"when":{"kind":"oob","values":["room"]},"never":null}`
	// JS
	clk := core.NewFakeClock(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	loop := core.NewLoop(core.LoopOptions{Clock: clk, Workers: core.InlineWorkers})
	t.Cleanup(func() { _ = loop.Close() })
	var jsOut []string
	rs, err := js.New(js.Options{Loop: loop, Front: "gui", Widgets: &fakeWidgets{rules: rules},
		Log: func(level, pkg, text string) { jsOut = append(jsOut, text) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rs.Close)
	var lerr error
	rs.World("w").Load(perm.Principal{Kind: perm.WorldPkg, ID: "abiparity"},
		js.Package{Files: map[string]string{"main.js": abiScenarioJS}, Entry: "main.js"},
		func(_ *js.Realm, err error) { lerr = err })
	loop.RunUntilIdle()
	if lerr != nil {
		t.Fatal(lerr)
	}
	// Lua
	r, h := newRT(t, Options{Front: "gui", Widgets: &fakeWidgets{rules: rules}})
	if err := r.Exec("w", abiScenarioLua); err != nil {
		t.Fatal(err)
	}
	var luaOut []string
	for _, l := range strings.Split(strings.TrimSpace(h.logText()), "\n") {
		luaOut = append(luaOut, l)
	}
	// JS prefixes an error with the function's path; Lua cannot hold nil in a table, JS drops null members below
	strip := regexp.MustCompile(`^err:wpmu\.[A-Za-z0-9_.]+: `)
	for i, l := range jsOut {
		jsOut[i] = strip.ReplaceAllString(l, "err:")
	}
	if len(jsOut) != 29 {
		t.Fatalf("JS saw %d results: %v", len(jsOut), jsOut)
	}
	// result 8 is the length of random(9) in both: a number
	if !reflect.DeepEqual(jsOut, luaOut) {
		for i := range jsOut {
			if i >= len(luaOut) || jsOut[i] != luaOut[i] {
				got := "(none)"
				if i < len(luaOut) {
					got = luaOut[i]
				}
				t.Errorf("call %d differs:\n  js  %s\n  lua %s", i+1, jsOut[i], got)
			}
		}
	}
}
