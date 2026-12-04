// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

func TestLua51Patterns(t *testing.T) {
	L := glua.NewState()
	defer L.Close()
	st := L.GetGlobal("string").(*glua.LTable)
	InstallLua51Patterns(L, st)
	err := L.DoString(`
		local function eq(a, b, what)
			if a ~= b then error(what .. ": got " .. tostring(a) .. ", want " .. tostring(b), 2) end
		end
		eq(("margin: 10px;"):match("%f[%w%-]margin%s*:%s*([^;{}]+)"), "10px", "frontier")
		eq(("a qproperty-margin: 3px; margin: 4px"):match("%f[%w%-]margin%s*:%s*([^;{}]+)"), "4px", "frontier skip")
		local r, n = ("x margin:1px; y"):gsub("%s*%f[%w%-]margin[^;{}%*]*;?", "")
		eq(r, "x y", "gsub frontier"); eq(n, 1, "gsub count")
		eq(("THE (quick) fox"):find("%f[%a]%a+%f[%A]"), 1, "find frontier")
		eq(select(2, ("hello world"):find("o w")), 7, "plain find end")
		eq(("hello"):find("l", 1, true), 3, "plain")
		eq(("hello"):find(""), 1, "empty pattern")
		eq(("hello"):find("", 10), 6, "init past end (5.1 clamps)")
		eq(("hello"):match("(h)(e)(l)"), "h", "captures")
		eq(select(3, ("hello"):match("(h)(e)(l)")), "l", "third capture")
		eq(("hello"):match("()ll()"), 3, "position capture")
		eq(("key = value"):match("^(%w+)%s*=%s*(%w+)$"), "key", "anchored")
		eq(("f(a(b)c)d"):match("%b()"), "(a(b)c)", "balance")
		eq(("aaa"):match("a-"), "", "lazy")
		eq(("aaab"):match("a-b"), "aaab", "lazy to b")
		eq(select(2, ("abcabc"):find("(abc)%1")), 6, "back reference")
		eq((("abc"):gsub("%w", "%0%0")), "aabbcc", "gsub %0")
		eq((("hello world"):gsub("(%w+)", "<%1>")), "<hello> <world>", "gsub %1")
		eq((("hello world"):gsub("%w+", {hello = "HI"})), "HI world", "gsub table")
		eq((("hello world"):gsub("%w+", function(w) return #w end)), "5 5", "gsub function")
		eq((("abc"):gsub("", "-")), "-a-b-c-", "gsub empty")
		eq((("hello"):gsub("l", "L", 1)), "heLlo", "gsub max")
		eq((("100%"):gsub("%%", "%%%%")), "100%%", "gsub percent")
		eq((("^a^"):gsub("^%^", "")), "a^", "gsub anchored")
		local out = {}
		for k, v in ("a=1, b=2"):gmatch("(%w+)=(%w+)") do out[#out+1] = k .. v end
		eq(table.concat(out, ","), "a1,b2", "gmatch")
		local it = ("1 2 3"):gmatch("%d")
		eq(it(), "1", "gmatch direct 1"); eq(it(), "2", "gmatch direct 2")
		eq(("[x]"):match("[]]"), "]", "bracket ]")
		eq(("a-b"):match("[a%-]+"), "a-", "escaped dash")
		eq(("a\0b"):match("%z"), "\0", "%z")
		eq(("  x"):match("^%s*(.-)%s*$"), "x", "trim")
		eq(pcall(string.match, "x", "%"), false, "malformed")
		eq(pcall(string.match, "x", "[a"), false, "missing ]")
		eq(pcall(string.match, "x", "(()"), false, "unfinished capture")
	`)
	if err != nil {
		t.Fatal(err)
	}
}

func TestUTF8Patterns(t *testing.T) {
	L := glua.NewState()
	defer L.Close()
	u := L.NewTable()
	InstallUTF8Patterns(L, u)
	L.SetGlobal("utf8", u)
	err := L.DoString(`
		local function eq(a, b, what)
			if a ~= b then error(what .. ": got " .. tostring(a) .. ", want " .. tostring(b), 2) end
		end
		local s = "😀abc😀de"
		eq(utf8.find(s, "c"), 4, "plain find counts characters")
		eq(select(2, utf8.find(s, "c😀d")), 6, "plain find end")
		eq(utf8.find(s, "😀", 2), 5, "init in characters")
		eq(utf8.find(s, "b.d"), nil, "no match")
		eq(select(2, utf8.find(s, "c.d")), 6, ". is one character")
		eq(utf8.match(s, "()d"), 6, "position capture")
		eq(utf8.match("héllo wörld", "%a+", 7), "wörld", "Unicode letters")
		eq(utf8.match("ÀÉ", "%u+"), "ÀÉ", "Unicode upper")
		eq((utf8.gsub("aéb", ".", "%0-")), "a-é-b-", "gsub per character")
		eq((utf8.gsub("aéb", "[à-ê]", "E")), "aEb", "range by code point")
		local out = {}
		for c in utf8.gmatch("日本語", ".") do out[#out+1] = c end
		eq(#out, 3, "gmatch characters")
		eq((utf8.gsub("a\255b", "b", "c")), "a\255c", "invalid bytes kept")
	`)
	if err != nil {
		t.Fatal(err)
	}
}
