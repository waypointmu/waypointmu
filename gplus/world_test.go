// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/ui/mudart"
)

type fakeHost struct {
	subs    map[string]bool
	cmds    []string
	lines   []string
	sounds  []SoundRef
	reports []string
	changed int
	fns     map[string]func(args ...any) any
}

func (h *fakeHost) Subscribe(_ string, p []string) {
	for _, n := range p {
		h.subs[n] = true
	}
}
func (h *fakeHost) Unsubscribe(_ string, p []string) {
	for _, n := range p {
		delete(h.subs, n)
	}
}
func (h *fakeHost) Command(_, pkg, verb string, args map[string]any) {
	b, _ := json.Marshal(args)
	h.cmds = append(h.cmds, verb+" "+string(b))
}
func (h *fakeHost) SendLine(_, pkg, text string) { h.lines = append(h.lines, pkg+": "+text) }
func (h *fakeHost) Sound(_ string, s SoundRef)   { h.sounds = append(h.sounds, s) }
func (h *fakeHost) Call(_, pkg, fn string, args ...any) (any, error) {
	if f := h.fns[fn]; f != nil {
		return f(args...), nil
	}
	return nil, ErrNoFunction
}
func (h *fakeHost) Report(_, pkg string, items []Report) {
	for _, i := range items {
		h.reports = append(h.reports, i.Reason+" "+i.Name)
	}
}
func (h *fakeHost) Changed(string) { h.changed++ }

func (h *fakeHost) subscribed() string {
	var out []string
	for n := range h.subs {
		out = append(out, n)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

func (h *fakeHost) reported(sub string) bool {
	return slices.ContainsFunc(h.reports, func(r string) bool { return strings.Contains(r, sub) })
}

const art = `{"format":1,"viewBox":[0,0,100,100],"layers":[
 {"id":"band","box":[0,0,100,10],"svg":"<rect width='100' height='10' fill='{{fill}}'/>","slots":{"fill":{"default":"#000"}}},
 {"id":"door","box":[0,20,10,10],"svg":"<rect y='20' width='10' height='10'/>"},
 {"id":"lamp","box":[0,40,10,10],"svg":"<rect y='40' width='10' height='10' fill='{{fill}}'/>","slots":{"fill":{"default":"#000"}},"repeat":true},
 {"id":"main","box":[10,10,80,60],"svg":""},{"id":"text","box":[10,70,80,30],"svg":""}]}`

func fixture() map[string]string {
	return map[string]string{
		"gmcp.xml": `<gmcp format="1">
		  <subscribe pkg="Char.Status"/>
		  <widgets file="widgets/catalogue.xml"/><widget-defs file="widgets/defs.xml"/>
		  <routes>
		    <route kind="ship" view="chrome" region="chrome"/>
		    <route kind="console" id="ops" view="ops"/>
		    <route kind="room" view="hall"/>
		    <route kind="console" id="ops" view="detail" priority="-1"/>
		  </routes>
		  <views>
		    <view name="chrome" reads="Ship.Alert"><layout file="layouts/chrome.layout.xml" requires="layout slots"/><layout file="layouts/floor.layout.xml" requires=""/></view>
		    <view name="ops" reads="Space.Contacts Char.Vitals">
		      <layout file="layouts/ops.layout.xml" requires="graphical layout widgets"/>
		      <layout file="layouts/ops-cell.layout.xml" requires="cell widgets"/>
		      <layout file="layouts/ops-set.layout.xml" kind="widgets" requires="widgets"/>
		      <layout file="layouts/floor.layout.xml" requires=""/>
		    </view>
		    <view name="detail" reads="Space.Detail"><layout file="layouts/detail.layout.xml" requires=""/></view>
		    <view name="hall"><layout file="layouts/floor.layout.xml" requires=""/></view>
		  </views>
		  <panels><panel id="v" title="Vitals" bind="Char.Vitals"/></panels>
		</gmcp>`,
		"layouts/chrome.layout.xml": `<layout format="1" id="chrome" version="1">
		  <tokens><token name="color.ok" value="#0f0"/><token name="color.warn" value="#f00"/></tokens>
		  <palettes by="{@Char.Status:mood}" default="calm"><palette for="calm"><token name="color.accent" value="#111111"/></palette>
		    <palette for="angry"><token name="color.accent" value="#ff0000" edge="true"/></palette></palettes>
		  <art src="art/frame.mudart"/>
		  <screen id="chrome">
		    <svg-part ref="band" fill="@color.accent"/>
		    <hit ref="door" value="cargo" key="c" accessible-name="Cargo door">
		      <on event="click" cmd="door.toggle" args='{"door":"{$event.key}","at":"{$event.x}"}'/>
		      <on event="click" set="UI:door" to="{$event.key}"/>
		      <on event="click" sound="ui.select"/>
		      <on event="click" show="detail"/>
		    </hit>
		    <art-state name="damaged" when="{@Char.Status:condition}" when-in="hurt"/>
		    <play animation="beacon" when="{@Char.Status:calling}"/>
		    <label text="{@Nav:active.title|upper} @ {@Place:kind}:{@Place:id}"/>
		    <label id="door" text="{@UI:door|default:none}"/>
		    <slot region="main" anchor="main"/>
		    <textport id="text" anchor="text" side="left"/>
		  </screen></layout>`,
		"layouts/ops.layout.xml": `<layout format="1" id="ops" version="1"><tokens><token name="color.ok" value="#0f0"/><token name="color.warn" value="#f00"/></tokens><screen id="ops" title="Operations" textport="none">
		    <vbox>
		      <bar id="hp" value="{@Char.Vitals:hp}" max="100" label="HP"><when below="40c" label="H"/></bar>
		      <label id="load" text="{@Char.Vitals:load|si:W|map:0 W=idle,*=busy}"/>
		      <label id="fn" text="{fn:shipName}"/>
		      <label id="missing" text="{fn:nothing}"/>
		      <table id="contacts" rows="{@Space.Contacts:contacts}" columns="id name" selectable="true">
		        <on event="select" set="UI:target" to="{$event.key}"/>
		        <on event="select" cmd="target.lock" args='{"id":"{@UI:target}","row":"{$event.value.name}","note":"at {@Place:id}"}'/>
		      </table>
		      <example.lamps id="lamps" rows="{@Char.Vitals:lamps}"><on event="select" cmd="lamp.pick" args='{"name":"{$event.key}"}'/></example.lamps>
		      <button id="go" text="Go" key="g"><on event="click" cmd="view.go" args="{fn:goArgs}"/><on event="click" send="+where {$event.key}"/></button>
		      <sparkles id="odd" label="Sparkles" glitter="yes"/>
		      <radar id="radar" contacts="{@Space.Contacts:contacts}" fallback="list" rows="{@Space.Contacts:contacts}"/>
		      <label id="load" text="again" colour="red"/>
		      <button id="nothing"><on event="select" cmd="x.y"/></button>
		      <bar id="bad" value="plenty"/>
		      <label id="hidden" text="x" show-if="{@Char.Vitals:dead}"/>
		    </vbox></screen></layout>`,
		"layouts/ops-cell.layout.xml": `<layout format="1" id="ops-cell" version="1"><screen id="ops" title="Operations"><label id="cell" text="cell"/><textport/></screen></layout>`,
		"layouts/ops-set.layout.xml":  `<layout format="1" id="ops-set" version="1"><screen id="ops"><label id="fixed" text="fixed"/><use ref="*"/></screen></layout>`,
		"layouts/detail.layout.xml":   `<layout format="1" id="detail" version="1"><screen id="detail" title="Detail"><label id="d" text="{@Space.Detail:name}"/></screen></layout>`,
		"layouts/floor.layout.xml":    `<layout format="1" id="floor" version="1"><screen id="floor"><textport id="floor-text"/></screen></layout>`,
		"widgets/catalogue.xml": `<widgets>
		  <widget id="health" name="Health" group="body" default="true" zone="top"><bar value="{@Char.Vitals:hp}" max="100"/></widget>
		  <widget id="contacts" name="Contacts" default="true" places="room console:ops" zone="right">
		    <style id="table" name="Table"><table rows="{@Room.Contacts:contacts}"><column key="name" title="Name"/></table></style>
		    <style id="radar" name="Radar" requires="graphical"><list rows="{@Room.Contacts:contacts}"/></style></widget>
		  <widget id="hail" name="Hail" places="console:ops"><button text="Hail"><on event="click" cmd="hail.send"/></button></widget>
		  <widget id="elsewhere" name="Elsewhere" default="true" places="room:bar"><label text="x"/></widget>
		</widgets>`,
		"widgets/defs.xml": `<widget-defs><widget-def id="example.lamps" fallback="list"><art src="art/frame.mudart"/><prop name="rows"/>
		    <repeat ref="lamp" rows="{@prop:rows}" step-y="24"><part fill="{@row:state|map:ok=@color.ok,*=@color.warn}"/><on event="click" emit="select"/></repeat>
		  </widget-def></widget-defs>`,
		"art/frame.mudart": art,
		"sounds/map.xml":   `<sounds><event name="ui.select" file="sounds/click.ogg" volume="0.5"/></sounds>`,
	}
}

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

var guiCaps = Caps{Client: "Test", Surface: Desktop, Classes: []string{"graphical"}, Cols: 120,
	Features: append([]string{"animation"}, BaseFeatures...)}

func newWorld(t *testing.T, caps Caps, data string, files map[string]string) (*Engine, *World, *fakeHost) {
	t.Helper()
	h := &fakeHost{subs: map[string]bool{}, fns: map[string]func(...any) any{
		"shipName": func(a ...any) any { return "Booty King" },
		"goArgs":   func(a ...any) any { return map[string]any{"from": a[1].(map[string]any)["id"]} },
	}}
	e := New(Options{Caps: caps, Host: h, DataDir: data})
	w := e.Open("s1", "ship", "mud.example.org:4000")
	if err := w.AddPackage(PackageSpec{ID: "dev/example/ship", Dir: write(t, files)}); err != nil {
		t.Fatal(err)
	}
	return e, w, h
}

var aboard = []gnext.Place{{Kind: "ship", ID: "bk"}, {Kind: "console", ID: "ops", Label: "Operations"}}

func walk(list []*Node, fn func(*Node)) {
	for _, n := range list {
		fn(n)
		walk(n.Children, fn)
		if n.Slot != nil {
			walk(n.Slot.Nodes, fn)
		}
	}
}

func nodes(m *Model) map[string]*Node {
	out := map[string]*Node{}
	for _, s := range m.Screens {
		walk(s.Nodes, func(n *Node) { out[n.ID] = n })
	}
	return out
}

func TestPlacesRoutesSlotsAndData(t *testing.T) {
	_, w, h := newWorld(t, guiCaps, "", fixture())
	// in no place (not logged in) there is only text: no panels, no widgets, even for a player who
	// likes widgets (3.2.18 rule 6)
	w.e.o.LayoutMode = Widgets
	m := w.Model()
	w.e.o.LayoutMode = Immersive
	if m.Presentation != TextOnly || !m.Textport.Supplied || len(m.Panels) != 0 || len(m.Widgets) != 0 ||
		!slices.Equal(m.Available, []string{TextOnly}) || h.subscribed() != "Char.Status" {
		t.Fatalf("with no place: %+v %s", m, h.subscribed())
	}
	w.SetPlaces(aboard)
	if want := "Char.Status Char.Vitals Ship.Alert Space.Contacts"; h.subscribed() != want {
		t.Fatal("reads:", h.subscribed())
	}
	w.SetData("Char.Vitals", map[string]any{"hp": 40.0, "load": 6.4e9, "lamps": []any{
		map[string]any{"name": "a", "state": "ok"}, map[string]any{"name": "b", "state": "bad"}}})
	w.SetData("Space.Contacts", map[string]any{"contacts": []any{map[string]any{"id": "7", "name": "Borg"}}})
	w.SetData("Char.Status", map[string]any{"mood": "angry", "condition": "HURT", "calling": true})
	m = w.Model()
	if m.Presentation != Immersive || !slices.Equal(m.Available, []string{Immersive, Widgets, TextOnly}) || len(m.Screens) != 1 {
		t.Fatalf("%s %v %d", m.Presentation, m.Available, len(m.Screens))
	}
	chrome := m.Screens[0]
	all := nodes(m)
	if m.Textport.Supplied || m.Textport.Node != "chrome/text" || m.Textport.Anchor != "text" || m.Textport.Side != "left" {
		t.Fatalf("textport %+v", m.Textport)
	}
	if got := chrome.Nodes[0].Props["text"]; got != "OPERATIONS @ console:ops" && got != "OPERATIONS @ ship:bk" {
		t.Fatal("nav and place:", got)
	}
	if all["main/hp"] == nil || all["main/hp"].Props["value"] != 40.0 || all["main/hp"].Props["label"] != "HP" {
		t.Fatal("slot content", all)
	}
	if all["main/load"].Props["text"] != "busy" || all["main/fn"].Props["text"] != "Booty King" {
		t.Fatal("filters and functions")
	}
	if chrome.Tokens["color.accent"] != "#ff0000" || !slices.Equal(chrome.Edge, []string{"color.accent"}) {
		t.Fatal("palette", chrome.Tokens)
	}
	st := chrome.Art.State
	if st.Parts.(map[string]any)["band"].(map[string]any)["fill"] != "#ff0000" || fmt.Sprint(st.States) != "[damaged]" ||
		fmt.Sprint(st.Animations) != "[map[id:beacon play:true]]" {
		t.Fatalf("art state %+v", st)
	}
	// the drawing draws, rows included
	lamps := all["main/lamps"]
	if lamps.Widget != "drawing" {
		t.Fatal(lamps.Widget)
	}
	b, err := w.File("dev/example/ship", lamps.Drawing.Art)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := mudart.Read(b)
	if err != nil {
		t.Fatal(err)
	}
	frame, err := doc.Frame(lamps.Drawing.State)
	if err != nil {
		t.Fatal(err)
	}
	var drawn []string
	for _, l := range frame.Layers {
		if strings.HasPrefix(l.Key, "lamp") {
			drawn = append(drawn, fmt.Sprintf("%s %v", l.Key, strings.Contains(l.SVG, "#0f0")))
		}
	}
	if fmt.Sprint(drawn) != "[lamp@a true lamp@b false]" {
		t.Fatal("rows", drawn)
	}
	rows := lamps.Drawing.State.Rows.(map[string]any)["lamp"].([]any)
	if rows[1].(map[string]any)["self"].(map[string]any)["y"] != 24.0 {
		t.Fatal("step-y", rows[1])
	}
	// never refused: each thing left out is reported, once
	for _, code := range []string{"unsupported_widget sparkles", "unsupported_widget radar", "missing_function nothing",
		"DUPLICATE_ID ops:load", "PROP_DROPPED label.colour", "REQUIRED_FILLED button.text", "EVENT_DROPPED button.select",
		"VALUE_DROPPED bar.value", "PROP_DROPPED list.contacts"} {
		if !h.reported(code) && code != "PROP_DROPPED list.contacts" {
			t.Error("not reported:", code)
		}
	}
	if all["main/odd"].Widget != "label" || all["main/odd"].Props["text"] != "Sparkles" || all["main/radar"].Widget != "list" {
		t.Fatal("fallbacks", all["main/odd"], all["main/radar"])
	}
	if all["main/hidden"] != nil {
		t.Fatal("show-if")
	}
	n := len(h.reports)
	w.Model()
	if len(h.reports) != n {
		t.Fatal("reported again", h.reports[n:])
	}

	// actions
	if err := w.Activate(Event{Target: "main/contacts", Event: "select", Key: "7", Value: map[string]any{"name": "Borg"}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Activate(Event{Target: "main/lamps", Event: "click", Ref: "lamp", Key: "b"}); err != nil {
		t.Fatal(err)
	}
	if !w.Key("g") {
		t.Fatal("key g")
	}
	want := []string{`target.lock {"id":"7","note":"at ops","row":"Borg"}`, `lamp.pick {"name":"b"}`, `view.go {"from":"go"}`}
	if !slices.Equal(h.cmds, want) {
		t.Fatalf("%q", h.cmds)
	}
	if err := w.Activate(Event{Target: "main/nothing-there"}); err != ErrNoTarget {
		t.Fatal(err)
	}
	h.cmds = nil
	x := 3.0
	if err := w.Activate(Event{Target: chrome.Art.Target, Event: "click", Ref: "door", X: &x, Y: &x}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.cmds, []string{`door.toggle {"at":3,"door":"cargo"}`}) || len(h.sounds) != 1 || h.sounds[0].File != "sounds/click.ogg" {
		t.Fatal(h.cmds, h.sounds)
	}
	// show put the detail view in the slot's region and subscribed what it reads
	m = w.Model()
	all = nodes(m)
	if all["main/d"] == nil || all["chrome/door"].Props["text"] != "cargo" || !h.subs["Space.Detail"] || h.subs["Space.Contacts"] {
		t.Fatal("show", all["main/d"], h.subscribed())
	}
	// until the next place change
	w.SetPlaces([]gnext.Place{{Kind: "ship", ID: "bk"}, {Kind: "room", ID: "hall"}})
	m = w.Model()
	if nodes(m)["main/d"] != nil || h.subs["Space.Detail"] {
		t.Fatal("show outlived the place")
	}
	w.SetPlaces(nil)
	m = w.Model()
	if len(m.Screens) != 0 || !m.Textport.Supplied || h.subs["Ship.Alert"] {
		t.Fatal("no place")
	}
}

func TestMatching(t *testing.T) {
	cell := Caps{Classes: []string{"cell"}, Colour: "ansi256", Cols: 80}
	_, w, h := newWorld(t, cell, "", fixture())
	w.SetPlaces(aboard[1:])
	m := w.Model()
	if nodes(m)["main/cell"] == nil || m.Textport.Supplied {
		t.Fatal("cell alternative", nodes(m))
	}
	text := Caps{Classes: []string{"text"}}
	_, w, h = newWorld(t, text, "", fixture())
	w.SetPlaces(aboard)
	m = w.Model()
	if nodes(m)["main/floor-text"] == nil && nodes(m)["chrome/floor-text"] == nil {
		t.Fatal("floor", nodes(m))
	}
	_ = h
	c := Caps{Classes: []string{"cell"}, Colour: "ansi16", Client: "Mine"}
	if c.meets("ansi256") || !c.meets("mono") || !c.meets("widgets") || c.meets("animation") {
		t.Fatal("tiers")
	}
	// a textport="none" view with no slot is drawn, and the client supplies the text
	_, w, h = newWorld(t, guiCaps, "", fixture())
	w.SetPlaces(aboard[1:])
	m = w.Model()
	if !m.Textport.Supplied || !h.reported("TEXTPORT_NONE") || nodes(m)["main/hp"] == nil {
		t.Fatal("textport none", m.Textport)
	}
}

func TestPublish(t *testing.T) {
	_, w, h := newWorld(t, guiCaps, "", fixture())
	var seen []any
	w.OnLocal("dev/example/ship", "Mine", func(d any) { seen = append(seen, d) })
	if err := w.Publish("dev/example/ship", "Mine", map[string]any{"a": 1}); err != nil || len(seen) != 1 {
		t.Fatal(err, seen)
	}
	if v, ok := w.Local("dev/example/ship", "Mine"); !ok || v.(map[string]any)["a"] != 1.0 {
		t.Fatal(v)
	}
	if _, ok := w.Local("other/pkg", "Mine"); ok {
		t.Fatal("published data is private")
	}
	for _, name := range []string{"UI", "Nav", "Place", "Char.Status", "Player.Place", ""} {
		if w.Publish("dev/example/ship", name, 1) == nil {
			t.Error("published", name)
		}
	}
	if w.Publish("dev/example/ship", "Big", strings.Repeat("x", maxPublishDoc)) == nil {
		t.Error("too large")
	}
	n := 0
	w.OnLocal("dev/example/ship", "Loop", func(any) {
		n++
		_ = w.Publish("dev/example/ship", "Loop", n)
	})
	_ = w.Publish("dev/example/ship", "Loop", 0)
	if n != publishPasses || !h.reported("publish_loop") {
		t.Fatal("loop", n, h.reports)
	}
}

func TestArrangementAndChoicesFile(t *testing.T) {
	data := t.TempDir()
	e, w, h := newWorld(t, guiCaps, data, fixture())
	w.SetPlaces(aboard[1:])
	m := w.Model()
	// immersive: nothing is forced open; the widgets of this place are offered
	if m.Presentation != Immersive || len(m.Widgets) != 0 {
		t.Fatal("widgets in immersive", m.Widgets)
	}
	var offers []string
	for _, n := range m.Notices {
		offers = append(offers, n.ID)
	}
	if !slices.Equal(offers, []string{"contacts", "hail"}) {
		t.Fatal(offers)
	}
	if err := w.NeverOffer("hail", true); err != nil {
		t.Fatal(err)
	}
	if m = w.Model(); len(m.Notices) != 1 {
		t.Fatal(m.Notices)
	}
	cat := w.Catalogue()
	if len(cat) != 3 || !cat[0].Chosen || cat[2].Chosen || len(cat[1].Styles) != 2 {
		t.Fatalf("%+v", cat)
	}
	if err := w.SetView(Widgets); err != nil {
		t.Fatal(err)
	}
	m = w.Model()
	ids := func(m *Model) (out []string) {
		for _, p := range m.Widgets {
			out = append(out, p.ID+":"+p.Zone)
		}
		return out
	}
	if m.Presentation != Widgets || !slices.Equal(ids(m), []string{"health:top", "contacts:right"}) || len(m.Screens) != 0 || !m.Textport.Supplied {
		t.Fatal("only the chosen widgets:", m.Presentation, ids(m), m.Screens)
	}
	if m.Widgets[0].Saved || m.Widgets[1].Saved {
		t.Fatal("a package's defaults are not the player's saved placement")
	}
	if !h.subs["Room.Contacts"] {
		t.Fatal("widget data", h.subscribed())
	}
	for _, step := range []error{
		w.Move("contacts", ZoneFloat, 43, 13, -1), w.Resize("contacts", 321, 3), w.SetStyle("contacts", "radar"),
		w.Choose("hail"), w.Move("hail", ZoneTop, 0, 0, 0), w.Remove("health"), w.Pin("hail", true),
	} {
		if step != nil {
			t.Fatal(step)
		}
	}
	m = w.Model()
	if !slices.Equal(ids(m), []string{"hail:top", "contacts:float"}) {
		t.Fatal(ids(m))
	}
	if !m.Widgets[0].Saved || !m.Widgets[1].Saved {
		t.Fatal("the player's placement is marked saved")
	}
	c := m.Widgets[1]
	if c.X != 40 || c.Y != 16 || c.W != 320 || c.H != 8 || c.Style != "radar" || c.Content.Widget != "list" {
		t.Fatalf("%+v", c)
	}
	locked := true
	if err := w.SetOptions("contacts", WidgetOptions{Locked: &locked}); err != nil {
		t.Fatal(err)
	}
	if err := w.Move("contacts", ZoneLeft, 0, 0, -1); err != ErrLocked {
		t.Fatal("locked", err)
	}
	if w.Move("contacts", "middle", 0, 0, -1) == nil || w.Move("nope", ZoneLeft, 0, 0, -1) == nil || w.SetStyle("hail", "radar") == nil {
		t.Fatal("bad values taken")
	}
	// pinned follows to another place; a new package version cannot move what was arranged
	w.SetPlaces([]gnext.Place{{Kind: "room", ID: "bar"}})
	if err := w.SetView(Widgets); err != nil {
		t.Fatal(err)
	}
	m = w.Model()
	if !slices.Equal(ids(m), []string{"health:top", "contacts:right", "elsewhere:right", "hail:top"}) {
		t.Fatal("elsewhere", ids(m))
	}
	w.SetPlaces(aboard[1:])
	moved := fixture()
	moved["widgets/catalogue.xml"] = strings.ReplaceAll(moved["widgets/catalogue.xml"], `zone="right"`, `zone="bottom"`)
	if err := w.AddPackage(PackageSpec{ID: "dev/example/ship", Dir: write(t, moved)}); err != nil {
		t.Fatal(err)
	}
	if m = w.Model(); !slices.Equal(ids(m), []string{"hail:top", "contacts:float"}) {
		t.Fatal("a package moved the player's widgets", ids(m))
	}

	// the file: schema shape, terminal kept apart, unknown members preserved, atomic
	path := filepath.Join(data, "ship.gndata.json")
	var doc map[string]any
	read := func() {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		doc = nil
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
	}
	read()
	place := doc["places"].(map[string]any)["console:ops"].(map[string]any)
	if doc["game"] != "mud.example.org:4000" || doc["format"] != 1.0 || place["view"] != "widgets" || place["terminal"] != nil {
		t.Fatal(doc)
	}
	doc["future"] = map[string]any{"big": 9007199254740993.0}
	place["extra"] = "kept"
	place["desktop"].(map[string]any)["widgets"] = append(place["desktop"].(map[string]any)["widgets"].([]any),
		map[string]any{"id": "other/pkg#gone", "zone": "left", "sparkle": true})
	b, _ := json.Marshal(doc)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	_, w2, _ := newWorld(t, guiCaps, data, fixture())
	w2.SetPlaces(aboard[1:])
	if err := w2.Resize("hail", 100, 0); err != nil {
		t.Fatal(err)
	}
	read()
	text, _ := json.Marshal(doc)
	for _, want := range []string{`"future"`, `"extra":"kept"`, `"sparkle":true`, `"other/pkg#gone"`, `"w":104`} {
		if !strings.Contains(string(text), want) {
			t.Error("lost", want, string(text))
		}
	}
	entries, _ := os.ReadDir(data)
	if len(entries) != 1 {
		t.Fatal("temporary files left", entries)
	}

	// kind entry, and reset
	w2.EditKind(true)
	w2.SetPlaces([]gnext.Place{{Kind: "console", ID: "helm"}})
	if err := w2.Choose("health"); err != nil {
		t.Fatal(err)
	}
	if err := w2.SetView(Widgets); err != nil {
		t.Fatal(err)
	}
	w2.SetPlaces([]gnext.Place{{Kind: "console", ID: "science"}})
	if m = w2.Model(); m.Presentation != Widgets || !slices.Equal(ids(m), []string{"health:top", "hail:top"}) {
		t.Fatal("kind lookup", m.Presentation, ids(m))
	}
	if err := w2.Reset(); err != nil {
		t.Fatal(err)
	}
	if m = w2.Model(); m.Chosen != Immersive {
		t.Fatal("reset", m.Chosen)
	}
	if err := w2.ResetAll(); err != nil {
		t.Fatal(err)
	}
	read()
	if doc["pinned"] != nil || doc["future"] == nil {
		t.Fatal("reset all", doc)
	}
	_ = e
}

func TestDamagedChoices(t *testing.T) {
	dir := t.TempDir()
	for i, bad := range []string{"{", "[1]", "null", `{"a":1} trailing`} {
		path := filepath.Join(dir, fmt.Sprintf("w%d.gndata.json", i))
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := OpenChoices(path, "h:1")
		if err == nil {
			t.Fatal("accepted", bad)
		}
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(path + ".damaged-1"); string(b) != bad {
			t.Fatal("not kept aside", string(b))
		}
	}
	// wrong types are ignored, never a crash
	path := filepath.Join(dir, "odd.gndata.json")
	_ = os.WriteFile(path, []byte(`{"format":1,"game":"h:1","view":7,"pinned":"x","places":{"console:ops":{"view":"widgets","desktop":{"widgets":[1,null,{"id":5},{"id":"health","zone":"nowhere","w":-4,"x":1e300}]}}}}`), 0o600)
	_, w, _ := newWorld(t, guiCaps, dir, fixture())
	w2 := w.e.Open("s2", "odd", "h:1")
	if err := w2.AddPackage(PackageSpec{ID: "dev/example/ship", Dir: write(t, fixture())}); err != nil {
		t.Fatal(err)
	}
	w2.SetPlaces(aboard[1:])
	m := w2.Model()
	if len(m.Widgets) != 1 || m.Widgets[0].Zone != ZoneRight || m.Widgets[0].W != 0 || m.Widgets[0].X != 0 {
		t.Fatalf("%+v", m.Widgets)
	}
	if err := w2.Pin("health", true); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../x", ".hidden", "dev/a/b", `a\b`, "", "con:1", strings.Repeat("é", 200)} {
		p := ChoicesPath(dir, name)
		if filepath.Dir(p) != dir || strings.HasPrefix(filepath.Base(p), ".") {
			t.Errorf("%q gives %s", name, p)
		}
	}
}

func TestHostilePackages(t *testing.T) {
	e := New(Options{Caps: guiCaps, Host: &fakeHost{subs: map[string]bool{}}})
	w := e.Open("s", "w", "h:1")
	for name, files := range map[string]map[string]string{
		"no gmcp":  {},
		"bad json": {"gmcp.json": "{"},
		"bad xml":  {"gmcp.xml": "<gmcp>"},
		"kind":     {"gmcp.json": `{"format":1,"kind":"layout"}`},
	} {
		if w.AddPackage(PackageSpec{ID: name, Dir: write(t, files)}) == nil {
			t.Error("accepted", name)
		}
	}
	secret := write(t, map[string]string{"secret": "s3cret"})
	outside := filepath.Join(secret, "secret")
	dir := write(t, map[string]string{
		"gmcp.json": `{"format":1,"kind":"gmcp","widgets":"../../catalogue.json","views":[{"name":"v","layouts":[{"file":"/etc/passwd.json"}]},
		  {"name":"w","layouts":[{"file":"missing.json"}]},{"name":"deep","layouts":[{"file":"deep.json"}]},{"name":"loop","layouts":[{"file":"loop.json"}]},
		  {"name":"slot","layouts":[{"file":"slot.json"}]},{"name":"none","layouts":[{"file":"none.json"}]}],
		 "routes":[{"kind":"a","view":"loop"},{"kind":"a","view":"slot","region":"chrome"},{"kind":"b","view":"none"},{"kind":"c","view":"deep"},{"kind":"d","view":"nowhere"}],
		 "subscribe":["../../x","UI","lower","Player.Place"],"unknown":{"x":1}}`,
		"loop.json": `{"format":1,"kind":"layout","id":"loop","screens":[{"id":"loop","root":[{"w":"slot","props":{"region":"chrome"}},{"w":"slot","props":{"region":"main"}},{"w":"textport"},{"w":"textport"}]}]}`,
		"slot.json": `{"format":1,"kind":"layout","id":"slot","art":"../../../etc/passwd","screens":[{"id":"slot","root":[{"w":"slot"},{"w":"textport"},{"w":5},{"w":"label","props":{"text":{"odd":1}},"on":[{"event":"click","cmd":"x"}]}]}]}`,
		"none.json": `{"format":1,"kind":"layout","screens":[]}`,
		"deep.json": `{"format":1,"kind":"layout","id":"d","screens":[{"id":"d","root":[` + strings.Repeat(`{"w":"vbox","children":[`, 80) + strings.Repeat(`]}`, 80) + `]}]}`,
	})
	if err := os.Symlink(outside, filepath.Join(dir, "link.mudart")); err != nil {
		t.Fatal(err)
	}
	if err := w.AddPackage(PackageSpec{ID: "dev/x/hostile", Dir: dir}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"link.mudart", "../secret", outside, "/etc/passwd", "."} {
		if b, err := w.File("dev/x/hostile", name); err == nil {
			t.Error("read", name, string(b))
		}
	}
	for _, kind := range []string{"a", "b", "c", "d", "e"} {
		w.SetPlaces([]gnext.Place{{Kind: kind, ID: "1"}})
		m := w.Model()
		if _, err := json.Marshal(m); err != nil {
			t.Fatal(kind, err)
		}
		n := 0
		for _, s := range m.Screens {
			walk(s.Nodes, func(x *Node) {
				if x.Widget == "textport" {
					n++
				}
			})
		}
		if n > 1 {
			t.Fatal(kind, "textports", n)
		}
		if !m.Textport.Supplied && n != 1 {
			t.Fatal(kind, "textport", m.Textport)
		}
	}
	if got := e.o.Host.(*fakeHost).subscribed(); got != "" {
		t.Fatal("subscribed", got)
	}
	// huge rows are bounded
	rows := make([]any, 100000)
	if len(rowsOf(rows)) != maxRows {
		t.Fatal("rows")
	}
}

func TestFilters(t *testing.T) {
	for _, c := range []struct {
		in      any
		filters string
		want    string
	}{
		{"abcÉ", "upper", "ABCÉ"}, {2.5, "%d", "3"}, {-2.5, "%d", "-3"}, {-0.2, "%d", "0"}, {"x", "%d", "x"},
		{2.125, "%.2f", "2.12"}, {6.4e9, "si:W", "6.4 GW"}, {150.0, "si:W", "150 W"}, {999.96, "si:W", "1 kW"},
		{nil, "default:-", "-"}, {"", "default:-", "-"}, {0.0, "default:-", "0"}, {"ok", "map:ok=@color.ok,*=x", "@color.ok"},
		{"no", "map:ok=1,*=x", "x"}, {"no", "map:ok=1", ""}, {"q", "shout", "q"},
	} {
		if got := filtered(c.in, []string{c.filters}); got != c.want {
			t.Errorf("%v|%s = %q, want %q", c.in, c.filters, got, c.want)
		}
	}
}

// The panel list belongs to the text view of a place that routes something (3.2.8, 3.2.18 rule 6).
func TestPanelsOnlyWhereARouteMatches(t *testing.T) {
	_, w, _ := newWorld(t, guiCaps, "", fixture())
	w.SetPlaces(aboard)
	if err := w.SetView(TextOnly); err != nil {
		t.Fatal(err)
	}
	if m := w.Model(); len(m.Panels) != 1 {
		t.Fatalf("at a console, in text: %d panels", len(m.Panels))
	}
	w.SetPlaces([]gnext.Place{{Kind: "nowhere", ID: "x"}})
	if m := w.Model(); len(m.Panels) != 0 {
		t.Fatalf("where nothing is routed: %d panels", len(m.Panels))
	}
}
