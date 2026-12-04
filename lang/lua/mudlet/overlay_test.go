// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
)

// A package that writes into its own folder, as many Mudlet packages do: a settings file it
// rewrites, a plugin it downloads into a sub-folder, a cache file it appends to and a file of its
// own it deletes. Each world runs it from the one library copy through its own view
// (docs/design/25 1.4): every write lands in that world's data, the library copy never changes, and
// another world running the same copy sees none of it.
const overlayPkgXML = `<MudletPackage version="1.001"><ScriptPackage><Script isActive="yes" isFolder="no"><name>s</name><script>
local home = getMudletHomeDir() .. "/ov/"
function readAll(p) local f = io.open(p, "r"); if not f then return nil end; local s = f:read("*a"); f:close(); return s end
function settings() return readAll(home .. "settings.lua") end
function writeSettings(s) local f = assert(io.open(home .. "settings.lua", "w")); f:write(s); f:close() end
function download(name, body)
  if not lfs.attributes(home .. "plugins") then assert(lfs.mkdir(home .. "plugins")) end
  local f = assert(io.open(home .. "plugins/" .. name, "w")); f:write(body); f:close()
end
function plugins()
  local out = {}
  for n in lfs.dir(home .. "plugins") do if n ~= "." and n ~= ".." then out[#out + 1] = n end end
  table.sort(out)
  return table.concat(out, ",")
end
function appendCache(s) local f = assert(io.open(home .. "cache.txt", "a")); f:write(s); f:close() end
function forget() return os.remove(home .. "readme.txt") end
function exists(n) return lfs.attributes(home .. n) ~= nil end
okOther = pcall(function() assert(io.open(getMudletHomeDir() .. "/elsewhere.txt", "w")) end)
</script></Script></ScriptPackage></MudletPackage>`

func overlayLibrary(t *testing.T) string {
	t.Helper()
	lib := filepath.Join(t.TempDir(), "library", "ov", "1.0")
	for n, b := range map[string]string{
		"ov.xml":              overlayPkgXML,
		"settings.lua":        "color=red",
		"readme.txt":          "read me",
		"cache.txt":           "c0;",
		"plugins/builtin.lua": "-- shipped",
	} {
		p := filepath.Join(lib, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(b), 0o444); err != nil {
			t.Fatal(err)
		}
	}
	return lib
}

func loadOverlayPkg(t *testing.T, m *Layer, lib, data string) {
	t.Helper()
	a, err := mpkg.ReadFolder(lib)
	if err != nil {
		t.Fatal(err)
	}
	rec := mpkg.Record{Name: "ov", Kind: mpkg.KindMudlet, Path: lib, Data: data, Source: "test"}
	if err := m.LoadMudlet(rec, a, false); err != nil {
		t.Fatal(err)
	}
}

func TestPackageOverlayPerWorld(t *testing.T) {
	lib := overlayLibrary(t)
	dataRoot := t.TempDir()
	dataA, dataB := filepath.Join(dataRoot, "a", "data", "ov"), filepath.Join(dataRoot, "b", "data", "ov")
	rtA, a, _ := newTestLayer(t)
	rtB, b, _ := newTestLayer(t)
	loadOverlayPkg(t, a, lib, dataA)
	loadOverlayPkg(t, b, lib, dataB)

	// reads fall through to the library copy
	if got := eval(t, rtA, a, "settings()").String(); got != "color=red" {
		t.Fatalf("settings %q", got)
	}
	// world A writes, downloads, appends and deletes
	run(t, rtA, a, `writeSettings("color=blue")`)
	run(t, rtA, a, `download("mapper.lua", "-- mapper")`)
	run(t, rtA, a, `appendCache("c1;")`)
	run(t, rtA, a, `assert(forget())`)
	if got := eval(t, rtA, a, "settings()").String(); got != "color=blue" {
		t.Errorf("A settings %q", got)
	}
	if got := eval(t, rtA, a, "plugins()").String(); got != "builtin.lua,mapper.lua" {
		t.Errorf("A plugins %q", got)
	}
	if got := eval(t, rtA, a, `readAll(getMudletHomeDir() .. "/ov/cache.txt")`).String(); got != "c0;c1;" {
		t.Errorf("A cache %q", got)
	}
	if eval(t, rtA, a, `exists("readme.txt")`).String() != "false" {
		t.Error("A still sees the file it removed")
	}
	// the folder where earlier builds kept it names the same view
	if got := eval(t, rtA, a, `readAll(getMudletHomeDir() .. "/packages/ov/settings.lua")`).String(); got != "color=blue" {
		t.Errorf("/profile/packages/ov: %q", got)
	}

	// world B sees none of it
	if got := eval(t, rtB, b, "settings()").String(); got != "color=red" {
		t.Errorf("B sees A's settings: %q", got)
	}
	if got := eval(t, rtB, b, "plugins()").String(); got != "builtin.lua" {
		t.Errorf("B sees A's plugin: %q", got)
	}
	if eval(t, rtB, b, `exists("readme.txt")`).String() != "true" {
		t.Error("B lost a file A removed")
	}
	run(t, rtB, b, `download("other.lua", "-- b")`)
	if got := eval(t, rtA, a, "plugins()").String(); got != "builtin.lua,mapper.lua" {
		t.Errorf("A sees B's plugin: %q", got)
	}

	// the library copy is unchanged; A's writes and whiteout are in A's data
	if b, _ := os.ReadFile(filepath.Join(lib, "settings.lua")); string(b) != "color=red" {
		t.Errorf("library copy changed: %q", b)
	}
	if _, err := os.Stat(filepath.Join(lib, "plugins", "mapper.lua")); !os.IsNotExist(err) {
		t.Error("a write reached the library copy")
	}
	if b, _ := os.ReadFile(filepath.Join(dataA, "settings.lua")); string(b) != "color=blue" {
		t.Errorf("A's data: %q", b)
	}
	if _, err := os.Stat(filepath.Join(dataA, ".wh.readme.txt")); err != nil {
		t.Errorf("no whiteout for the removed file: %v", err)
	}

	// a package still may not reach outside its folder
	if eval(t, rtA, a, "okOther").String() != "false" {
		t.Error("wrote outside its folder")
	}
	// nor make the view's records
	if v := eval(t, rtA, a, `io.open(getMudletHomeDir() .. "/ov/.wh.settings.lua", "w")`).String(); v != "nil" {
		t.Errorf("made a whiteout: %s", v)
	}
	if !strings.HasPrefix(dataA, dataRoot) {
		t.Fatal("setup")
	}
}

// After a reset (the world's data removed), the package sees its own files again.
func TestPackageOverlayReset(t *testing.T) {
	lib := overlayLibrary(t)
	data := filepath.Join(t.TempDir(), "data", "ov")
	rt, m, _ := newTestLayer(t)
	loadOverlayPkg(t, m, lib, data)
	run(t, rt, m, `writeSettings("color=green"); assert(forget())`)
	m.Unload(mpkg.Record{Name: "ov"}, false)
	if err := os.RemoveAll(data); err != nil {
		t.Fatal(err)
	}
	loadOverlayPkg(t, m, lib, data)
	if got := eval(t, rt, m, "settings()").String(); got != "color=red" {
		t.Errorf("after reset %q", got)
	}
	if eval(t, rt, m, `exists("readme.txt")`).String() != "true" {
		t.Error("removed file not back after reset")
	}
}
