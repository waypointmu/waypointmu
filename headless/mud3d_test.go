// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package headless

// 3D models (experimental): the host renderer under cairn.mud3d, in the whole engine.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	m3 "github.com/waypointmu/gmcpkg/mud3d"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
	"github.com/waypointmu/waypointmu/ui/mud3d"
)

const m3Lua = `
local function sum(s) local n = 0 for i = 1, #s do n = (n * 31 + s:byte(i)) % 1000003 end return #s .. " " .. n end
return { start = function(api)
  local raw = wpmu.ui._raw
  local bytes = api:read("models/box.m3b")
  api:log("info", "read " .. sum(bytes))
  local ship = raw.mud3d.load("models/ship.mud3d")
  local box = raw.mud3d.load("models/box.mud3d")
  local again = raw.mud3d.load(bytes)
  api:log("info", "info " .. ship.faces .. " " .. box.name .. " " .. tostring(box.hash == again.hash) .. " " .. tostring(box.id ~= again.id))
  for _, bad in ipairs({"nothing.mud3d", "{nonsense", "../x.mud3d", "\137M3B\r\n\26\nrubbish"}) do
    local ok, err = pcall(raw.mud3d.load, bad)
    api:log("info", "refused " .. tostring(ok) .. " " .. tostring(err))
  end
  raw.mud3d.configure({ limit = 1000000, budget = 5 })
  raw.mud3d.unload(again.id)
  raw.mud3d.unload("nothing")
  local tree = raw.wm.window({ id = "w" }, { id = "stage", widget = "canvas", props = { viewBox = {0, 0, 100, 75}, boxes = { a = {0, 0, 50, 37} } }, children = {
    { id = "a", widget = "mud3d", layout = { anchor = "a" }, props = { model = ship.id, heading = 30, pixels = 400, picture = "mine", alt = "A ship" } },
  } }).tree
  local function turn(h) raw.wm.patch(tree, { { op = "set_prop", node = "a", prop = "heading", value = h } }) end
  -- a change that rounds to the same view, then another degree
  api:timer(100, function() turn(30.2) turn(31) end)
end }`

const m3JS = `
// a read of a source file is text, of a compiled one bytes
const sum = (b) => b.length + " " + Array.from(b, (c) => (typeof c === "string" ? c.charCodeAt(0) : c))
  .reduce((n, c) => (n * 31 + c) % 1000003, 0);
export function start(api) {
  const raw = wpmu.ui._raw;
  const bytes = api.read("models/box.m3b");
  api.log("info", "read " + sum(bytes));
  const ship = raw.mud3d.load("models/ship.mud3d");
  const box = raw.mud3d.load("models/box.mud3d");
  const again = raw.mud3d.load("models/box.m3b");
  api.log("info", "info " + ship.faces + " " + box.name + " " + (box.hash === again.hash) + " " + (box.id !== again.id));
  for (const bad of ["nothing.mud3d", "{nonsense", "../x.mud3d"]) {
    try { raw.mud3d.load(bad); api.log("info", "refused true"); } catch (e) { api.log("info", "refused false " + e.message); }
  }
  raw.mud3d.configure({ limit: 1000000, budget: 5 });
  raw.mud3d.unload(again.id);
  raw.mud3d.unload("nothing");
  const tree = raw.wm.window({ id: "w" }, { id: "stage", widget: "canvas", props: { viewBox: [0, 0, 100, 75], boxes: { a: [0, 0, 50, 37] } }, children: [
    { id: "a", widget: "mud3d", layout: { anchor: "a" }, props: { model: ship.id, heading: 30, pixels: 400, picture: "mine", alt: "A ship" } },
  ] }).tree;
  const turn = (h) => raw.wm.patch(tree, [{ op: "set_prop", node: "a", prop: "heading", value: h }]);
  api.timer(100, () => { turn(30.2); turn(31); });
}`

func m3Files(t *testing.T) (ship, box []byte) {
	t.Helper()
	ship, err := os.ReadFile("../ui/mud3d/testdata/ship.mud3d")
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("../ui/mud3d/testdata/box.mud3d")
	if err != nil {
		t.Fatal(err)
	}
	if box, err = m3.Convert(src); err != nil {
		t.Fatal(err)
	}
	return ship, box
}

func sum(b []byte) string {
	n := 0
	for _, c := range b {
		n = (n*31 + int(c)) % 1000003
	}
	return fmt.Sprintf("%d %d", len(b), n)
}

var pictureName = regexp.MustCompile(`"picture":"([0-9a-f]{32}\?[^"]*)"|"prop":"picture","value":"([0-9a-f]{32}\?[^"]*)"`)

// pictures are the picture names the head was sent, in order.
func (r *rec) pictures() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, e := range r.events {
		for _, m := range pictureName.FindAllStringSubmatch(e, -1) {
			name := m[1] + m[2]
			var s string // the JSON escapes of &
			if json.Unmarshal([]byte(`"`+name+`"`), &s) == nil {
				out = append(out, s)
			}
		}
	}
	return out
}

func waitPictures(t *testing.T, r *rec, n int) []string {
	t.Helper()
	for range 300 {
		if p := r.pictures(); len(p) >= n {
			return p
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("pictures %v\n%s\n%v", r.pictures(), strings.Join(r.events, "\n"), r.take())
	return nil
}

func drive(t *testing.T, r *rec, boxBin []byte, faces int, refusals int) {
	t.Helper()
	first := waitPictures(t, r, 1)[0]
	logs := r.take()
	want := []string{"log info read " + sum(boxBin), fmt.Sprintf("log info info %d box true true", faces)}
	for _, w := range want {
		if !slices.Contains(logs, w) {
			t.Fatalf("missing %q in %q", w, logs)
		}
	}
	got := 0
	for _, l := range logs {
		if strings.HasPrefix(l, "log info refused false mud3d: ") {
			got++
		}
	}
	if got != refusals {
		t.Errorf("%d refusals of %d: %q", got, refusals, logs)
	}
	if _, err := mud3d.Shared.Request(first + "&w=320"); err != nil || !strings.Contains(first, "az=30&el=28&lod=3") {
		t.Fatalf("%q: %v", first, err)
	}
	// of the two changes the script then makes, only the one that rounds elsewhere is a new picture
	p := waitPictures(t, r, 2)
	time.Sleep(50 * time.Millisecond)
	if p = r.pictures(); len(p) != 2 || !strings.Contains(p[1], "az=31") {
		t.Errorf("pictures %v", p)
	}
}

func TestModels(t *testing.T) {
	ship, box := m3Files(t)
	parsed, err := mud3d.Parse(ship)
	if err != nil {
		t.Fatal(err)
	}
	before := mud3d.Shared.Stats()
	var hosts []*Host
	for lang, refusals := range map[string]int{"lua": 4, "js": 3} {
		t.Run(lang, func(t *testing.T) {
			dir := folder(t, "1.0.0", map[string]string{"main.lua": m3Lua, "main.js": m3JS})
			if err := os.Mkdir(filepath.Join(dir, "models"), 0o755); err != nil {
				t.Fatal(err)
			}
			for name, b := range map[string][]byte{"models/ship.mud3d": ship, "models/box.m3b": box} {
				if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			r := &rec{}
			h, err := New(Options{Emit: r, Report: r.report})
			if err != nil {
				t.Fatal(err)
			}
			hosts = append(hosts, h)
			if _, err := h.Load(Spec{Dir: dir, Lang: lang}); err != nil {
				t.Fatal(err)
			}
			drive(t, r, box, parsed.Faces, refusals)
		})
	}
	// two packages, two languages, two windows: one copy of each model
	if st := mud3d.Shared.Stats(); st.Models-before.Models != 2 || st.Loads-before.Loads != 4 {
		t.Errorf("shared: %+v", st)
	}
	for i, h := range hosts {
		if err := h.Unload(false); err != nil {
			t.Fatal(err)
		}
		if st := mud3d.Shared.Stats(); i == 0 && st.Models-before.Models != 2 {
			t.Errorf("one package stopped, the other holds them: %+v", st)
		}
		h.Close()
	}
	if st := mud3d.Shared.Stats(); st.Models != before.Models || st.Loads != before.Loads {
		t.Errorf("all freed: %+v", st)
	}
}

// Packed, a .mud3d ships as its source (compiled faces are no longer packed: .m3b is the container
// now, M3B.md); installed, its bytes are intact and the script's .mud3d name finds it.
func TestModelsInAnInstalledPackage(t *testing.T) {
	ship, _ := m3Files(t)
	box, err := os.ReadFile("../ui/mud3d/testdata/box.mud3d")
	if err != nil {
		t.Fatal(err)
	}
	parsed, _ := mud3d.Parse(ship)
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	for lang, refusals := range map[string]int{"lua": 4, "js": 3} {
		t.Run(lang, func(t *testing.T) {
			entry := map[string]string{"lua": "main.lua", "js": "main.js"}[lang]
			code := strings.ReplaceAll(map[string]string{"lua": m3Lua, "js": m3JS}[lang], "box.m3b", "box.mud3d")
			file := stdtest.File(t, key, "ships.mudcpk", `{"format":1,"id":"dev/me/ships","kind":"world","version":"1.0.0","title":"S","scope":"world",
				"targets":[{"platform":"waypointmu-engine","versions":">=0.0.0","sandbox":"enforced"}],
				"entries":[{"lang":"`+lang+`","file":"`+entry+`","priority":1}]}`,
				map[string]string{entry: code, "models/ship.mud3d": string(ship), "models/box.mud3d": string(box)})
			data := t.TempDir()
			mpkg.NewManager(mpkg.Options{DataDir: data, Asker: yes{}}).Install(mpkg.Request{World: "preview", Arg: file},
				func(msg string, err error) {
					if err != nil {
						t.Log(msg, err)
					}
				})
			r := &rec{}
			h, err := New(Options{Emit: r, Report: r.report, DataDir: data})
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			info, err := h.Load(Spec{ID: "dev/me/ships", Lang: lang})
			if err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(info.Dir, "models", "ship.mud3d"))
			if err != nil || sum(got) != sum(ship) {
				t.Errorf("installed model: %v", err)
			}
			drive(t, r, box, parsed.Faces, refusals)
		})
	}
}

type yes struct{}

func (yes) Confirm(_ mpkg.Consent, f func(bool)) { f(true) }
