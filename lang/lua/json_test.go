// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package lua

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/perm"
)

// runChecks runs Lua that asserts; the script's own error names the failing line.
func runChecks(t *testing.T, src string) {
	t.Helper()
	r, _ := newRT(t, Options{Front: "gui"})
	if err := r.Exec("w", `
local function eq(got, want) if got ~= want then error("got " .. tostring(got) .. " want " .. tostring(want), 2) end end
local function fails(part, f, ...) local ok, e = pcall(f, ...); if ok then error("no error for " .. part, 2) end
  if not tostring(e):find(part, 1, true) then error("error " .. tostring(e) .. " lacks " .. part, 2) end end
`+src); err != nil {
		t.Fatal(err)
	}
}

func TestJSONLua(t *testing.T) {
	runChecks(t, `
-- order: as first set, integer-like keys first and ascending
eq(json.encode({ z = 1, a = 2, m = { y = 1, b = 2 } }), '{"z":1,"a":2,"m":{"y":1,"b":2}}')
local t = {}; t.b = 1; t["10"] = 2; t.a = 3; t["2"] = 4
eq(json.encode(t), '{"2":4,"10":2,"b":1,"a":3}')
eq(json.encode(t, { sortKeys = true }), '{"10":2,"2":4,"a":3,"b":1}')
t.b = 5; eq(json.encode(t), '{"2":4,"10":2,"b":5,"a":3}')
t.b = nil; t.c = 1; t.b = 6 -- unlike JavaScript, a key set again keeps its old place
eq(json.encode(t), '{"2":4,"10":2,"b":6,"a":3,"c":1}')

-- empty array against empty object, and tags
eq(json.encode({}), '{}')
eq(json.encode(json.array()), '[]')
eq(json.encode(json.object({})), '{}')
eq(json.encode({ 1, 2 }), '[1,2]')
eq(json.encode(json.object({ "a", "b" })), '{"1":"a","2":"b"}')
eq(json.encode({ [1] = 1, [3] = 3 }), '{"1":1,"3":3}')
eq(json.encode(json.array({ [1] = 1, [3] = 3 })), '[1,null,3]')
fails("array may only", json.encode, json.array({ a = 1 }))
eq(json.encode(setmetatable({}, { __jsonarray = true })), '[]')

-- null, numbers, strings
eq(json.encode(nil), 'null')
eq(json.encode({ a = json.null, b = 1 }), '{"a":null,"b":1}')
eq(json.encode({ 1, json.null, 3 }), '[1,null,3]')
eq(tostring(json.null), "null")
eq(json.encode({ 0/0, 1/0, -1/0 }), '[null,null,null]')
eq(json.encode({ -0.0, 1.5, 100, 1e21, 1e-7 }), '[0,1.5,100,1e+21,1e-7]')
eq(json.encode('a"\\\n\1</'), '"a\\"\\\\\\n\\u0001</"')
eq(json.encode({ a = { 1 } }, { indent = 2 }), '{\n  "a": [\n    1\n  ]\n}')

-- decode keeps order, marks arrays, and writes back what it read
local text = '{"z":[],"a":{},"k":[1,null,{"q":true,"b":"\\u00e9\\ud83d\\ude00"}],"1":2}'
local v = json.decode(text)
eq(v.k[2], json.null); eq(#v.k, 3); eq(v.k[3].b, "\195\169\240\159\152\128")
eq(json.encode(v), '{"1":2,"z":[],"a":{},"k":[1,null,{"q":true,"b":"\195\169\240\159\152\128"}]}')
eq(json.decode('{"a":null}').a, nil); eq(json.encode(json.decode('{"a":null}')), '{}')
eq(json.encode(json.decode('{"a":null,"b":[]}', { keepNull = true })), '{"a":null,"b":[]}')
eq(json.decode('null'), nil); eq(json.decode('null', { keepNull = true }), json.null)
eq(json.decode('{"a":1,"a":2}').a, 2)
eq(json.decode('{"a":1,"a":null}').a, nil)
eq(json.decode('3.5'), 3.5)

-- errors and limits
fails("not JSON at byte", json.decode, '{"a":}')
fails("not JSON", json.decode, '[1] x')
fails("not JSON", json.decode, '')
fails("must be a string", json.decode, 5)
fails("128 deep", json.decode, string.rep("[", 200) .. string.rep("]", 200))
fails("200000 values", json.decode, "[" .. string.rep("1,", 200000) .. "1]")
fails("bytes", json.decode, '"' .. string.rep("x", 1000000) .. string.rep("y", 1000000) .. string.rep("z", 1000000) .. string.rep("w", 1000000) .. string.rep("v", 300000) .. '"')
local loop = {}; loop.me = loop
fails("contains itself", json.encode, loop)
local shared = { 1 }; eq(json.encode({ shared, shared }), '[[1],[1]]')
local deep = {}; for _ = 1, 200 do deep = { deep } end
fails("128 deep", json.encode, deep)
fails("cannot be written", json.encode, { f = print })
fails("as text and as a number", json.encode, { [1] = 1, ["1"] = 2 })
`)
}

func TestCodecsAndStdlibLua(t *testing.T) {
	runChecks(t, `
eq(base64.encode("hi\255\0"), "aGn/AA==")
eq(base64.encode("hi\255\0", { url = true }), "aGn_AA")
eq(base64.decode("aGn_AA"), "hi\255\0"); eq(base64.decode("aGn/\nAA=="), "hi\255\0")
fails("not base64", base64.decode, "@@")
eq(hex.encode("hi\255"), "6869ff"); eq(hex.decode("6869FF"), "hi\255"); fails("hexadecimal", hex.decode, "6")
eq(url.encode("a b&c=é"), "a%20b%26c%3D%C3%A9"); eq(url.decode("a%20b+"), "a b+"); fails("percent", url.decode, "%zz")
local u = url.parse("https://me:pw@h.test:8/p%20q?x=1&x=2&y=a+b#f")
eq(u.scheme, "https"); eq(u.user, "me"); eq(u.host, "h.test"); eq(u.port, "8"); eq(u.path, "/p q"); eq(u.fragment, "f")
eq(u.params.x, "1"); eq(u.params.y, "a b")
eq(color.parse("hsl(0, 100%, 50%)").hex, "#ff0000")
eq(color.parse("#11223344").hex, "#11223344"); eq(color.parse("#11223344").a, 68); eq(color.parse("#abc").hex, "#aabbcc")
eq(color.parse("red").r, 255); eq(color.parse("nonsense"), nil)
eq(color.hex(255, 128, 0), "#ff8000"); eq(color.hex(300, -1, 0, 128), "#ff000080")

local p = string.split("a,b,,c", ","); eq(#p, 4); eq(p[3], ""); eq(("x y"):split()[2], "y")
eq(#string.split("abc", ""), 3); eq(string.split("a.b", ".")[2], "b")
p = string.split("a1b22c", "%d+", true); eq(table.concat(p, "|"), "a|b|c")
fails("empty text", string.split, "ab", "x*", true)
eq(("  a b \n"):trim(), "a b")

local src = { z = 1, a = { 1, 2 } }; src.self = src
local c = table.deepcopy(src); eq(c.self, c); eq(c.a[2], 2); eq(c.a == src.a, false)
eq(json.encode(table.deepcopy({ z = 1, a = 2 })), '{"z":1,"a":2}')

local s = "h\195\169\240\159\152\128!"
eq(utf8.len(s), 4); eq(utf8.sub(s, 2, 3), "\195\169\240\159\152\128"); eq(utf8.sub(s, -1), "!"); eq(utf8.sub(s, 3, 2), "")
eq(utf8.char(104, 233, 128512), "h\195\169\240\159\152\128"); eq(utf8.codepoint(s, 2), 233)
eq(select("#", utf8.codepoint(s, 1, -1)), 4)
eq(utf8.offset(s, 3), 4); eq(utf8.offset(s, -1), 8); eq(utf8.offset(s, 9), nil); eq(utf8.offset(s, 0, 3), 2)
local n = 0; for _, cp in utf8.codes(s) do n = n + cp end; eq(n, 104 + 233 + 128512 + 33)
local chars = 0; for _ in s:gmatch(utf8.charpattern) do chars = chars + 1 end; eq(chars, 4)
local bad, at = utf8.len("a\255"); eq(bad, nil); eq(at, 2)
eq(utf8.upper("\195\169"), "\195\137"); eq(utf8.reverse("a\195\169"), "\195\169a")
`)
}

func TestJSONAndCodecsJavaScript(t *testing.T) {
	clk := core.NewFakeClock(time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
	loop := core.NewLoop(core.LoopOptions{Clock: clk, Workers: core.InlineWorkers})
	t.Cleanup(func() { _ = loop.Close() })
	var out []string
	rs, err := js.New(js.Options{Loop: loop, Front: "gui", Log: func(_, _, text string) { out = append(out, text) }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rs.Close)
	var lerr error
	rs.World("w").Load(perm.Principal{Kind: perm.WorldPkg, ID: "json"}, js.Package{Files: map[string]string{"main.js": `
const say = (f) => { try { wpmu.log.info(String(f())); } catch (e) { wpmu.log.info("err " + e.message); } };
say(() => json.encode({ z: 1, a: [], m: {}, n: null, x: NaN, 2: "i" }));
say(() => json.encode({ z: 1, a: 2 }, { sortKeys: true }));
say(() => json.encode([1], { indent: 2 }));
say(() => JSON.stringify(json.decode('{"z":1,"a":[null],"o":{}}')));
say(() => json.decode('{"a":}'));
say(() => base64.decode(base64.encode("é")) + hex.encode("A") + url.encode("a b") + color.parse("red").hex);
say(() => base64.decode("/w=="));
say(() => url.parse("http://h.test/?q=1").params.q);
`}, Entry: "main.js"}, func(_ *js.Realm, err error) { lerr = err })
	loop.RunUntilIdle()
	if lerr != nil {
		t.Fatal(lerr)
	}
	want := []string{
		`{"2":"i","z":1,"a":[],"m":{},"n":null,"x":null}`,
		`{"a":2,"z":1}`,
		"[\n  1\n]",
		`{"z":1,"a":[null],"o":{}}`,
		"err json.decode: not JSON at byte 6",
		"é41a%20b#ff0000",
		"err base64.decode: the result is not UTF-8",
		"1",
	}
	if len(out) != len(want) {
		t.Fatalf("lines: %q", out)
	}
	for i, w := range want {
		if ok := out[i] == w || strings.HasPrefix(w, "err ") && strings.Contains(out[i], strings.TrimPrefix(w, "err ")); !ok {
			t.Errorf("line %d: got %q want %q", i, out[i], w)
		}
	}
}
