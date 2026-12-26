// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package headless

// One package, two languages (gmcpkg.Entry.Also), and what event data keeps between them.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const describeLua = `
local function str(s)
  if s:find("[%z\1-\31\128-\255]") then
    return "s" .. #s .. ":" .. (s:gsub(".", function(c) local b = c:byte() if b < 32 or b > 126 then return string.format("\\%02x", b) end return c end))
  end
  if #s > 60 then return "s" .. #s end
  return '"' .. s .. '"'
end
local function d(v, depth)
  local t = type(v)
  if t == "nil" then return "nil" end
  if t == "number" then return string.format("%.17g", v) end
  if t == "string" then return str(v) end
  if t == "boolean" then return tostring(v) end
  if t ~= "table" then return t end
  depth = (depth or 0) + 1
  local mt = getmetatable(v)
  local tag = mt and mt.__jsonarray
  local keys, n = {}, 0
  for k in pairs(v) do keys[#keys+1] = k n = n + 1 end
  if n > 20 then return "table(" .. n .. ")" end
  table.sort(keys, function(a, b) if type(a) == type(b) then return a < b end return type(a) == "number" end)
  local out = {}
  for _, k in ipairs(keys) do
    local ks = type(k) == "number" and "[" .. k .. "]" or k
    out[#out+1] = ks .. "=" .. d(v[k], depth)
  end
  return (tag == true and "A" or "") .. "{" .. table.concat(out, ",") .. "}"
end
local function all(...)
  local out = {}
  for i = 1, select("#", ...) do out[i] = d((select(i, ...))) end
  return table.concat(out, ";")
end
`

const describeJS = `
const str = (s) => s.length > 60 ? "s" + s.length : JSON.stringify(s).replace(/[\u007f-\uffff]/g, (c) => "\\u" + c.charCodeAt(0).toString(16).padStart(4, "0")).replace(/ /g, "\\u0020");
const d = (v) => {
  if (v === null) return "null";
  if (v === undefined) return "undefined";
  if (typeof v === "number") return Object.is(v, -0) ? "-0" : String(v);
  if (typeof v === "string") return str(v);
  if (typeof v !== "object") return String(v);
  if (Array.isArray(v)) return v.length > 20 ? "array(" + v.length + ")" : "[" + Array.from(v, d).join(",") + "]";
  const k = Object.keys(v).sort();
  return k.length > 20 ? "object(" + k.length + ")" : "{" + k.map((k) => k + ":" + d(v[k])).join(",") + "}";
};
const all = (a) => a.map(d).join(";");
`

// lua2js: what Lua raises and what a JavaScript listener gets. "!" starts an error of the raise.
var lua2js = [][3]string{
	{"text", `"plain","h\195\169llo \228\184\173 \240\159\152\128"`, `"plain";"h\u00e9llo\u0020\u4e2d\u0020\ud83d\ude00"`},
	{"nul", `"a\0b"`, `"a\u0000b"`},
	{"bytes", `"\255\254A"`, `"\ufffd\ufffdA"`},
	{"integers", `0,-1,42,9007199254740991,9007199254740993`, `0;-1;42;9007199254740991;9007199254740992`},
	{"floats", `1.5,0.1+0.2,1e308`, `1.5;0.30000000000000004;1e+308`},
	{"nan", `0/0`, `!NaN and Inf cannot be raised`},
	{"inf", `{1/0}`, `!NaN and Inf cannot be raised`},
	{"booleans", `true,false`, `true;false`},
	{"nils", `1,nil,3,json.null,nil`, `1;null;3;null;null`},
	{"list", `{1,2,3}`, `[1,2,3]`},
	{"holes", `{1,nil,3}`, `{1:1,3:3}`},
	{"marked holes", `json.array({1,nil,3})`, `[1,null,3]`},
	{"null in list", `{1,json.null,3}`, `[1,null,3]`},
	{"empty", `{}`, `[]`},
	{"empty array", `json.array({})`, `[]`},
	{"empty object", `json.object({})`, `{}`},
	{"mixed", `{1,2,k="v"}`, `{1:1,2:2,k:"v"}`},
	{"sparse", `{[1]="a",[1000000]="b"}`, `{1:"a",1000000:"b"}`},
	{"odd keys", `{[0]="z",[1.5]="h",[-1]="n"}`, `{-1:"n",0:"z",1.5:"h"}`},
	{"hole and name", `{1,nil,3,k=1}`, `{1:1,3:3,k:1}`},
	{"bool key", `{[true]=1}`, `!a boolean key cannot be raised`},
	{"both keys", `{[1]="a",["1"]="b"}`, `!is there as text and as a number`},
	{"nested", `{a={b={{c={}},json.array({})}}}`, `{a:{b:[{c:[]},[]]}}`},
	{"deep 100", `deep(100)`, `deep100`},
	{"too deep", `deep(200)`, `!nested more than 128 deep`},
	{"cycle", `cycle()`, `!contains itself`},
	{"shared", `shared()`, `[{x:1},{x:1}]`},
	{"function", `{a=print,b=1},print`, `{b:1};null`},
	{"userdata", `coroutine.create(print)`, `!a thread cannot be raised`},
	{"big", `big(),string.rep("x",1048576)`, `array(100000);s1048576`},
	{"arguments", `1,"two",{3},false`, `1;"two";[3];false`},
	{"list calls", `{}`, `[]`},
}

// js2lua: what JavaScript raises and what a Lua listener gets.
var js2lua = [][3]string{
	{"text", `"plain","h\u00e9llo \u4e2d \u{1F600}"`, `"plain";s15:h\c3\a9llo \e4\b8\ad \f0\9f\98\80`},
	{"nul", `"a\u0000b"`, `s3:a\00b`},
	{"lone surrogate", `"\ud800"`, `s3:\ef\bf\bd`},
	{"integers", `0,-1,42,9007199254740991,9007199254740993`, `0;-1;42;9007199254740991;9007199254740992`},
	{"floats", `1.5,0.1+0.2,1e308,-0`, `1.5;0.30000000000000004;1e+308;0`},
	{"nan", `NaN,Infinity,[NaN]`, `nil;nil;A{}`},
	{"bigint", `10n`, `!`},
	{"booleans", `true,false`, `true;false`},
	{"nils", `1,null,3,undefined,null`, `1;nil;3;nil;nil`},
	{"list", `[1,2,3]`, `{[1]=1,[2]=2,[3]=3}`},
	{"nulls in list", `[1,null,3,undefined]`, `A{[1]=1,[3]=3}`},
	{"sparse", `[1,,3]`, `A{[1]=1,[3]=3}`},
	{"empty", `{},[]`, `{};A{}`},
	{"members", `{a:null,b:undefined,c:false}`, `{c=false}`},
	{"number text keys", `{1:"a",3:"b"}`, `{1="a",3="b"}`},
	{"nested", `{a:{b:[{c:{}},[]]}}`, `{a={b={[1]={c={}},[2]=A{}}}}`},
	{"deep 100", `deep(100)`, `deep100`},
	{"too deep", `deep(200)`, `!nested more than 128 deep`},
	{"cycle", `cycle()`, `!`},
	{"shared", `shared()`, `{[1]={x=1},[2]={x=1}}`},
	{"function", `{a:()=>1,b:1},()=>1`, `{b=1};nil`},
	{"date", `new Date(0)`, `"1970-01-01T00:00:00.000Z"`},
	{"map and set", `new Map([[1,2]]),new Set([1])`, `{};{}`},
	{"not a callback", `{"$cb":1}`, `{$cb=1}`},
	{"proto", `JSON.parse('{"__proto__":1}')`, `{__proto__=1}`},
	{"big", `Array(100000).fill(1),"x".repeat(1048576)`, `table(100000);s1048576`},
	{"arguments", `1,"two",[3],false`, `1;"two";{[1]=3};false`},
}

const interopLua = describeLua + `
local function deep(n) local t = 1 for _ = 1, n do t = {t} end return t end
local function cycle() local t = {} t.t = t return t end
local function shared() local x = {x=1} return {x, x} end
local function big() local t = {} for i = 1, 100000 do t[i] = i end return t end
local function depthOf(v) local n = 0 while type(v) == "table" do n = n + 1 v = v[1] end return "deep" .. n end
local P = PREFIX
return { start = function(api)
  local say = function(s) api:log("info", s) end
  wpmu[P].on("j2l", function(label, ...)
    if label:find("^deep") then say("j2l " .. label .. " " .. depthOf((...))) else say("j2l " .. label .. " " .. all(...)) end
  end)
  wpmu[P].on("back", function(n, t) say("came back " .. n .. " " .. type(t) .. " " .. tostring(next(t))) end)
  wpmu[P].on("own", function(a, b) say("lua to lua " .. all(a, b) .. " " .. json.encode(a) .. " " .. json.encode(b)) end)
  wpmu[P].on("echo", function(...) wpmu[P].raise("echoed", ...) end)
  wpmu[P].on("mutate", function(t) t.a = 2 t.list[1] = "changed" end)
  wpmu[P].on("mutate", function(t) say("second listener " .. d(t)) end)
  wpmu[P].on("ping", function(n) if n < 50 then wpmu[P].raise("pong", n + 1) else say("ping-pong " .. n) end end)
  wpmu[P].on("ready", function()
CASES
    wpmu[P].raise("own", {}, json.object({}))
    local mine = {a=1, list={"x"}}
    wpmu[P].raise("mutate", mine)
    say("sender " .. d(mine))
    wpmu[P].raise("mutatejs", mine)
    say("sender " .. d(mine))
    wpmu[P].raise("pong", 0)
    wpmu[P].raise("lua-done")
  end)
end }
`

const interopJS = describeJS + `
const deep = (n) => { let t = 1; for (let i = 0; i < n; i++) t = [t]; return t; };
const cycle = () => { const t = {}; t.t = t; return t; };
const shared = () => { const x = { x: 1 }; return [x, x]; };
const depthOf = (v) => { let n = 0; while (Array.isArray(v)) { n++; v = v[0]; } return "deep" + n; };
export function start(api) {
  const say = (s) => api.log("info", s);
  const P = wpmu.PREFIX;
  P.on("l2j", (label, ...a) => {
    say("l2j " + label + " " + (label.startsWith("deep") ? depthOf(a[0]) : all(a)));
    if (label === "list calls") { a[0].forEach(() => {}); P.raise("back", a[0].length, a[0]); }
  });
  P.on("mutatejs", (t) => { t.a = 3; t.list.push("y"); });
  P.on("pong", (n) => P.raise("ping", n + 1));
  P.on("echoed", (...a) => say("round trip " + all(a)));
  P.on("lua-done", () => say("done"));
CASES
  P.raise("echo", [1, null, 3], [], {}, { a: [] });
  P.raise("ready");
}
`

// interop builds the two scripts, raising through wpmu.events or wpmu.pkg.
func interop(prefix string) (string, string) {
	var l, j strings.Builder
	for _, c := range lua2js {
		l.WriteString(`    do local ok, err = pcall(function() wpmu[P].raise("l2j", "` + c[0] + `", ` + c[1] + `) end) if not ok then say("l2j ` + c[0] + ` !" .. tostring(err)) end end` + "\n")
	}
	for _, c := range js2lua {
		j.WriteString(`  try { P.raise("j2l", "` + c[0] + `", ` + c[1] + `); } catch (e) { say("j2l ` + c[0] + ` !" + e.message); }` + "\n")
	}
	rep := func(s, cases string) string {
		return strings.ReplaceAll(strings.Replace(s, "CASES", cases, 1), "PREFIX", `"`+prefix+`"`)
	}
	js := strings.Replace(interopJS, "CASES", j.String(), 1)
	return rep(interopLua, l.String()), strings.Replace(js, "wpmu.PREFIX", "wpmu."+prefix, 1)
}

func twoLanguages(t *testing.T, id, lua, js string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{"main.lua": lua, "also.js": js, ManifestName: `{"format":1,"id":"` + id + `","kind":"world","version":"1.0.0","title":"T",
		"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],
		"entries":[{"lang":"lua","file":"main.lua","priority":1,"requires":["entry-also"],"also":[{"lang":"js","file":"also.js"}]}]}`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func logged(lines []string) []string {
	var out []string
	for _, s := range lines {
		out = append(out, strings.TrimPrefix(s, "log info "))
	}
	return out
}

func TestEventDataBetweenLanguages(t *testing.T) {
	for _, api := range []string{"events", "pkg"} {
		t.Run(api, func(t *testing.T) {
			h, r := newHost(t)
			lua, js := interop(api)
			if _, err := h.Load(Spec{Dir: twoLanguages(t, "demo/both", lua, js)}); err != nil {
				t.Fatal(err, r.take())
			}
			got := map[string]string{}
			var rest []string
			for _, s := range logged(r.take()) {
				parts := strings.SplitN(s, " ", 2)
				if parts[0] != "l2j" && parts[0] != "j2l" {
					rest = append(rest, s)
					continue
				}
				label, after := "", "" // the longest case name the line starts with
				for _, c := range append(append([][3]string{}, lua2js...), js2lua...) {
					if a, ok := strings.CutPrefix(parts[1], c[0]+" "); ok && len(c[0]) > len(label) {
						label, after = c[0], a
					}
				}
				got[parts[0]+" "+label] = after
				if label == "" {
					t.Error("unexpected:", s)
				}
			}
			for dir, cases := range map[string][][3]string{"l2j": lua2js, "j2l": js2lua} {
				for _, c := range cases {
					g := got[dir+" "+c[0]]
					want := strings.Join(strings.Fields(c[2]), " ")
					switch {
					case strings.HasPrefix(want, "!"):
						if !strings.HasPrefix(g, "!") || !strings.Contains(g, want[1:]) {
							t.Errorf("%s %s: got %q, want an error with %q", dir, c[0], g, want[1:])
						}
					case g != want:
						t.Errorf("%s %s: got %q, want %q", dir, c[0], g, want)
					}
				}
			}
			want := []string{
				`round trip [1,null,3];[];{};{a:[]}`,
				`came back 0 table nil`,
				`lua to lua {};{} {} {}`,
				`second listener {a=1,list={[1]="x"}}`,
				`sender {a=1,list={[1]="x"}}`,
				`sender {a=1,list={[1]="x"}}`,
				`ping-pong 51`,
				`done`,
			}
			if strings.Join(rest, "\n") != strings.Join(want, "\n") {
				t.Errorf("got:\n%s\nwant:\n%s", strings.Join(rest, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// What the entry raises privately before the also script listens waits for it; on the public bus it is lost.
// Another package of the same world neither hears nor raises a package's private events.
func TestPackagePrivateEvents(t *testing.T) {
	h, r := newHost(t)
	mine := twoLanguages(t, "demo/mine", `
return { start = function(api)
  wpmu.events.raise("early", 1) wpmu.pkg.raise("early", 1)
  wpmu.pkg.on("click", function(what) api:log("info", "mine heard " .. what) end)
  wpmu.events.on("click", function(what) api:log("info", "mine heard public " .. what) end)
  wpmu.pkg.on("go", function() wpmu.pkg.raise("click", "from-entry") end)
end }`, `
export function start(api) {
  wpmu.events.on("early", () => api.log("info", "early public"));
  wpmu.pkg.on("early", () => api.log("info", "early private"));
  wpmu.pkg.on("click", (what) => api.log("info", "widgets heard " + what));
  wpmu.pkg.raise("go");
  wpmu.pkg.raise("click", "from-widgets");
  const h = wpmu.pkg.on("off", () => api.log("info", "still on"));
  wpmu.pkg.off(h);
  wpmu.pkg.raise("off");
}`)
	other := twoLanguages(t, "demo/other", `
return { start = function(api)
  wpmu.pkg.on("click", function(what) api:log("info", "other heard " .. what) end)
  wpmu.pkg.on("go", function() api:log("info", "other heard go") end)
  wpmu.events.on("click", function(what) api:log("info", "other heard public " .. what) end)
  wpmu.pkg.raise("click", "forged-lua")
  wpmu.events.raise("click", "public")
end }`, `
export function start(api) {
  wpmu.pkg.raise("click", "forged-js");
  wpmu.pkg.raise("go");
}`)
	if _, err := h.Load(Spec{Dir: mine, With: []Spec{{Dir: other}}}); err != nil {
		t.Fatal(err, r.take())
	}
	got := logged(r.take())
	// "other" is loaded after "mine" (the order of findAll is by requirement, then as given, the main one first)
	want := map[string]int{
		"mine heard from-entry": 1, "widgets heard from-entry": 1, "mine heard from-widgets": 1, "widgets heard from-widgets": 1,
		"other heard forged-lua": 1, "other heard forged-js": 1, "other heard go": 1,
		"mine heard public public": 1, "other heard public public": 1,
		"early private": 1, // held for the also script until it started
	}
	seen := map[string]int{}
	for _, s := range got {
		seen[s]++
	}
	if fmt.Sprint(seen) != fmt.Sprint(want) {
		t.Errorf("got %v\nwant %v", seen, want)
	}
	if err := h.Unload(false); err != nil {
		t.Fatal(err)
	}
}

// Scripts that answer each other without end are stopped by an error, not by the client crashing.
func TestEventsThatNeverEnd(t *testing.T) {
	for _, api := range []string{"events", "pkg"} {
		h, r := newHost(t)
		dir := twoLanguages(t, "demo/loop", strings.ReplaceAll(`
return { start = function(api)
  wpmu.P.on("ping", function() wpmu.P.raise("pong") end)
  wpmu.P.on("self", function() wpmu.P.raise("self") end)
  wpmu.P.on("go", function() pcall(wpmu.P.raise, "self") api:log("info", "after lua") end)
end }`, ".P.", "."+api+"."), strings.ReplaceAll(`
export function start(api) {
  wpmu.P.on("pong", () => wpmu.P.raise("ping"));
  try { wpmu.P.raise("ping"); } catch (e) {}
  api.log("info", "after both");
  wpmu.P.raise("go");
  api.log("info", "after go");
  wpmu.P.on("jsself", () => wpmu.P.raise("jsself"));
  try { wpmu.P.raise("jsself"); } catch (e) {}
  api.log("info", "after js");
}`, ".P.", "."+api+"."))
		_, err := h.Load(Spec{Dir: dir})
		out := logged(r.take())
		if err != nil || !slices.Contains(out, "after js") {
			t.Error(api, err, out)
		}
	}
}

// While a package starts, what nobody listens for is held and delivered in order, in either of the two orders of
// languages; once every script has started nothing is kept.
func TestPackageRaiseBeforeListening(t *testing.T) {
	entry := map[string]string{
		"lua": `
return { start = function(api)
  wpmu.pkg.raise("n", 1) wpmu.pkg.raise("m", "a") wpmu.pkg.raise("n", 2, {})
  wpmu.pkg.on("ready", function() wpmu.pkg.raise("n", 3) wpmu.pkg.raise("now", "while starting") end)
  for i = 1, 40 do wpmu.pkg.raise("many", i) end
  wpmu.pkg.on("check", function() wpmu.pkg.raise("lost", 1) wpmu.pkg.raise("probe") end)
end }`,
		"js": `
export function start(api) {
  wpmu.pkg.raise("n", 1); wpmu.pkg.raise("m", "a"); wpmu.pkg.raise("n", 2, []);
  wpmu.pkg.on("ready", () => { wpmu.pkg.raise("n", 3); wpmu.pkg.raise("now", "while starting"); });
  for (let i = 1; i <= 40; i++) wpmu.pkg.raise("many", i);
  wpmu.pkg.on("check", () => { wpmu.pkg.raise("lost", 1); wpmu.pkg.raise("probe"); });
}`}
	also := map[string]string{
		"lua": `
return { start = function(api)
  local many = 0
  wpmu.pkg.on("n", function(i) api:log("info", "n " .. i) end)
  wpmu.pkg.on("m", function(s) api:log("info", "m " .. s) end)
  wpmu.pkg.on("many", function() many = many + 1 if many == 40 then api:log("info", "many 40") end end)
  wpmu.pkg.on("now", function(s) api:log("info", "now " .. s) end)
  wpmu.pkg.raise("ready")
  api:log("info", "also loaded")
  api:on("command", "check", function()
    wpmu.pkg.on("probe", function() wpmu.pkg.on("lost", function() api:log("info", "kept after start") end) end)
    wpmu.pkg.raise("check")
  end)
end }`,
		"js": `
export function start(api) {
  let many = 0;
  wpmu.pkg.on("n", (i) => api.log("info", "n " + i));
  wpmu.pkg.on("m", (s) => api.log("info", "m " + s));
  wpmu.pkg.on("many", () => { if (++many === 40) api.log("info", "many 40"); });
  wpmu.pkg.on("now", (s) => api.log("info", "now " + s));
  wpmu.pkg.raise("ready");
  api.log("info", "also loaded");
  api.on("command", "check", () => {
    wpmu.pkg.on("probe", () => wpmu.pkg.on("lost", () => api.log("info", "kept after start")));
    wpmu.pkg.raise("check");
  });
}`}
	for _, order := range [][2]string{{"lua", "js"}, {"js", "lua"}} {
		h, r := newHost(t)
		dir := t.TempDir()
		a, b := "a."+order[0], "b."+order[1]
		for name, body := range map[string]string{a: entry[order[0]], b: also[order[1]], ManifestName: `{"format":1,"id":"demo/early","kind":"world","version":"1.0.0","title":"T",
			"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}],"permissions":[{"name":"input"},{"name":"ui:commands"}],
			"entries":[{"lang":"` + order[0] + `","file":"` + a + `","priority":1,"requires":["entry-also"],"also":[{"lang":"` + order[1] + `","file":"` + b + `"}]}]}`} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := h.Load(Spec{Dir: dir}); err != nil {
			t.Fatal(order, err, r.take())
		}
		got := logged(r.take())
		// nobody hears "now" later than it is raised; "n 3" waits behind the held "n"s
		want := []string{"now while starting", "also loaded", "n 1", "m a", "n 2", "many 40", "n 3"}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%v:\n got %q\nwant %q", order, got, want)
		}
		if err := h.Line("check"); err != nil {
			t.Fatal(err)
		}
		if after := logged(r.take()); len(after) != 0 {
			t.Errorf("%v after the start: %q", order, after)
		}
	}
}
