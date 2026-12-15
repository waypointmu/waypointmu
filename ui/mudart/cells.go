// SPDX-License-Identifier: GPL-3.0-or-later

package mudart

// Character art for terminals (document 14, section 7): grids of ready-made characters, one per
// size. Frame resolves each against the changes of the moment; the terminal picks the largest
// that fits. A run's text is made of printable characters only: nothing of a drawing can reach
// the terminal as a control sequence.

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Limits on character art.
const (
	MaxCellGrids = 16
	MaxCellSize  = 1000 // columns and rows of one grid (the schema's)
	maxCellParts = 4000
	maxCellRuns  = 100000  // of one drawing, and of one resolved frame
	maxCellRun   = 1000    // characters of one run
	maxCellText  = 1 << 20 // bytes of text in one resolved frame
)

type cellRun struct {
	skip   int    // cells left untouched; the rest is empty then
	text   string // literal, already clean
	slot   string // or the slot whose value is the text
	fg, bg string // "#rrggbb", "{{slot}}" or "" for the terminal's own
	width  int    // 0: as long as the text
}

type cellPart struct {
	layer, x, y int
	lines       [][]cellRun
}

type cellGrid struct {
	cols, rows int
	parts      []cellPart // in layer order
}

// CellGrid is one size of a drawing in characters, resolved.
type CellGrid struct {
	Cols  int        `json:"cols"`
	Rows  int        `json:"rows"`
	Parts []CellPart `json:"parts"` // in drawing order
}

// CellPart is the characters of one part. A line is a list of runs, each a number of cells left
// untouched or [text, foreground, background, width]: a colour is "#rrggbb" or "" for the
// terminal's own, and width 0 means as long as the text.
type CellPart struct {
	X     int     `json:"x"`
	Y     int     `json:"y"`
	Lines [][]any `json:"lines"`
	// Matrix, when set, is how the part is turned, scaled, skewed or resized from where the grid
	// has it, in drawing units. X and Y then do not include its movement: the matrix does. A client
	// that cannot transform characters draws it as it is.
	Matrix []float64 `json:"matrix,omitempty"`
	// Align is the text-anchor of the part's lettering, "middle" or "end"; "" the start. A slot's
	// text longer or shorter than its run is placed by it.
	Align string `json:"align,omitempty"`
	// Layer is the part's index in the drawing, for what a client keeps by part.
	Layer int `json:"layer"`
}

// cellText keeps the characters that take a cell of their own and print: no controls (so no
// escape sequences), no bidirectional or other format characters, no combining marks.
func cellText(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if r == '\t' {
			r = ' '
		}
		if r == unicode.ReplacementChar || !unicode.IsGraphic(r) || unicode.In(r, unicode.Mn, unicode.Me) {
			continue
		}
		if n++; n > maxCellRun {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// cellColour is a colour as a grid writes it, "" when it is none this client knows.
func cellColour(v any) string {
	c, ok := rgba(v)
	if !ok || c[3] == 0 {
		return ""
	}
	return fmt.Sprintf("#%02x%02x%02x", int(c[0]), int(c[1]), int(c[2]))
}

func whole(v any, lo, hi int) (int, bool) {
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) || f < float64(lo) || f > float64(hi) {
		return 0, false
	}
	return int(f), true
}

// readCells reads leniently: what is wrong in a grid, part or run is left out.
func (d *Doc) readCells(v any) {
	grids, _ := v.([]any)
	runs := 0
	for _, g := range grids {
		if len(d.cells) >= MaxCellGrids {
			break
		}
		in := object(g)
		cols, ok1 := whole(in["cols"], 1, MaxCellSize)
		rows, ok2 := whole(in["rows"], 1, MaxCellSize)
		parts, ok3 := in["parts"].([]any)
		if !ok1 || !ok2 || !ok3 || len(parts) > maxCellParts {
			continue
		}
		out := cellGrid{cols: cols, rows: rows}
		for _, p := range parts {
			in := object(p)
			layer, ok1 := whole(in["layer"], 0, len(d.layers)-1)
			// a place before the grid is one: a repeated part drawn about its origin is moved
			// into it by each row
			x, ok2 := whole(in["x"], -MaxCellSize, cols-1)
			y, ok3 := whole(in["y"], -MaxCellSize, rows-1)
			lines, _ := in["lines"].([]any)
			if !ok1 || !ok2 || !ok3 {
				continue
			}
			part := cellPart{layer: layer, x: x, y: y}
			for i, l := range lines {
				if y+i >= rows || runs >= maxCellRuns {
					break
				}
				list, _ := l.([]any)
				var line []cellRun
				for _, r := range list {
					if runs >= maxCellRuns {
						break
					}
					if run, ok := readRun(r); ok {
						line = append(line, run)
						runs++
					}
				}
				part.lines = append(part.lines, line)
			}
			if len(part.lines) > 0 {
				out.parts = append(out.parts, part)
			}
		}
		sort.SliceStable(out.parts, func(i, j int) bool { return out.parts[i].layer < out.parts[j].layer })
		d.cells = append(d.cells, out)
	}
}

func readRun(v any) (cellRun, bool) {
	if n, ok := whole(v, 1, MaxCellSize); ok {
		return cellRun{skip: n}, true
	}
	l, _ := v.([]any)
	if len(l) < 1 || len(l) > 4 {
		return cellRun{}, false
	}
	s, ok := l[0].(string)
	if !ok {
		return cellRun{}, false
	}
	var out cellRun
	if m := slot.FindStringSubmatch(s); m != nil && m[0] == s {
		out.slot = m[1]
	} else {
		out.text = cellText(s)
	}
	for i, dst := range []*string{&out.fg, &out.bg} {
		if len(l) > i+1 {
			c := str(l[i+1])
			if m := slot.FindStringSubmatch(c); m != nil && m[0] == c {
				*dst = c
			} else {
				*dst = cellColour(c)
			}
		}
	}
	if len(l) > 3 {
		out.width, _ = whole(l[3], 1, MaxCellSize)
	}
	return out, true
}

// cellSizes are the grids a drawing has, as "<cols>x<rows>".
func (d *Doc) cellSizes() []string {
	out := []string{}
	for _, g := range d.cellData() {
		out = append(out, strconv.Itoa(g.cols)+"x"+strconv.Itoa(g.rows))
	}
	return slices.Compact(out)
}

// cellInstance is one part as it is shown now: a repeated one has several.
type cellInstance struct {
	l      *layer
	values map[string]any
	dx, dy float64 // how far it moved from where the grids have it, in drawing units
	// m is the whole change from the grids' placing, when it is more than a movement.
	m *matrix
}

// placing of a part and of those around it with the values pick gives each, in drawing units.
func placedBy(l *layer, pick func(*layer) map[string]any) matrix {
	now, fixed := identity, identity
	for _, x := range l.chain {
		if m := x.transform; m != nil {
			now, fixed = times(now, matrix(m)), times(fixed, matrix(m))
		}
		v := pick(x)
		now = times(now, matrix{1, 0, 0, 1, number(v["x"], 0), number(v["y"], 0)})
		turn, k := number(v["rotate"], 0), number(v["scale"], 1)
		sx, sy := k*number(v["scaleX"], 1), k*number(v["scaleY"], 1)
		kx, ky := number(v["skewX"], 0), number(v["skewY"], 0)
		if turn == 0 && sx == 1 && sy == 1 && kx == 0 && ky == 0 {
			continue
		}
		o := x.origin
		if o == nil {
			back := inverse(fixed)
			cx, cy := x.box[0]+x.box[2]/2, x.box[1]+x.box[3]/2
			o = []float64{back[0]*cx + back[2]*cy + back[4], back[1]*cx + back[3]*cy + back[5]}
		}
		now = times(now, matrix{1, 0, 0, 1, o[0], o[1]})
		sin, cos := math.Sincos(turn * math.Pi / 180)
		now = times(now, matrix{cos, sin, -sin, cos, 0, 0})
		now = times(now, matrix{1, 0, math.Tan(kx * math.Pi / 180), 1, 0, 0})
		now = times(now, matrix{1, math.Tan(ky * math.Pi / 180), 0, 1, 0, 0})
		now = times(now, matrix{sx, 0, 0, sy, 0, 0})
		now = times(now, matrix{1, 0, 0, 1, -o[0], -o[1]})
	}
	return times(now, inverse(fixed))
}

// instance is how a part that shows is drawn in characters.
func instance(l *layer, s *scene) (in cellInstance, shown bool) {
	for _, x := range l.chain {
		v, _ := s.values(x, true)
		if number(v["opacity"], 1) <= 0 {
			return in, false
		}
	}
	values, _ := s.values(l, true)
	now := placedBy(l, func(x *layer) map[string]any { v, _ := s.values(x, true); return v })
	was := placedBy(l, func(x *layer) map[string]any { return x.slots })
	d := times(now, inverse(was))
	// a changed width or height, from the part's left and top: bars and meters
	w, h := 1.0, 1.0
	if a := number(l.slots["width"], 0); a > 0 {
		w = math.Max(0, number(values["width"], a)) / a
	}
	if a := number(l.slots["height"], 0); a > 0 {
		h = math.Max(0, number(values["height"], a)) / a
	}
	if w != 1 || h != 1 {
		bx, by := l.box[0], l.box[1]
		d = times(d, matrix{w, 0, 0, h, bx * (1 - w), by * (1 - h)})
	}
	cx, cy := l.box[0]+l.box[2]/2, l.box[1]+l.box[3]/2
	in = cellInstance{l: l, values: values, dx: d[0]*cx + d[2]*cy + d[4] - cx, dy: d[1]*cx + d[3]*cy + d[5] - cy}
	if math.Abs(d[0]-1) > 1e-6 || math.Abs(d[3]-1) > 1e-6 || math.Abs(d[1]) > 1e-6 || math.Abs(d[2]) > 1e-6 {
		in.m = &d
	}
	return in, true
}

var textAnchor = regexp.MustCompile(`text-anchor\s*=\s*["'](middle|end)["']`)

// grids resolves every size for the parts shown. A size that would be too large is left out.
func (d *Doc) grids(shown []cellInstance) []CellGrid {
	var out []CellGrid
	runs, size := 0, 0
	for _, g := range d.cellData() {
		parts := map[int][]cellPart{}
		for _, p := range g.parts {
			parts[p.layer] = append(parts[p.layer], p)
		}
		grid := CellGrid{Cols: g.cols, Rows: g.rows, Parts: []CellPart{}}
		fits := true
		for _, in := range shown {
			if len(parts[in.l.index-1]) == 0 {
				if part, ok := d.speck(in, g); ok && runs < maxCellRuns {
					runs++
					grid.Parts = append(grid.Parts, part)
				}
				continue
			}
			for _, p := range parts[in.l.index-1] {
				dx := int(math.Round(in.dx * float64(g.cols) / d.viewBox[2]))
				dy := int(math.Round(in.dy * float64(g.rows) / d.viewBox[3]))
				// beyond the grid is off it, however far
				dx, dy = max(-2*MaxCellSize, min(dx, 2*MaxCellSize)), max(-2*MaxCellSize, min(dy, 2*MaxCellSize))
				if in.m != nil {
					dx, dy = 0, 0
				}
				part := CellPart{X: p.x + dx, Y: p.y + dy, Lines: make([][]any, 0, len(p.lines)), Layer: p.layer}
				if in.m != nil {
					part.Matrix = in.m[:]
				}
				if m := textAnchor.FindStringSubmatch(in.l.svg); m != nil {
					part.Align = m[1]
				}
				for _, line := range p.lines {
					res := make([]any, 0, len(line))
					for _, r := range line {
						if runs++; runs > maxCellRuns || size > maxCellText {
							fits = false
							break
						}
						if r.skip > 0 {
							res = append(res, r.skip)
							continue
						}
						s := r.text
						if r.slot != "" {
							s = cellText(text(in.values[r.slot]))
						}
						size += len(s)
						res = append(res, []any{s, in.colour(r.fg), in.colour(r.bg), r.width})
					}
					if !fits {
						break
					}
					part.Lines = append(part.Lines, res)
				}
				if !fits {
					break
				}
				grid.Parts = append(grid.Parts, part)
			}
			if !fits {
				break
			}
		}
		if fits {
			out = append(out, grid)
		}
	}
	return out
}

func (in cellInstance) colour(c string) string {
	if strings.HasPrefix(c, "{{") {
		return cellColour(in.values[c[2:len(c)-2]])
	}
	return c
}

var circleRadius = regexp.MustCompile(`<circle\b[^>]*?\sr="([0-9.]+)"`)

// Round reports whether the drawing is built around a large circle (a scope, a dial): a client
// fitting character art to a room then keeps its proportions.
func (d *Doc) Round() bool {
	least := 0.3 * math.Min(d.viewBox[2], d.viewBox[3])
	for _, l := range d.layers {
		for _, m := range circleRadius.FindAllStringSubmatch(l.svg, 8) {
			if r, err := strconv.ParseFloat(m[1], 64); err == nil && r >= least {
				return true
			}
		}
	}
	return false
}

var (
	shape       = regexp.MustCompile(`<(?:circle|ellipse|rect|polygon|path)\b`)
	literalFill = regexp.MustCompile(`\sfill="(#[0-9a-fA-F]{3,8})"`)
)

// speck stands in for a row of data that the grid has no characters for, being smaller than they
// show: a blip or a body on a chart is then still there, as a dot of its colour.
func (d *Doc) speck(in cellInstance, g cellGrid) (CellPart, bool) {
	l := in.l
	if l.template == nil || !shape.MatchString(l.svg) {
		return CellPart{}, false
	}
	sx, sy := float64(g.cols)/d.viewBox[2], float64(g.rows)/d.viewBox[3]
	if l.box[2]*sx > 2.5 || l.box[3]*sy > 1.5 || l.box[2] <= 0 {
		return CellPart{}, false
	}
	colour := cellColour(in.values["fill"])
	if m := literalFill.FindStringSubmatch(l.svg); colour == "" && m != nil {
		colour = cellColour(m[1])
	}
	if colour == "" {
		return CellPart{}, false
	}
	x := (l.box[0] + l.box[2]/2 + in.dx - d.viewBox[0]) * sx
	y := (l.box[1] + l.box[3]/2 + in.dy - d.viewBox[1]) * sy
	if !(x >= 0 && y >= 0 && x < float64(g.cols) && y < float64(g.rows)) {
		return CellPart{}, false
	}
	return CellPart{X: int(x), Y: int(y), Layer: l.index - 1, Lines: [][]any{{[]any{"⠶", colour, "", 0}}}}, true
}
