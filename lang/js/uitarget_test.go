//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/gfx"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

type frameRec struct {
	frames []gfx.SurfaceID
	clears []gfx.SurfaceID
}

func (f *frameRec) Present(world, owner string, id gfx.SurfaceID, list []byte) {
	f.frames = append(f.frames, id)
}
func (f *frameRec) Clear(world, owner string, id gfx.SurfaceID) { f.clears = append(f.clears, id) }

// targetRig is a client rig with a window manager that has the text area and a few windows of
// other packages, on the given front.
type targetRig struct {
	*clientRig
	m    *wm.WM
	sink *frameRec
}

func newTargetRig(t *testing.T, front string) *targetRig {
	c := &clientRig{worlds: &fakeWorlds{}, screen: &screenRec{offered: map[string]Screen{}}, answer: perm.DenyAnswer}
	c.pm = perm.NewManager(perm.Options{Asker: askerOf(func(q perm.Question, done func(perm.Answer)) { c.asked = append(c.asked, q); done(c.answer) })})
	m, err := wm.New(wm.Options{Trees: ui.NewTrees(ui.Options{}), Session: "s-alpha"})
	if err != nil {
		t.Fatal(err)
	}
	m.AttachHead(wm.HeadInfo{ID: "gui", Front: "gui", W: 120, H: 40})
	for owner, id := range map[string]string{"pkg:mu/typhon/nexus-ui": "map", "pkg:mu/typhon/other": "log", "pkg:c/waypointmu/waypoint-chat": "messages", "pkg:alpha": "panel"} {
		if _, err := m.OpenWindow(ui.Owner(owner), wm.WindowSpec{ID: id, Title: id, Surface: wm.Float, Regions: []string{"feed"}}, nil); err != nil {
			t.Fatal(err)
		}
	}
	rec := &frameRec{}
	c.rig = newRig(t, func(o *Options) {
		o.Perm, o.Front = c.pm, front
		o.Storage = NewStores(t.TempDir()).Open
		o.WM = func(string) *wm.WM { return m }
		o.Surface = rec
		o.OnSlots = func(string) {}
	})
	return &targetRig{c, m, rec}
}

// pkg loads a world package with the principal's flags and grants caps.
func (g *targetRig) pkg(id string, official, pushed bool, caps ...perm.Capability) *Realm {
	g.t.Helper()
	p := perm.Principal{Kind: perm.WorldPkg, ID: id, World: "alpha", Official: official, Pushed: pushed}
	g.pm.SetManifest(p, caps)
	for _, k := range caps {
		if err := g.pm.Grant(p, k, true); err != nil {
			g.t.Fatalf("grant %s: %v", k, err)
		}
	}
	var realm *Realm
	g.rs.World("alpha").Load(p, Package{Files: map[string]string{"main.js": "export function start() {}"}, Entry: "main.js"}, func(r *Realm, err error) {
		if err != nil {
			g.t.Fatal(err)
		}
		realm = r
	})
	g.loop.RunUntilIdle()
	return realm
}

const btns = `{title: "Exits", items: [{id: "n", label: "N", run() {}}]}`

func TestTargetAddressingAPI(t *testing.T) {
	g := newTargetRig(t, "gui")
	r := g.pkg("alpha", false, false, perm.UIOverlay)
	// the text area by every name, long form and bracket shorthand; normalised in list()
	for _, addr := range []string{"window:textport", "window:console", "window:main", "world:alpha/window:textport", "world[alpha].window[textport]", "window[main]"} {
		if got := g.run(r, `wpmu.ui.target("`+addr+`").put("hud", `+btns+`)`); got != "null" {
			t.Fatalf("%s: %s", addr, got)
		}
	}
	if got := g.run(r, `wpmu.ui.target("window:textport").list().map(e => e.target + "|" + e.window + "|" + e.mode)`); got != `["window:textport|textport|inline"]` {
		t.Fatalf("one item, one normalised address: %s", got)
	}
	// the caller's own window by its bare id, by key, and with a region
	if got := g.run(r, `wpmu.ui.target("window:panel#feed").put("a", `+btns+`)`); got != "null" {
		t.Fatalf("shorthand + declared region: %s", got)
	}
	if got := g.run(r, `wpmu.ui.target("window:pkg:alpha/panel#top").put("b", `+btns+`)`); got != "null" {
		t.Fatalf("full key + built-in region: %s", got)
	}
	if got := g.run(r, `wpmu.ui.target("world[alpha].window[pkg:alpha/panel].region[feed]").list().map(e => e.target)`); got != `["window:pkg:alpha/panel#feed"]` {
		t.Fatalf("bracket form: %s", got)
	}
	// clear errors
	for addr, want := range map[string]string{
		`window:nope`:                    "no such window",
		`window:pkg:alpha/panel#nowhere`: "no such region",
		`window:pkg:alpha/gone`:          "no such window",
		`window:`:                        "address",
		`door:x`:                         "expected shell:<slot> or window:",
		`window[panel].shell[x]`:         "one window",
		`world[alpha].region[x]`:         "region[..] follows window[..]",
		`window:textport#Bad Region`:     "region",
	} {
		if got := g.run(r, `wpmu.ui.target("`+addr+`").put("x", `+btns+`)`); !strings.Contains(got, want) {
			t.Errorf("%s: want %q, got %s", addr, want, got)
		}
	}
	// the shorthand never reaches another package's window of the same name
	if got := g.run(r, `wpmu.ui.target("window:map").put("x", `+btns+`)`); !strings.Contains(got, "no such window") {
		t.Errorf("a bare id is the caller's own window: %s", got)
	}
	// windows(): names, keys, regions
	if got := g.run(r, `wpmu.ui.windows().map(w => w.key).sort().join(",")`); !strings.Contains(got, "textport") || !strings.Contains(got, "pkg:alpha/panel") || !strings.Contains(got, "pkg:c/waypointmu/waypoint-chat/messages") {
		t.Fatal(got)
	}
	if got := g.run(r, `wpmu.ui.windows().find(w => w.key == "pkg:alpha/panel").regions.join()`); got != `"content,top,bottom,left,right,feed"` {
		t.Fatal(got)
	}
}

func TestTargetPermissionsByTarget(t *testing.T) {
	g := newTargetRig(t, "gui")
	spec := `{title: "T", items: [{id: "a", label: "A", run() {}}]}`
	// own window and a same-namespace window: ui:overlay, and no warning for a third party
	r := g.pkg("mu/typhon/quest", false, false, perm.UIOverlay)
	for _, ok := range []string{`window:pkg:mu/typhon/nexus-ui/map`, `window:pkg:mu/typhon/other/log#feed`} {
		if got := g.run(r, `wpmu.ui.target("`+ok+`").put("x", `+spec+`)`); got != "null" {
			t.Errorf("same namespace %s: %s", ok, got)
		}
	}
	if lvl, _ := perm.Warning(perm.Principal{Kind: perm.WorldPkg, ID: "mu/typhon/quest"}, perm.UIOverlay); lvl != perm.WarnNone {
		t.Error("ui:overlay on own windows must not warn")
	}
	// another namespace needs ui:overlay.other:<that window>, and the grant covers that window only
	if got := g.run(r, `wpmu.ui.target("window:pkg:c/waypointmu/waypoint-chat/messages").put("x", `+spec+`)`); !strings.Contains(got, "ui:overlay.other:pkg:c/waypointmu/waypoint-chat/messages") {
		t.Fatalf("other namespace without the permission: %s", got)
	}
	exact := g.pkg("mu/typhon/exact", false, false, perm.OverlayOtherCap("pkg:c/waypointmu/waypoint-chat/messages", "feed"))
	if got := g.run(exact, `wpmu.ui.target("window:pkg:c/waypointmu/waypoint-chat/messages#feed").put("x", `+spec+`)`); got != "null" {
		t.Errorf("the exact window and region: %s", got)
	}
	for _, other := range []string{`window:pkg:c/waypointmu/waypoint-chat/messages#top`, `window:pkg:c/waypointmu/waypoint-chat/messages`, `window:pkg:typhon/../x/y`, `window:textport`} {
		if got := g.run(exact, `wpmu.ui.target("`+other+`").put("y", `+spec+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("a different target must not be allowed: %s: %s", other, got)
		}
	}
	whole := g.pkg("mu/typhon/whole", false, false, perm.OverlayOtherCap("pkg:c/waypointmu/waypoint-chat/messages", ""))
	if got := g.run(whole, `wpmu.ui.target("window:pkg:c/waypointmu/waypoint-chat/messages#feed").put("x", `+spec+`)`); got != "null" {
		t.Errorf("a window grant covers its regions: %s", got)
	}
	blank := g.pkg("mu/typhon/blank", false, false, perm.UIOverlayOther)
	for _, w := range []string{"pkg:c/waypointmu/waypoint-chat/messages"} {
		if got := g.run(blank, `wpmu.ui.target("window:`+w+`").put("x", `+spec+`)`); got != "null" {
			t.Errorf("blank ui:overlay.other covers any window: %s", got)
		}
	}
	// the text area: inline and edge need ui:overlay; over needs ui:overlay.cover
	over := `{title: "T", mode: "over", anchor: "ne", items: [{id: "a", label: "A", run() {}}]}`
	if got := g.run(r, `wpmu.ui.target("window:textport").put("x", `+over+`)`); !strings.Contains(got, "ui:overlay.cover") {
		t.Fatalf("over the text without ui:overlay.cover: %s", got)
	}
	if got := g.run(r, `wpmu.ui.target("window:textport").put("x", {title: "T", mode: "edge", anchor: "s", items: []})`); got != "null" {
		t.Errorf("edge on the text area needs only ui:overlay: %s", got)
	}
	cov := g.pkg("mu/typhon/cover", false, false, perm.UIOverlayCover)
	if got := g.run(cov, `wpmu.ui.target("window:textport").put("x", `+over+`)`); got != "null" {
		t.Errorf("over the text with ui:overlay.cover: %s", got)
	}
	// shell slots: by slot; the exact grant allows that slot only
	sl := g.pkg("mu/typhon/slot", false, false, perm.SlotCap("status.right"))
	if got := g.run(sl, `wpmu.ui.slot.set("status.right", "x", `+btns+`)`); got != "null" {
		t.Errorf("exact slot: %s", got)
	}
	if got := g.run(sl, `wpmu.ui.slot.set("status.left", "x", `+btns+`)`); !strings.Contains(got, "ui:slot:status.left") {
		t.Errorf("another slot: %s", got)
	}
	if got := g.run(sl, `wpmu.ui.target("shell:input.above").put("x", `+btns+`)`); !strings.HasPrefix(got, "error") {
		t.Errorf("target form, another slot: %s", got)
	}
	bar := g.pkg("mu/typhon/bar", false, false, perm.BarCap("input.above"))
	if got := g.run(bar, `wpmu.ui.bar.set("x", `+btns+`)`); got != "null" {
		t.Errorf("exact ui:bar: %s", got)
	}
	// the permission the call needs, as scripts and prompts ask for it
	if got := g.run(r, `wpmu.ui.target("window:pkg:c/waypointmu/waypoint-chat/messages#feed").need().permission`); got != `"ui:overlay.other:pkg:c/waypointmu/waypoint-chat/messages#feed"` {
		t.Error(got)
	}
	if got := g.run(r, `wpmu.ui.target("window:textport").need("over").warningLevel`); got != "1" {
		t.Errorf("a third party covering the text gets the warning: %s", got)
	}
}

func TestTargetOfficialAndGameOrigin(t *testing.T) {
	g := newTargetRig(t, "gui")
	// an official package needs no prompt and no grant for the plain shell slots...
	off := g.pkg("c/waypointmu/waypoint-room", true, false)
	if got := g.run(off, `wpmu.ui.bar.set("exits", `+btns+`)`); got != "null" {
		t.Errorf("official ui:bar without a prompt: %s", got)
	}
	if got := g.run(off, `wpmu.ui.slot.set("status.left", "x", `+btns+`)`); got != "null" {
		t.Errorf("official ui:slot without a prompt: %s", got)
	}
	// ...but never for the text area or another namespace's window
	if got := g.run(off, `wpmu.ui.target("window:textport").put("x", {title: "T", mode: "over", items: []})`); !strings.Contains(got, "ui:overlay.cover") {
		t.Errorf("official over the text: %s", got)
	}
	if got := g.run(off, `wpmu.ui.target("window:pkg:mu/typhon/nexus-ui/map").put("x", `+btns+`)`); !strings.Contains(got, "ui:overlay.other") {
		t.Errorf("official on another namespace's window: %s", got)
	}
	// and gets no warning, whatever it asks
	for _, c := range []perm.Capability{perm.UISlot, perm.UIBar, perm.UIOverlayCover, perm.UIOverlayOther, perm.SlotCap("input.above")} {
		if lvl, w := perm.Warning(perm.Principal{Kind: perm.WorldPkg, ID: "c/waypointmu/x", Official: true}, c); lvl != perm.WarnNone || w != "" {
			t.Errorf("official %s warned: %q", c, w)
		}
	}
	// a package a game delivered is never granted cover or other, and may ask for slots
	push := perm.Principal{Kind: perm.WorldPkg, ID: "mu/typhon/offer", World: "alpha", Pushed: true}
	for _, c := range []perm.Capability{perm.UIOverlayCover, perm.UIOverlayOther, perm.OverlayOtherCap("pkg:mu/typhon/nexus-ui/map", "")} {
		if g.pm.Check(push, c) != perm.Deny || g.pm.Grant(push, c, true) == nil {
			t.Errorf("a game-delivered package holds %s", c)
		}
	}
	if err := g.pm.Grant(push, perm.SlotCap("input.above"), true); err != nil {
		t.Errorf("a game-delivered package may ask for a slot: %v", err)
	}
	// the game's own content holds nothing
	game := perm.Principal{Kind: perm.Game, ID: "g", World: "alpha"}
	for _, c := range []perm.Capability{perm.UISlot, perm.SlotCap("input.above"), perm.UIBar, perm.UIOverlay, perm.UIOverlayCover, perm.UIOverlayOther} {
		if g.pm.Check(game, c) != perm.Deny {
			t.Errorf("game content holds %s", c)
		}
	}
}

func TestTargetWarningText(t *testing.T) {
	third := perm.Principal{Kind: perm.WorldPkg, ID: "mu/typhon/x"}
	for c, want := range map[perm.Capability]struct {
		lvl perm.WarnLevel
		in  string
	}{
		perm.UISlot:                  {perm.WarnHard, "ANY part of your screen"},
		perm.UIBar:                   {perm.WarnHard, "ANY part of your screen"},
		perm.UIOverlayOther:          {perm.WarnHard, "ANY window of ANY other package"},
		perm.UIOverlayCover:          {perm.WarnNormal, "draw over your game text"},
		perm.SlotCap("status.right"): {perm.WarnNormal, "(status.right)"},
		perm.OverlayOtherCap("dev/a/b/c", "feed"): {perm.WarnNormal, "(dev/a/b/c#feed)"},
		perm.UIOverlay: {perm.WarnNone, ""},
	} {
		lvl, text := perm.Warning(third, c)
		if lvl != want.lvl || !strings.Contains(text, want.in) {
			t.Errorf("%s: %v %q", c, lvl, text)
		}
		if lvl != perm.WarnNone && !strings.Contains(text, "This package is not from WaypointMU.") {
			t.Errorf("%s: wording %q", c, text)
		}
	}
}

func TestTargetItemsLimitsAndFronts(t *testing.T) {
	g := newTargetRig(t, "gui")
	r := g.pkg("alpha", false, false, perm.UIOverlay)
	for i := 0; i < 16; i++ {
		tg := `window:textport#content`
		if i >= 4 {
			tg = `window:pkg:alpha/panel`
		}
		if i >= 8 {
			tg = `window:pkg:alpha/panel#feed`
		}
		if i >= 12 {
			tg = `window:pkg:alpha/panel#top`
		}
		if got := g.run(r, `wpmu.ui.target("`+tg+`").put("i`+string(rune('a'+i))+`", `+btns+`)`); got != "null" {
			t.Fatalf("item %d: %s", i, got)
		}
	}
	if got := g.run(r, `wpmu.ui.target("window:pkg:alpha/panel#left").put("zz", `+btns+`)`); !strings.Contains(got, "16 items") {
		t.Errorf("the 17th item: %s", got)
	}
	if got := g.run(r, `wpmu.ui.target("window:textport#content").put("fifth", `+btns+`)`); !strings.Contains(got, "4 entries") {
		t.Errorf("the 5th entry on a target: %s", got)
	}
	for _, bad := range []string{
		`{items: []}`, // no title
		`{title: "T", mode: "float", items: []}`,
		`{title: "T", anchor: "middle", items: []}`,
		`{title: "T", size: {w: 3}, items: []}`,
		`{title: "T", mode: "over", size: {w: "60%"}, items: []}`,
		`{title: "T", interactive: true, items: []}`,
		`{title: "T", opacity: 2, items: []}`,
	} {
		if got := g.run(r, `wpmu.ui.target("window:pkg:alpha/panel").put("bad", `+bad+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("%s accepted: %s", bad, got)
		}
	}
	// a shell slot takes no window options
	r2 := g.pkg("alpha2", false, false, perm.UISlot)
	if got := g.run(r2, `wpmu.ui.slot.set("status.left", "x", {mode: "over", items: []})`); !strings.HasPrefix(got, "error") {
		t.Errorf("mode on a shell slot: %s", got)
	}
	// the engine keeps what was asked; the head draws over items at 85 percent unless the player allows dimming
	if got := g.run(r2, `0`); got != "0" {
		t.Fatal(got)
	}
	ov := g.pkg("alpha3", false, false, perm.UIOverlayCover)
	if got := g.run(ov, `wpmu.ui.target("window:textport").put("o", {title: "T", mode: "over", opacity: 1, items: []})`); got != "null" {
		t.Fatal(got)
	}
	for _, e := range g.rs.Slots("alpha") {
		if e.Package == "alpha3" && e.Opacity != 1 { // the head caps it at MaxOverOpacity
			t.Errorf("over opacity %v", e.Opacity)
		}
	}

	// other fronts: targets() says what is coming, and put fails with 'not available ... yet'
	for _, front := range []string{"tui", "mobile"} {
		f := newTargetRig(t, front)
		fr := f.pkg("alpha", false, false, perm.UIOverlay, perm.UISlot)
		if got := f.run(fr, `wpmu.ui.targets().shell["input.above"].status`); got != `"not available yet"` {
			t.Errorf("%s input.above: %s", front, got)
		}
		if got := f.run(fr, `wpmu.ui.targets().modes.over.status`); got != `"not available"` {
			t.Errorf("%s over: %s", front, got)
		}
		if got := f.run(fr, `wpmu.ui.target("shell:input.above").put("x", `+btns+`)`); !strings.Contains(got, "not available on this front end yet") {
			t.Errorf("%s shell put: %s", front, got)
		}
		if got := f.run(fr, `wpmu.ui.target("window:textport").put("x", `+btns+`)`); !strings.Contains(got, "not available on this front end yet") {
			t.Errorf("%s window put: %s", front, got)
		}
	}
	if got := g.run(r, `wpmu.ui.targets().modes.over.status + wpmu.ui.targets().content.canvas.status`); got != `"availableavailable"` {
		t.Errorf("gui: %s", got)
	}
}

func TestTargetCanvas(t *testing.T) {
	g := newTargetRig(t, "gui")
	r := g.pkg("alpha", false, false, perm.UIOverlay)
	if got := g.run(r, `(() => { globalThis.s = wpmu.gfx.sketch.surface(200, 100); return s.id > 0; })()`); got != "true" {
		t.Fatal(got)
	}
	put := func(canvas string) string {
		return g.run(r, `wpmu.ui.target("window:pkg:alpha/panel").put("c", {title: "Map", canvas: `+canvas+`, onEvent: (e) => wpmu.events.raise("hit", e.id)})`)
	}
	if got := put(`{surface: s.id, alt: "A small map", hit: [{id: "door", x: 10, y: 10, w: 40, h: 20, label: "Open the door"}]}`); got != "null" {
		t.Fatalf("canvas: %s", got)
	}
	for _, bad := range []string{
		`{surface: s.id}`, // alt is required
		`{surface: s.id, alt: ""}`,
		`{surface: 99, alt: "x"}`, // not this package's surface
		`{surface: s.id, alt: "x", hit: [{id: "a", x: 0, y: 0, w: 200, h: 100, label: "all"}]}`, // never the whole of it
		`{surface: s.id, alt: "x", hit: [{id: "a", x: 190, y: 0, w: 40, h: 20, label: "outside"}]}`,
		`{surface: s.id, alt: "x", hit: [{id: "a", x: 0, y: 0, w: 10, h: 10}]}`, // no label
		`{surface: s.id, alt: "x", hit: [1,2,3,4,5].map(i => ({id: "h" + i, x: i, y: 0, w: 1, h: 1, label: "l"}))}`,
	} {
		if got := put(bad); !strings.HasPrefix(got, "error") {
			t.Errorf("%s accepted: %s", bad, got)
		}
	}
	// a surface over a megapixel cannot go on screen
	g.run(r, `globalThis.big = wpmu.gfx.sketch.surface(1500, 1000)`)
	if got := put(`{surface: big.id, alt: "big"}`); !strings.Contains(got, "1 megapixel") {
		t.Errorf("big: %s", got)
	}
	// a click on a hit region calls onEvent; an undeclared one does not
	if err := g.rs.RunSlot("alpha", "alpha", "window:pkg:alpha/panel", "c", "door"); err != nil {
		t.Fatal(err)
	}
	g.loop.RunUntilIdle()
	if e, ok := g.bus.find("hit"); !ok || e.args[0] != "door" {
		t.Fatalf("hit: %v %v", ok, e)
	}
	if g.rs.RunSlot("alpha", "alpha", "window:pkg:alpha/panel", "c", "nope") == nil {
		t.Fatal("an undeclared hit region ran")
	}
	// the present path: frames of a bound surface reach the sink, at most 30 a second, newest last
	g.sink.frames = nil
	for i := 0; i < 5; i++ {
		g.run(r, `(() => { s.clear(0x000000ff); s.rect(0, 0, `+string(rune('1'+i))+`0, 10); s.present(); })()`)
	}
	if len(g.sink.frames) != 1 {
		t.Fatalf("a burst of five presents: %d frames out, want 1 now", len(g.sink.frames))
	}
	g.clk.Advance(40 * time.Millisecond)
	g.loop.RunUntilIdle()
	if len(g.sink.frames) != 2 {
		t.Fatalf("the newest frame follows when the window ends: %d", len(g.sink.frames))
	}
	if !g.rs.CanvasBound("alpha", "js\x00alpha", 1) && !g.rs.CanvasBound("alpha", "js\x00alpha", 2) {
		t.Fatal("not bound")
	}
	if last := g.rs.CanvasFrame(g.rs.Slots("alpha")[0]); len(last) == 0 && g.rs.Slots("alpha")[0].Canvas != nil {
		t.Fatal("no last frame for a late head")
	}
}

// Nothing a game sends can put, move or remove an item: the engine API is the only way in and a
// game-origin principal holds no screen permission.
func TestTargetGameCannotReachShell(t *testing.T) {
	g := newTargetRig(t, "gui")
	// a GMCP+-style message raised on the bus does nothing to the slots
	g.bus.LocalBus.Raise("alpha", "gmcp.message", map[string]any{"name": "Client.Gui", "data": map[string]any{"target": "shell:input.above"}})
	g.loop.RunUntilIdle()
	if n := len(g.rs.Slots("alpha")); n != 0 {
		t.Fatalf("%d entries from nothing", n)
	}
	// a package the game delivered, with no grant, cannot put anything anywhere
	push := g.pkg("mu/typhon/offer", false, true)
	for _, a := range []string{"shell:input.above", "shell:status.left", "window:textport", "window:pkg:mu/typhon/nexus-ui/map"} {
		if got := g.run(push, `wpmu.ui.target("`+a+`").put("x", `+btns+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("game-origin put on %s: %s", a, got)
		}
	}
	if n := len(g.rs.Slots("alpha")); n != 0 {
		t.Fatalf("%d entries", n)
	}
}
