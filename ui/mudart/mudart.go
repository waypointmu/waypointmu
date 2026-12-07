// SPDX-License-Identifier: GPL-3.0-or-later

// Package mudart reads compiled art (<name>.mudart; gmcpkg standard, document 14) and works out
// what to draw: layers (complete SVG documents or pictures, each with a rectangle), click areas
// and the places of the named parts. It draws nothing. It follows cairn's Lua reader and is
// checked against the same vectors (cairn-lua tests/vectors/mudart).
package mudart

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Limits on one drawing.
const (
	MaxBytes  = 4 << 20
	MaxLayers = 2000
	MaxRows   = 200
	maxOutput = 16 << 20 // composed SVG of one frame
)

type layer struct {
	index     int
	id        string
	box       []float64
	svg, png  string
	slots     map[string]any
	origin    []float64
	transform []float64
	parent    string
	repeated  bool
	clip      []float64
	visible   bool
	chain     []*layer // enclosing parts, outermost first, then itself
	template  *layer   // the repeated part it belongs to
}

// Doc is a checked drawing.
type Doc struct {
	viewBox []float64
	defs    string
	layers  []*layer
	byID    map[string]*layer
}

// State is the changes made to a drawing's parts. It is read leniently: a value of the wrong shape
// is no change.
type State struct {
	Parts any `json:"parts"` // id -> attributes
	Rows  any `json:"rows"`  // template id -> rows {key, value, self, parts {{ref, attrs}}, clickable}
	Hits  any `json:"hits"`  // id -> {value, name}: the parts that can be clicked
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
}

// Frame is what to draw now.
type Frame struct {
	ViewBox []float64            `json:"viewBox"`
	Layers  []Layer              `json:"layers"`
	Hits    []Hit                `json:"hits"`
	Boxes   map[string][]float64 `json:"boxes"`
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
	var raw map[string]any
	if err := json.Unmarshal(source, &raw); err != nil {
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
		x := &layer{index: i + 1, id: str(l["id"]), box: box, svg: svg, png: png, slots: object(l["slots"]),
			origin: numbers(l["origin"], 2), transform: numbers(l["transform"], 6), parent: str(l["parent"]),
			repeated: l["repeat"] == true, clip: numbers(l["clip"], 4), visible: l["visible"] != false}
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
			if x.repeated {
				l.template = x
				break
			}
		}
	}
	return d, nil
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

var attrs = map[string]bool{"fill": true, "stroke": true, "opacity": true, "text": true, "x": true, "y": true,
	"rotate": true, "scale": true, "visible": true, "width": true, "height": true}

type changes map[string]any // part id -> attributes

// values are a layer's values now: its slots, then what was set on the part, then what a row set.
func values(l *layer, parts, extra changes) (out map[string]any, set map[string]bool) {
	out, set = map[string]any{}, map[string]bool{}
	for k, v := range l.slots {
		out[k] = v
	}
	if l.id == "" {
		return out, set
	}
	for _, t := range []changes{parts, extra} {
		for k, v := range object(t[l.id]) {
			if attrs[k] {
				out[k], set[k] = v, true
			}
		}
	}
	return out, set
}

type place struct {
	transform string
	opacity   float64
	box       []float64
}

// placed says whether a layer shows, its transforms, its opacity and where its box has moved to.
func placed(l *layer, parts, extra changes) (place, bool) {
	var transforms []string
	opacity := 1.0
	now, authored := identity, identity
	for _, x := range l.chain {
		v, _ := values(x, parts, extra)
		shown, ok := v["visible"]
		if !ok {
			shown = x.visible
		}
		if shown == false || shown == "false" || shown == float64(0) {
			return place{}, false
		}
		opacity *= math.Max(0, math.Min(1, number(v["opacity"], 1)))
		if m := x.transform; m != nil {
			transforms = append(transforms, "matrix("+text(m[0])+" "+text(m[1])+" "+text(m[2])+" "+text(m[3])+" "+text(m[4])+" "+text(m[5])+")")
			now, authored = times(now, matrix(m)), times(authored, matrix(m))
		}
		dx, dy := number(v["x"], 0), number(v["y"], 0)
		if dx != 0 || dy != 0 {
			transforms = append(transforms, "translate("+text(dx)+" "+text(dy)+")")
			now = times(now, matrix{1, 0, 0, 1, dx, dy})
		}
		turn, scale := number(v["rotate"], 0), number(v["scale"], 1)
		if turn == 0 && scale == 1 {
			continue
		}
		o := x.origin
		if o == nil {
			// the centre of the box taken back into the parent's coordinates
			back := inverse(authored)
			cx, cy := x.box[0]+x.box[2]/2, x.box[1]+x.box[3]/2
			o = []float64{back[0]*cx + back[2]*cy + back[4], back[1]*cx + back[3]*cy + back[5]}
		}
		steps := []string{"translate(" + text(o[0]) + " " + text(o[1]) + ")"}
		now = times(now, matrix{1, 0, 0, 1, o[0], o[1]})
		if turn != 0 {
			steps = append(steps, "rotate("+text(turn)+")")
			s, c := math.Sincos(turn * math.Pi / 180)
			now = times(now, matrix{c, s, -s, c, 0, 0})
		}
		if scale != 1 {
			steps = append(steps, "scale("+text(scale)+")")
			now = times(now, matrix{scale, 0, 0, scale, 0, 0})
		}
		steps = append(steps, "translate("+text(-o[0])+" "+text(-o[1])+")")
		now = times(now, matrix{1, 0, 0, 1, -o[0], -o[1]})
		transforms = append(transforms, strings.Join(steps, " "))
	}
	// the authored box, moved by the difference between the transforms now and as authored
	d := times(now, inverse(authored))
	b := l.box
	x1, y1, x2, y2 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, c := range [][2]float64{{b[0], b[1]}, {b[0] + b[2], b[1]}, {b[0], b[1] + b[3]}, {b[0] + b[2], b[1] + b[3]}} {
		px, py := d[0]*c[0]+d[2]*c[1]+d[4], d[1]*c[0]+d[3]*c[1]+d[5]
		x1, y1, x2, y2 = math.Min(x1, px), math.Min(y1, py), math.Max(x2, px), math.Max(y2, py)
	}
	return place{strings.Join(transforms, " "), opacity, []float64{round(x1), round(y1), round(x2 - x1), round(y2 - y1)}}, true
}

var slot = regexp.MustCompile(`\{\{([A-Za-z_]+)\}\}`)

func (d *Doc) compose(l *layer, parts, extra changes, w place) Layer {
	if l.png != "" {
		return Layer{PNG: l.png, X: w.box[0], Y: w.box[1], W: w.box[2], H: w.box[3]}
	}
	rect := l.clip
	if rect == nil {
		rect = d.viewBox
	}
	v, set := values(l, parts, extra)
	used := map[string]bool{}
	body := slot.ReplaceAllStringFunc(l.svg, func(m string) string {
		name := m[2 : len(m)-2]
		used[name] = true
		return Escape(v[name])
	})
	a := ""
	if w.transform != "" {
		a += ` transform="` + w.transform + `"`
	}
	if w.opacity < 1 {
		a += ` opacity="` + text(round(w.opacity)) + `"`
	}
	// a colour set on a part with no placeholder for it is inherited by what states none
	for _, name := range []string{"fill", "stroke"} {
		if set[name] && !used[name] {
			a += " " + name + `="` + Escape(v[name]) + `"`
		}
	}
	if a != "" {
		body = "<g" + a + ">" + body + "</g>"
	}
	view := text(rect[0]) + " " + text(rect[1]) + " " + text(rect[2]) + " " + text(rect[3])
	return Layer{SVG: `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="` + view + `">` +
		d.defs + body + "</svg>", X: rect[0], Y: rect[1], W: rect[2], H: rect[3]}
}

type row struct {
	key, value any
	clickable  bool
}

// Frame is what to draw with the changes of s.
func (d *Doc) Frame(s State) (Frame, error) {
	parts, rows, hits := changes(object(s.Parts)), object(s.Rows), object(s.Hits)
	out := Frame{ViewBox: d.viewBox, Layers: []Layer{}, Hits: []Hit{}, Boxes: map[string][]float64{}}
	size := 0
	hit := func(h Hit, w place) {
		h.X, h.Y, h.W, h.H = w.box[0], w.box[1], w.box[2], w.box[3]
		out.Hits = append(out.Hits, h)
	}
	draw := func(l *layer, extra changes, suffix string, r *row, template *layer) {
		w, ok := placed(l, parts, extra)
		if !ok || size > maxOutput {
			return
		}
		item := d.compose(l, parts, extra, w)
		size += len(item.SVG)
		item.Key = l.id
		if item.Key == "" {
			item.Key = "#" + strconv.Itoa(l.index)
		}
		item.Key += suffix
		out.Layers = append(out.Layers, item)
		if l.id != "" && suffix == "" {
			out.Boxes[l.id] = w.box
		}
		var h map[string]any
		isHit := false
		if l.id != "" {
			h, isHit = hits[l.id].(map[string]any)
			if _, empty := hits[l.id].([]any); empty {
				isHit = true
			}
		}
		switch {
		case r != nil && l == template:
			if r.clickable {
				hit(Hit{Ref: template.id, Key: r.key, Value: r.value, Rows: template.id, Name: h["name"]}, w)
			}
		case isHit:
			x := Hit{Ref: l.id, Key: l.id, Name: h["name"]}
			if r != nil {
				x.Key, x.Rows = r.key, template.id
			} else if v := h["value"]; v != nil && v != false {
				x.Key = v
			}
			hit(x, w)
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
	if size > maxOutput {
		return out, errors.New("mudart: the drawing is too large")
	}
	return out, nil
}
