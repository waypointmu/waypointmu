// SPDX-License-Identifier: GPL-3.0-or-later

// Package mudart reads compiled art (<name>.mudart; gmcpkg standard, document 14) and works out
// what to draw: layers (complete SVG documents or pictures, each with a rectangle), click areas
// and the places of the named parts, with named states applied. It draws nothing and runs no
// clock: for a layer that moves it also says how (Layer.Anim), and the front end animates it. It
// follows cairn's Lua reader and is checked against the same vectors (cairn-lua
// tests/vectors/mudart). The SVG is passed through as written: whoever draws it sanitises it.
package mudart

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Limits on one drawing.
const (
	MaxBytes  = 4 << 20
	MaxLayers = 2000
	MaxRows   = 200
	maxOutput = 16 << 20 // composed SVG of one frame

	MaxAnimations = 64   // declared; later ones are ignored
	MaxKeys       = 1000 // of one animation
	MaxAnimated   = 256  // moving layers in one frame; the others show the last key
	MaxStates     = 256
	MaxFonts      = 16
	// What a script defines while it runs (State.Define): fewer and shorter than a file's.
	MaxDefined     = 64
	MaxDefinedKeys = 256
	maxTags        = 64
	maxPath        = 64 << 10 // clip and hit path data
	maxTime        = 3600000  // milliseconds
)

type layer struct {
	index     int
	id        string
	box       []float64
	svg, png  string
	slots     map[string]any
	pngBox    []float64 // where the picture goes when it reaches beyond box
	origin    []float64
	transform []float64
	parent    string
	repeated  bool
	clip      []float64
	visible   bool
	hasSVG    bool
	tags      []string
	targets   []string // the names it is addressed by: its tags as "tag:<name>", then its id
	clipPath  string
	mask      string
	filter    string
	hitPath   string
	basic     string
	chain     []*layer // enclosing parts, outermost first, then itself
	template  *layer   // the repeated part it belongs to
	movable   bool     // it or a part around it has a name, so what places it can change
}

// Doc is a checked drawing.
type Doc struct {
	viewBox []float64
	defs    string
	defList []definition // defs taken apart, nil when it cannot be
	layers  []*layer
	byID    map[string]*layer
	states  map[string]map[string]any // name -> target -> slot values
	anims   []*animation
	fonts   []Font
	// character art (cells.go): it is often half the file and only a character front end draws
	// it, so it is decoded when first asked for. Read through cellData.
	cells     []cellGrid
	cellsRaw  json.RawMessage
	cellsOnce sync.Once
}

// cellData is the drawing's character art. A Doc is shared, so it is decoded once.
func (d *Doc) cellData() []cellGrid {
	d.cellsOnce.Do(func() {
		if d.cellsRaw != nil {
			var v any
			if json.Unmarshal(d.cellsRaw, &v) == nil {
				d.readCells(v)
			}
			d.cellsRaw = nil
		}
	})
	return d.cells
}

// MayShipFonts reports whether a compiled drawing can declare any font: false means Fonts would
// be empty, without the cost of Read. A key can only be "fonts" written out, or with some of its
// letters as \u006x or \u007x escapes.
func MayShipFonts(source []byte) bool {
	return bytes.Contains(source, []byte(`"fonts"`)) || bytes.Contains(source, []byte(`\u006`)) ||
		bytes.Contains(source, []byte(`\u007`))
}

// decode is the file's values, each as Unmarshal gives it, but for "cells", which is left as it
// is written.
func decode(source []byte) (raw map[string]any, cells json.RawMessage, err error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(source, &top); err != nil {
		return nil, nil, err
	}
	raw = make(map[string]any, len(top))
	for k, b := range top {
		if k == "cells" {
			cells = b
			continue
		}
		var v any
		if err := json.Unmarshal(b, &v); err != nil {
			return nil, nil, err
		}
		raw[k] = v
	}
	return raw, cells, nil
}

type animation struct {
	id, target, slot, ease string
	keys                   [][]any // [milliseconds, value]
	repeat                 bool
	start                  string // "script", "load" or "click"
	rests                  bool   // some key has no value: the slot's value without this animation
}

// Font is a font the drawing ships.
type Font struct {
	Family string `json:"family"`
	File   string `json:"file"` // a path in the package
}

// State is the changes made to a drawing's parts. It is read leniently: a value of the wrong shape
// is no change.
type State struct {
	Parts any `json:"parts"` // id or "tag:<name>" -> slot values
	Rows  any `json:"rows"`  // template id -> rows {key, value, self, parts {{ref, attrs}}, clickable}
	Hits  any `json:"hits"`  // id or "tag:<name>" -> {value, name}: the parts that can be clicked
	// States are the names of the drawing's states that are set, applied in this order.
	States any `json:"states"`
	// Animations are those that run, a list of {id, play}, {id, at} or {id, stop}. play (true, or
	// a number: a new one starts it again) has the front end run it; at samples it that many
	// milliseconds in; with neither, the last key is shown. One whose start is "load" runs without
	// being listed, until {id, stop = true}; one whose start is "click" only once it is listed (a
	// Hit says which to start).
	Animations any `json:"animations"`
	// Define are animations a script made while it runs, in the form of the file's own; one with
	// the id of a declared one takes its place. A key of only a time ([ms]) stands for the value
	// the slot has without the animation, so that a tween starts from where the part is.
	Define any `json:"define"`
	// Animates: the front end can animate, so an unlisted "load" animation is played, not only
	// shown at its last key.
	Animates bool `json:"-"`
	// Draws is what the caller can show: "full" SVG (the default), "simple" SVG or "pictures".
	Draws string `json:"draws"`
	// Cells: the caller draws characters (a terminal): the frame also carries the drawing's
	// character art.
	Cells bool `json:"-"`
	// Place: the caller places layers itself. A layer that can move then keeps the same SVG wherever
	// it is, with its transform and opacity beside it (Layer.Place), and each layer carries only the
	// definitions it refers to.
	Place bool `json:"place"`
	// Ease shapes a sample by an animation's easing name; nil is linear.
	Ease func(name string, t float64) float64 `json:"-"`
}

// Layer is one picture to show, in drawing units.
type Layer struct {
	Key string  `json:"key"`
	X   float64 `json:"x"`
	Y   float64 `json:"y"`
	W   float64 `json:"w"`
	H   float64 `json:"h"`
	SVG string  `json:"svg,omitempty"`
	PNG string  `json:"png,omitempty"` // a path in the package, or what the caller made of it
	// Hidden: not shown at rest, but an animation of its visibility may show it.
	Hidden bool  `json:"hidden,omitempty"`
	Anim   *Anim `json:"anim,omitempty"` // SVG then shows the last keys
	// Place is set only when State.Place asked: SVG (and Anim.SVG) have an empty
	// <g data-mudart="pos"> for these.
	Place *Placement `json:"place,omitempty"`
}

// Placement is where a layer's <g data-mudart="pos"> is: its transform and opacity attributes.
type Placement struct {
	Transform string  `json:"transform,omitempty"`
	Opacity   float64 `json:"opacity"` // 0 to 1
}

// Anim is how a moving layer is drawn by a front end that animates.
type Anim struct {
	// SVG is the layer's document with its {{placeholders}} left in, inside <g data-mudart="pos">,
	// whose transform and opacity come from Chain.
	SVG    string         `json:"svg"`
	Values map[string]any `json:"values"`
	Chain  []Level        `json:"chain"` // outermost part first, the layer itself last
	Tracks []Track        `json:"tracks"`
}

// Level is the placing of a part in a layer's chain.
type Level struct {
	Matrix  []float64 `json:"matrix,omitempty"`
	X       float64   `json:"x"`
	Y       float64   `json:"y"`
	Rotate  float64   `json:"rotate"`
	Scale   float64   `json:"scale"`
	ScaleX  float64   `json:"scaleX"` // multiplies with Scale
	ScaleY  float64   `json:"scaleY"`
	SkewX   float64   `json:"skewX"` // degrees
	SkewY   float64   `json:"skewY"`
	Origin  []float64 `json:"origin"`
	Opacity float64   `json:"opacity"`
	Visible bool      `json:"visible"`
}

// Track is one running animation of a slot of one level of the chain.
type Track struct {
	ID     string  `json:"id"`
	Run    string  `json:"run"` // the clock starts again when this changes
	At     int     `json:"at"`  // the level in Chain
	Slot   string  `json:"slot"`
	Keys   [][]any `json:"keys"`
	Repeat bool    `json:"repeat,omitempty"`
	Ease   string  `json:"ease,omitempty"`
}

// Hit is one click area.
type Hit struct {
	Ref   string  `json:"ref"`
	Key   any     `json:"key"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Value any     `json:"value,omitempty"`
	Name  any     `json:"name,omitempty"`
	Rows  string  `json:"rows,omitempty"`
	// Path is the area's shape, in the part's coordinates, placed by Transform.
	Path      string `json:"path,omitempty"`
	Transform string `json:"transform,omitempty"`
	// Play are the drawing's animations that a click here starts (start "click").
	Play []string `json:"play,omitempty"`
}

// Frame is what to draw now.
type Frame struct {
	ViewBox []float64            `json:"viewBox"`
	Layers  []Layer              `json:"layers"`
	Hits    []Hit                `json:"hits"`
	Boxes   map[string][]float64 `json:"boxes"`
	Skipped []string             `json:"skipped,omitempty"` // what Draws left out, sorted
	Fonts   []Font               `json:"fonts,omitempty"`   // not set by Doc.Frame: see Doc.Fonts
	// Cells is the character art, when State.Cells asked.
	Cells []CellGrid `json:"cells,omitempty"`
}

func bad(format string, a ...any) error { return fmt.Errorf("mudart: "+format, a...) }

func numbers(v any, n int) []float64 {
	l, _ := v.([]any)
	if len(l) < n {
		return nil
	}
	out := make([]float64, n)
	for i := range out {
		f, ok := l[i].(float64)
		if !ok || f != f || f > 1e9 || f < -1e9 {
			return nil
		}
		out[i] = f
	}
	return out
}

func str(v any) string { s, _ := v.(string); return s }

func object(v any) map[string]any { m, _ := v.(map[string]any); return m }

// Read checks a compiled drawing.
func Read(source []byte) (*Doc, error) {
	if len(source) > MaxBytes {
		return nil, bad("larger than %d bytes", MaxBytes)
	}
	raw, cells, err := decode(source)
	if err != nil {
		return nil, bad("not JSON")
	}
	if f, _ := raw["format"].(float64); f != 1 {
		return nil, bad("not a compiled drawing of format 1")
	}
	d := &Doc{viewBox: numbers(raw["viewBox"], 4), defs: str(raw["defs"]), byID: map[string]*layer{}}
	if d.viewBox == nil || d.viewBox[2] <= 0 || d.viewBox[3] <= 0 {
		return nil, bad("bad viewBox")
	}
	list, ok := raw["layers"].([]any)
	if m, isMap := raw["layers"].(map[string]any); !ok && !(isMap && len(m) == 0) || len(list) > MaxLayers {
		return nil, bad("bad layers")
	}
	for i, v := range list {
		l := object(v)
		box := numbers(l["box"], 4)
		if box == nil {
			return nil, bad("layer %d has no box", i+1)
		}
		svg, hasSVG := l["svg"].(string)
		png, hasPNG := l["png"].(string)
		if !hasSVG && !hasPNG {
			return nil, bad("layer %d has neither svg nor png", i+1)
		}
		x := &layer{index: i + 1, id: str(l["id"]), box: box, svg: svg, png: png, slots: object(l["slots"]), hasSVG: hasSVG,
			origin: numbers(l["origin"], 2), transform: numbers(l["transform"], 6), parent: str(l["parent"]),
			repeated: l["repeat"] == true, clip: numbers(l["clip"], 4), visible: l["visible"] != false, pngBox: numbers(l["png_box"], 4)}
		if c := object(l["clip"]); c != nil {
			x.clipPath = bounded(c["path"])
		}
		x.mask, x.filter, x.basic = str(l["mask"]), str(l["filter"]), str(l["basic"])
		x.hitPath = bounded(object(l["hit"])["path"])
		tags, _ := l["tags"].([]any)
		for _, t := range tags {
			if name := str(t); tagName.MatchString(name) && len(x.tags) < maxTags {
				x.tags = append(x.tags, name)
				x.targets = append(x.targets, "tag:"+name)
			}
		}
		if x.id != "" {
			x.targets = append(x.targets, x.id)
		}
		d.layers = append(d.layers, x)
		if x.id != "" && d.byID[x.id] == nil {
			d.byID[x.id] = x
		}
	}
	for _, l := range d.layers {
		chain := []*layer{l}
		for at := l; at.parent != ""; {
			up := d.byID[at.parent]
			if up == nil {
				break
			}
			if len(chain) > 16 {
				return nil, bad("parts nested too deeply at %s", l.id)
			}
			chain = append([]*layer{up}, chain...)
			at = up
		}
		l.chain = chain
		for _, x := range chain {
			l.movable = l.movable || len(x.targets) > 0
		}
		for _, x := range chain {
			if x.repeated {
				l.template = x
				break
			}
		}
	}
	d.defList = definitions(d.defs)
	d.readStates(raw["states"])
	d.readAnimations(raw["animations"])
	d.readFonts(raw["fonts"])
	d.cellsRaw = cells
	return d, nil
}

var tagName = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

func bounded(v any) string {
	if s := str(v); len(s) <= maxPath {
		return s
	}
	return ""
}

// States, animations and fonts are read leniently: what is wrong in one is left out, never the
// drawing.
func (d *Doc) readStates(v any) {
	d.states = map[string]map[string]any{}
	all := object(v)
	for _, name := range sortedKeys(all) {
		if t := object(all[name]); t != nil && len(d.states) < MaxStates {
			d.states[name] = t
		}
	}
}

func (d *Doc) readAnimations(v any) { d.anims = parseAnimations(v, MaxAnimations, MaxKeys, false) }

// parseAnimations reads a list of animations leniently, at most count of them with keys each.
// rests allows keys of only a time.
func parseAnimations(v any, count, keys int, rests bool) []*animation {
	var out []*animation
	list, _ := v.([]any)
	for _, it := range list {
		a := object(it)
		x := &animation{id: str(a["id"]), target: str(a["target"]), slot: str(a["slot"]), ease: str(a["ease"]),
			repeat: a["repeat"] == true, start: str(a["start"])}
		if x.start != "load" && x.start != "click" {
			x.start = "script"
		}
		in, _ := a["keys"].([]any)
		last := 0.0
		for _, k := range in {
			pair, _ := k.([]any)
			if len(pair) != 2 && !(rests && len(pair) == 1) {
				continue
			}
			at, ok := pair[0].(float64)
			var value any
			if len(pair) == 2 {
				switch pair[1].(type) {
				case string, float64, bool:
					value = pair[1]
				default:
					ok = false
				}
			}
			if !ok || at < last || at > maxTime || len(x.keys) >= keys {
				continue
			}
			last = at
			x.rests = x.rests || value == nil
			x.keys = append(x.keys, []any{at, value})
		}
		if x.id == "" || len(x.id) > 256 || x.target == "" || !slotName.MatchString(x.slot) || len(x.keys) < 1 || len(x.ease) > 64 ||
			slices.ContainsFunc(out, func(o *animation) bool { return o.id == x.id }) {
			continue
		}
		if len(out) >= count {
			break
		}
		out = append(out, x)
	}
	return out
}

// with are the animations of a frame: the script's own, then the file's that none of them names.
func (d *Doc) with(define any) []*animation {
	own := parseAnimations(define, MaxDefined, MaxDefinedKeys, true)
	if len(own) == 0 {
		return d.anims
	}
	for _, a := range d.anims {
		if !slices.ContainsFunc(own, func(o *animation) bool { return o.id == a.id }) {
			own = append(own, a)
		}
	}
	return own
}

// Fonts are the fonts the drawing ships.
func (d *Doc) Fonts() []Font { return d.fonts }

func (d *Doc) readFonts(v any) {
	list, _ := v.([]any)
	for _, it := range list {
		f := object(it)
		x := Font{Family: str(f["family"]), File: str(f["file"])}
		if x.Family != "" && len(x.Family) <= 128 && x.File != "" && len(d.fonts) < MaxFonts {
			d.fonts = append(d.fonts, x)
		}
	}
}

// Info is what a drawing offers a script.
type Info struct {
	ViewBox    []float64   `json:"viewBox"`
	IDs        []string    `json:"ids"`
	Tags       []string    `json:"tags"`
	States     []string    `json:"states"`
	Animations []Animation `json:"animations"`
	Define     bool        `json:"define"` // a frame takes the script's own animations (State.Define)
	Fonts      []Font      `json:"fonts"`
	Cells      []string    `json:"cells,omitempty"` // the sizes of its character art, "<cols>x<rows>"
}

// Animation is a declared animation.
type Animation struct {
	ID       string  `json:"id"`
	Target   string  `json:"target"`
	Slot     string  `json:"slot"`
	Duration float64 `json:"duration"` // milliseconds
	Repeat   bool    `json:"repeat"`
	Start    string  `json:"start"` // "script", "load" or "click"
}

// Info lists the drawing's names.
func (d *Doc) Info() Info {
	ids, tags := map[string]any{}, map[string]any{}
	for _, l := range d.layers {
		if l.id != "" {
			ids[l.id] = nil
		}
		for _, t := range l.tags {
			tags[t] = nil
		}
	}
	states := map[string]any{}
	for k := range d.states {
		states[k] = nil
	}
	out := Info{ViewBox: d.viewBox, IDs: sortedKeys(ids), Tags: sortedKeys(tags), States: sortedKeys(states),
		Animations: []Animation{}, Define: true, Fonts: append([]Font{}, d.fonts...), Cells: d.cellSizes()}
	for _, a := range d.anims {
		d, _ := a.keys[len(a.keys)-1][0].(float64)
		out.Animations = append(out.Animations, Animation{a.id, a.target, a.slot, d, a.repeat, a.start})
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// text is a value as it is written into SVG: numbers as %.14g.
func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case float64:
		return fmt.Sprintf("%.14g", x)
	case string:
		return x
	}
	return fmt.Sprint(v)
}

var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

// Escape makes text safe to stand inside an SVG element or attribute.
func Escape(v any) string {
	return escaper.Replace(strings.Map(func(r rune) rune {
		if r < 32 && r != '\t' && r != '\n' && r != '\r' {
			return -1
		}
		return r
	}, text(v)))
}

type matrix [6]float64

var identity = matrix{1, 0, 0, 1, 0, 0}

func times(m, n matrix) matrix {
	return matrix{m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1], m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5]}
}

func inverse(m matrix) matrix {
	det := m[0]*m[3] - m[1]*m[2]
	if det == 0 {
		return identity
	}
	return matrix{m[3] / det, -m[1] / det, -m[2] / det, m[0] / det,
		(m[2]*m[5] - m[3]*m[4]) / det, (m[1]*m[4] - m[0]*m[5]) / det}
}

func number(v any, def float64) float64 {
	n, ok := v.(float64)
	if s, isStr := v.(string); isStr {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		n, ok = f, err == nil
	}
	if !ok || n != n || n > 1e9 || n < -1e9 {
		return def
	}
	return n
}

func round(v float64) float64 {
	r := math.Floor(v*10000+0.5) / 10000
	if r == 0 {
		return 0
	}
	return r
}

var slotName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}$`)

type changes map[string]any // part id or "tag:<name>" -> slot values

// scene is the changes one layer is drawn with: the script's parts, the row's, the states that
// are set and the animations that run.
type scene struct {
	parts, extra changes
	states       []map[string]any
	running      []running
	ease         func(string, float64) float64
}

type running struct {
	a    *animation
	play string // the run the front end shows; "" when it is sampled here
	at   float64
	last bool // sampled at the last key
}

// each calls fn with what t says for every name the layer is addressed by (tags first, so that
// what names the part itself wins).
func (l *layer) each(t map[string]any, fn func(k string, v any)) {
	for _, name := range l.targets {
		for k, v := range object(t[name]) {
			if slotName.MatchString(k) {
				fn(k, v)
			}
		}
	}
}

// tracks are the animations that run on a layer, by slot.
func (s *scene) tracks(l *layer) map[string]running {
	out := map[string]running{}
	for _, name := range l.targets {
		for _, r := range s.running {
			if r.a.target == name {
				out[r.a.slot] = r
			}
		}
	}
	for slot, r := range out {
		if r.a.rests {
			r.a = s.resting(l, r.a)
			out[slot] = r
		}
	}
	return out
}

// resting is a with its keys of only a time given the value the layer's slot has without any
// animation.
func (s *scene) resting(l *layer, a *animation) *animation {
	still := *s
	still.running = nil
	values, _ := still.values(l, false)
	rest, ok := values[a.slot]
	if !ok {
		switch a.slot {
		case "x", "y", "rotate", "skewX", "skewY":
			rest = 0.0
		case "scale", "scaleX", "scaleY", "opacity":
			rest = 1.0
		case "visible":
			rest = l.visible
		default: // nothing to start from: the first value there is
			for _, k := range a.keys {
				if k[1] != nil {
					rest = k[1]
					break
				}
			}
		}
	}
	out := *a
	out.rests, out.keys = false, make([][]any, len(a.keys))
	// numbers move from a number, also where the slot was written as text
	for _, k := range a.keys {
		if _, ok := k[1].(float64); ok {
			if n := number(rest, math.NaN()); !math.IsNaN(n) {
				rest = n
			}
			break
		}
	}
	for i, k := range a.keys {
		out.keys[i] = k
		if k[1] == nil {
			out.keys[i] = []any{k[0], rest}
		}
	}
	return &out
}

// values are a layer's values: its slots, then the parts, the row, the states in the order they
// were set, and the animations (one the front end plays is at its last key here, none when
// played is false). set marks what did not come from the slots.
func (s *scene) values(l *layer, played bool) (out map[string]any, set map[string]bool) {
	out, set = map[string]any{}, map[string]bool{}
	for k, v := range l.slots {
		out[k] = v
	}
	put := func(k string, v any) { out[k], set[k] = v, true }
	l.each(s.parts, put)
	l.each(s.extra, put)
	for _, st := range s.states {
		l.each(st, put)
	}
	for slot, r := range s.tracks(l) {
		if r.play == "" || played {
			put(slot, s.sample(r))
		}
	}
	return out, set
}

// sample is the value an animation gives its slot. Numbers and # colours move between keys;
// anything else holds a key until the next.
func (s *scene) sample(r running) any {
	keys := r.a.keys
	last := keys[len(keys)-1]
	end, _ := last[0].(float64)
	t := r.at
	if r.play != "" || r.last {
		return last[1]
	}
	if r.a.repeat && end > 0 {
		t = math.Mod(t, end)
	}
	if t >= end {
		return last[1]
	}
	for i := len(keys) - 2; i >= 0; i-- {
		from, _ := keys[i][0].(float64)
		to, _ := keys[i+1][0].(float64)
		if t >= from {
			f := 1.0
			if to > from {
				f = (t - from) / (to - from)
			}
			if s.ease != nil && r.a.ease != "" {
				f = s.ease(r.a.ease, f)
			}
			return between(keys[i][1], keys[i+1][1], f)
		}
	}
	return keys[0][1]
}

var hexColour = regexp.MustCompile(`^#(?:[0-9A-Fa-f]{3,4}|[0-9A-Fa-f]{6}|[0-9A-Fa-f]{8})$`)

func rgba(v any) ([4]float64, bool) {
	var out [4]float64
	h := str(v)
	if !hexColour.MatchString(h) {
		return out, false
	}
	h = h[1:]
	if len(h) < 6 {
		long := ""
		for _, c := range h {
			long += string(c) + string(c)
		}
		h = long
	}
	if len(h) == 6 {
		h += "ff"
	}
	for i := range out {
		n, _ := strconv.ParseUint(h[2*i:2*i+2], 16, 8)
		out[i] = float64(n)
	}
	return out, true
}

func between(a, b any, f float64) any {
	if x, ok := a.(float64); ok {
		if y, ok := b.(float64); ok {
			return round(x + (y-x)*f)
		}
	}
	x, ok1 := rgba(a)
	y, ok2 := rgba(b)
	if !ok1 || !ok2 {
		return a
	}
	var c [4]int
	for i := range c {
		c[i] = int(math.Max(0, math.Min(255, math.Floor(x[i]+(y[i]-x[i])*f+0.5))))
	}
	if c[3] == 255 {
		return fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2])
	}
	return fmt.Sprintf("#%02x%02x%02x%02x", c[0], c[1], c[2], c[3])
}

func shows(v any) bool { return v != false && v != "false" && v != float64(0) }

type place struct {
	transform string
	opacity   float64
	box       []float64
	picture   []float64 // png_box moved as box is
	hidden    bool      // at rest, though an animation may show it
	chain     []Level   // with tracks, when something moves it
	tracks    []Track
}

func matrixText(m []float64) string {
	return "matrix(" + text(m[0]) + " " + text(m[1]) + " " + text(m[2]) + " " + text(m[3]) + " " + text(m[4]) + " " + text(m[5]) + ")"
}

// the slots that move or fade a part and what is inside it
var placing = map[string]bool{"x": true, "y": true, "rotate": true, "scale": true, "scaleX": true, "scaleY": true,
	"skewX": true, "skewY": true, "opacity": true, "visible": true}

// placed says whether a layer shows, its transforms, its opacity and where its box has moved to.
func placed(l *layer, s *scene) (place, bool) {
	var transforms []string
	var out place
	opacity := 1.0
	now, authored := identity, identity
	for i, x := range l.chain {
		tracks := s.tracks(x)
		v, _ := s.values(x, true)
		shown, ok := v["visible"]
		if !ok {
			shown = x.visible
		}
		if !shows(shown) {
			if tracks["visible"].play == "" {
				return place{}, false
			}
			out.hidden = true
		}
		level := Level{Matrix: x.transform, X: number(v["x"], 0), Y: number(v["y"], 0), Rotate: number(v["rotate"], 0),
			Scale: number(v["scale"], 1), ScaleX: number(v["scaleX"], 1), ScaleY: number(v["scaleY"], 1),
			SkewX: number(v["skewX"], 0), SkewY: number(v["skewY"], 0), Opacity: math.Max(0, math.Min(1, number(v["opacity"], 1))), Visible: shows(shown)}
		opacity *= level.Opacity
		if m := x.transform; m != nil {
			transforms = append(transforms, matrixText(m))
			now, authored = times(now, matrix(m)), times(authored, matrix(m))
		}
		o := x.origin
		if o == nil {
			// the centre of the box taken back into the parent's coordinates
			back := inverse(authored)
			cx, cy := x.box[0]+x.box[2]/2, x.box[1]+x.box[3]/2
			o = []float64{back[0]*cx + back[2]*cy + back[4], back[1]*cx + back[3]*cy + back[5]}
		}
		level.Origin = o
		out.chain = append(out.chain, level)
		for _, slot := range slices.Sorted(maps.Keys(tracks)) {
			// what is not placing replaces a placeholder, and only in the layer itself
			if r := tracks[slot]; r.play != "" && (placing[slot] || x == l) {
				a := r.a
				out.tracks = append(out.tracks, Track{ID: a.id, Run: r.play, At: i, Slot: slot, Keys: a.keys, Repeat: a.repeat, Ease: a.ease})
			}
		}
		dx, dy := level.X, level.Y
		if dx != 0 || dy != 0 {
			transforms = append(transforms, "translate("+text(dx)+" "+text(dy)+")")
			now = times(now, matrix{1, 0, 0, 1, dx, dy})
		}
		turn, sx, sy := level.Rotate, level.Scale*level.ScaleX, level.Scale*level.ScaleY
		if turn == 0 && sx == 1 && sy == 1 && level.SkewX == 0 && level.SkewY == 0 {
			continue
		}
		steps := []string{"translate(" + text(o[0]) + " " + text(o[1]) + ")"}
		now = times(now, matrix{1, 0, 0, 1, o[0], o[1]})
		if turn != 0 {
			steps = append(steps, "rotate("+text(turn)+")")
			sin, cos := math.Sincos(turn * math.Pi / 180)
			now = times(now, matrix{cos, sin, -sin, cos, 0, 0})
		}
		if k := level.SkewX; k != 0 {
			steps = append(steps, "skewX("+text(k)+")")
			now = times(now, matrix{1, 0, math.Tan(k * math.Pi / 180), 1, 0, 0})
		}
		if k := level.SkewY; k != 0 {
			steps = append(steps, "skewY("+text(k)+")")
			now = times(now, matrix{1, math.Tan(k * math.Pi / 180), 0, 1, 0, 0})
		}
		if sx != 1 || sy != 1 {
			by := text(sx)
			if sy != sx {
				by += " " + text(sy)
			}
			steps = append(steps, "scale("+by+")")
			now = times(now, matrix{sx, 0, 0, sy, 0, 0})
		}
		steps = append(steps, "translate("+text(-o[0])+" "+text(-o[1])+")")
		now = times(now, matrix{1, 0, 0, 1, -o[0], -o[1]})
		transforms = append(transforms, strings.Join(steps, " "))
	}
	// the authored box, moved by the difference between the transforms now and as authored
	d := times(now, inverse(authored))
	moved := func(b []float64) []float64 {
		x1, y1, x2, y2 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, c := range [][2]float64{{b[0], b[1]}, {b[0] + b[2], b[1]}, {b[0], b[1] + b[3]}, {b[0] + b[2], b[1] + b[3]}} {
			px, py := d[0]*c[0]+d[2]*c[1]+d[4], d[1]*c[0]+d[3]*c[1]+d[5]
			x1, y1, x2, y2 = math.Min(x1, px), math.Min(y1, py), math.Max(x2, px), math.Max(y2, py)
		}
		return []float64{round(x1), round(y1), round(x2 - x1), round(y2 - y1)}
	}
	out.transform, out.opacity = strings.Join(transforms, " "), opacity
	out.box = moved(l.box)
	out.picture = out.box
	if l.pngBox != nil {
		out.picture = moved(l.pngBox)
	}
	return out, true
}

var slot = regexp.MustCompile(`\{\{([A-Za-z_][A-Za-z0-9_.-]{0,63})\}\}`)

var (
	reference = regexp.MustCompile(`^(?:url\(\s*['"]?#[^'"()\s]+['"]?\s*\)|#?[A-Za-z_][A-Za-z0-9_.:-]*|(?:[a-z-]+\([^()<>]*\)\s*)+)$`)
	outside   = regexp.MustCompile(`url\(\s*['"]?(?:[^#\s'"]|$)`) // a url() that leaves the document
	firstID   = regexp.MustCompile(`^<[A-Za-z]+\b[^>]*?\sid\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// effect is a layer's mask or filter: the definition it needs (when written out) and the value of
// the attribute.
func effect(kind, v string) (def, value string) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", ""
	}
	if !strings.HasPrefix(v, "<") {
		switch {
		case !reference.MatchString(v) || outside.MatchString(v):
			return "", ""
		case strings.ContainsRune(v, '('):
			return "", Escape(v)
		}
		return "", "url(#" + Escape(strings.TrimPrefix(v, "#")) + ")"
	}
	id := "mudart-" + kind
	open := "<" + kind
	switch {
	case strings.HasPrefix(v, open) && len(v) > len(open) && strings.ContainsRune(" \t\r\n>/", rune(v[len(open)])):
		if m := firstID.FindStringSubmatch(v); m != nil {
			id = m[1] + m[2]
		} else {
			v = open + ` id="` + id + `"` + v[len(open):]
		}
	default: // only what goes inside it
		v = open + ` id="` + id + `">` + v + "</" + kind + ">"
	}
	return v, "url(#" + Escape(id) + ")"
}

// definition is one element of a drawing's defs, with the ids it declares.
type definition struct {
	text string
	ids  []string
}

// definitions takes defs apart into its top elements; nil when it is not elements alone.
func definitions(defs string) []definition {
	if defs == "" {
		return nil
	}
	dec := xml.NewDecoder(strings.NewReader(defs))
	var out []definition
	var one definition
	depth, start := 0, int64(0)
	for {
		at := dec.InputOffset()
		t, err := dec.RawToken()
		if err == io.EOF && depth == 0 {
			return out
		}
		if err != nil {
			return nil
		}
		switch x := t.(type) {
		case xml.StartElement:
			if depth == 0 {
				one, start = definition{}, at
			}
			depth++
			for _, a := range x.Attr {
				if a.Name.Local == "id" && a.Value != "" {
					one.ids = append(one.ids, a.Value)
				}
			}
		case xml.EndElement:
			if depth--; depth < 0 {
				return nil
			}
			if depth == 0 {
				one.text = defs[start:dec.InputOffset()]
				out = append(out, one)
			}
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(x)) != "" {
				return nil
			}
		}
	}
}

// needed is the part of the drawing's defs that markup refers to: what declares no id (a style
// sheet), what is named as #id, and what those name in turn.
func (d *Doc) needed(markup string) string {
	if d.defList == nil {
		return d.defs
	}
	take := make([]bool, len(d.defList))
	var from strings.Builder
	from.WriteString(markup)
	add := func(i int) {
		take[i] = true
		from.WriteString(d.defList[i].text)
	}
	for i, x := range d.defList {
		if len(x.ids) == 0 {
			add(i)
		}
	}
	for again := true; again; {
		again = false
		text := from.String()
		for i, x := range d.defList {
			if !take[i] && slices.ContainsFunc(x.ids, func(id string) bool { return strings.Contains(text, "#"+id) }) {
				add(i)
				again = true
			}
		}
	}
	var out strings.Builder
	for i, x := range d.defList {
		if take[i] {
			out.WriteString(x.text)
		}
	}
	return out.String()
}

// compose writes what a caller that draws `draws` shows for a layer, noting in skipped what it
// has to leave out; ok is false when there is nothing it can show. template leaves the
// placeholders in and always makes the group that places the part, for Anim. With apart
// (State.Place) a layer that can move leaves its transform and opacity to Layer.Place.
func (d *Doc) compose(l *layer, s *scene, w place, draws string, skipped map[string]bool, template, apart bool) (Layer, bool) {
	source, has := l.svg, l.hasSVG
	switch draws {
	case "pictures":
		has = false
		if l.png == "" {
			skipped["drawing"] = true
			return Layer{}, false
		}
	case "simple":
		if l.basic != "" {
			source, has = l.basic, true
		} else if l.png != "" {
			has = false
		}
	}
	if !has {
		if l.png == "" {
			return Layer{}, false
		}
		b := w.picture
		return Layer{PNG: l.png, X: b[0], Y: b[1], W: b[2], H: b[3]}, true
	}
	rect := l.clip
	if rect == nil {
		rect = d.viewBox
	}
	v, set := s.values(l, true)
	used := map[string]bool{}
	filled := func(markup string) string {
		return slot.ReplaceAllStringFunc(markup, func(m string) string {
			name := m[2 : len(m)-2]
			used[name] = true
			if template {
				return m
			}
			return Escape(v[name])
		})
	}
	body, defs, clipped := filled(source), "", false
	if draws == "full" {
		// on the part, inside what places it: the mask, then the filter around it
		for _, e := range [][2]string{{"mask", l.mask}, {"filter", l.filter}} {
			def, value := effect(e[0], e[1])
			defs += filled(def)
			if value != "" {
				body = "<g " + e[0] + `="` + value + `">` + body + "</g>"
			}
		}
		if l.clipPath != "" {
			clipped = true
			defs += `<clipPath id="mudart-clip"><path d="` + Escape(l.clipPath) + `"/></clipPath>`
		}
	} else if l.basic == "" { // `basic` is the author's own stand-in
		for what, there := range map[string]bool{"mask": l.mask != "", "filter": l.filter != "", "clip path": l.clipPath != ""} {
			if there {
				skipped[what] = true
			}
		}
	}
	a := ""
	var at *Placement
	if apart && l.movable {
		at = &Placement{Transform: w.transform, Opacity: round(w.opacity)}
	} else {
		if w.transform != "" {
			a += ` transform="` + w.transform + `"`
		}
		if w.opacity < 1 {
			a += ` opacity="` + text(round(w.opacity)) + `"`
		}
	}
	// a colour set on a part with no placeholder for it is inherited by what states none
	for _, name := range []string{"fill", "stroke"} {
		if set[name] && !used[name] {
			a += " " + name + `="` + Escape(v[name]) + `"`
		}
	}
	switch {
	case template || at != nil:
		body = `<g data-mudart="pos"` + a + ">" + body + "</g>"
	case a != "":
		body = "<g" + a + ">" + body + "</g>"
	}
	if clipped { // the clip is in drawing units, so it goes outside what moves the part
		body = `<g clip-path="url(#mudart-clip)">` + body + "</g>"
	}
	view := text(rect[0]) + " " + text(rect[1]) + " " + text(rect[2]) + " " + text(rect[3])
	shared := d.defs
	if apart && d.defs != "" {
		refs := defs + body
		if template { // a placeholder may become a reference while it plays
			values, _ := s.values(l, false)
			refs += fmt.Sprint(values, w.tracks)
		}
		shared = d.needed(refs)
	}
	return Layer{SVG: `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="` + view + `">` +
		shared + defs + body + "</svg>", X: rect[0], Y: rect[1], W: rect[2], H: rect[3], Place: at}, true
}

type row struct {
	key, value any
	clickable  bool
}

// Frame is what to draw with the changes of s.
func (d *Doc) Frame(s State) (Frame, error) {
	parts, rows, hits := changes(object(s.Parts)), object(s.Rows), object(s.Hits)
	out := Frame{ViewBox: d.viewBox, Layers: []Layer{}, Hits: []Hit{}, Boxes: map[string][]float64{}}
	draws := s.Draws
	if draws != "simple" && draws != "pictures" {
		draws = "full"
	}
	base := scene{parts: parts, ease: s.Ease}
	names, _ := s.States.([]any)
	for _, n := range names {
		if st := d.states[str(n)]; st != nil && len(base.states) < MaxStates {
			base.states = append(base.states, st)
		}
	}
	runs, _ := s.Animations.([]any)
	anims := d.with(s.Define)
	listed := map[string]bool{}
	for _, v := range runs {
		listed[str(object(v)["id"])] = true
	}
	// what starts with the drawing runs unless the caller says something about it
	for _, a := range anims {
		if a.start == "load" && !listed[a.id] {
			r := running{a: a, last: true}
			if s.Animates {
				r.play = "load"
			}
			base.running = append(base.running, r)
		}
	}
	for _, v := range runs {
		in := object(v)
		id := str(in["id"])
		i := slices.IndexFunc(anims, func(a *animation) bool { return a.id == id })
		if i < 0 || in["stop"] == true || len(base.running) >= MaxAnimations+MaxDefined {
			continue
		}
		r := running{a: anims[i], last: true}
		switch p := in["play"].(type) {
		case bool:
			if p {
				r.play = "on"
			}
		case float64:
			r.play = text(p)
		}
		if at, ok := in["at"].(float64); ok && at >= 0 {
			r.at, r.last = at, false
		}
		base.running = append(base.running, r)
	}
	skipped := map[string]bool{}
	size, moving := 0, 0
	var characters []cellInstance
	hit := func(h Hit, l *layer, w place) {
		h.X, h.Y, h.W, h.H = w.box[0], w.box[1], w.box[2], w.box[3]
		if l.hitPath != "" {
			if draws == "full" {
				h.Path, h.Transform = l.hitPath, w.transform
			} else {
				skipped["hit path"] = true
			}
		}
		out.Hits = append(out.Hits, h)
	}
	draw := func(l *layer, extra changes, suffix string, r *row, template *layer) {
		sc := base
		sc.extra = extra
		w, ok := placed(l, &sc)
		if !ok || size > maxOutput {
			return
		}
		key := l.id
		if key == "" {
			key = "#" + strconv.Itoa(l.index)
		}
		key += suffix
		if item, ok := d.compose(l, &sc, w, draws, skipped, false, s.Place); ok {
			item.Key, item.Hidden = key, w.hidden
			if len(w.tracks) > 0 && item.SVG != "" && draws == "full" && moving < MaxAnimated {
				moving++
				t, _ := d.compose(l, &sc, w, draws, skipped, true, s.Place)
				v, _ := sc.values(l, false)
				item.Anim = &Anim{SVG: t.SVG, Values: v, Chain: w.chain, Tracks: w.tracks}
				size += len(t.SVG)
			}
			size += len(item.SVG)
			out.Layers = append(out.Layers, item)
		}
		if w.hidden {
			return
		}
		if s.Cells && len(d.cellData()) > 0 {
			if in, shown := instance(l, &sc); shown && len(characters) < MaxLayers {
				characters = append(characters, in)
			}
		}
		if l.id != "" && suffix == "" {
			out.Boxes[l.id] = w.box
		}
		// what the script says about clicking it: by its id, else by the first of its tags
		var h map[string]any
		ref := ""
		for i := -1; i < len(l.tags) && ref == ""; i++ {
			name := l.id
			if i >= 0 {
				name = "tag:" + l.tags[i]
			}
			if name == "" {
				continue
			}
			switch x := hits[name].(type) {
			case map[string]any:
				h, ref = x, name
			case []any: // an empty Lua table
				ref = name
			}
		}
		// what a click on it starts
		var play []string
		clicked := ""
		for _, a := range anims {
			if a.start == "click" && slices.Contains(l.targets, a.target) {
				play = append(play, a.id)
				if clicked == "" || a.target == l.id {
					clicked = a.target
				}
			}
		}
		if ref == "" {
			ref = clicked
		}
		switch {
		case r != nil && l == template && r.clickable:
			hit(Hit{Ref: template.id, Key: r.key, Value: r.value, Rows: template.id, Name: h["name"], Play: play}, l, w)
		case r != nil && l == template && play == nil:
		case ref != "":
			x := Hit{Ref: ref, Key: l.id, Name: h["name"], Play: play}
			if l.id == "" {
				x.Key = ref
			}
			if r != nil {
				x.Key, x.Rows = r.key, template.id
			} else if v := h["value"]; v != nil && v != false {
				x.Key = v
			}
			hit(x, l, w)
		}
	}
	for _, l := range d.layers {
		t := l.template
		switch {
		case t == nil:
			draw(l, nil, "", nil, nil)
		case l == t: // the template and what is inside it, once for each row
			list, _ := rows[t.id].([]any)
			for i, v := range list {
				if i >= MaxRows {
					break
				}
				in := object(v)
				extra := changes{}
				if self := in["self"]; self != nil {
					extra[t.id] = self
				}
				ps, _ := in["parts"].([]any)
				for _, p := range ps {
					p := object(p)
					ref := str(p["ref"])
					if ref == "" {
						continue
					}
					merged := map[string]any{}
					for k, x := range object(extra[ref]) {
						merged[k] = x
					}
					for k, x := range object(p["attrs"]) {
						merged[k] = x
					}
					extra[ref] = merged
				}
				r := &row{key: in["key"], value: in["value"], clickable: in["clickable"] != nil && in["clickable"] != false}
				if r.key == nil || r.key == false {
					r.key = strconv.Itoa(i)
				}
				for _, x := range d.layers {
					if x.template == t {
						draw(x, extra, "@"+text(r.key), r, t)
					}
				}
			}
		}
	}
	if s.Cells && len(d.cellData()) > 0 {
		out.Cells = d.grids(characters)
	}
	out.Skipped = slices.Sorted(maps.Keys(skipped))
	if size > maxOutput {
		return out, errors.New("mudart: the drawing is too large")
	}
	return out, nil
}
