// SPDX-License-Identifier: GPL-3.0-or-later

package tui

// mapview.go: the mapview widget in character cells. The same scene the graphical clients draw
// (rooms, links, markers, highlight, view) as
//
//	nodes  room boxes joined by their links
//	plain  terrain-coloured cells, a wall wherever there is no exit
//	tiles  textured ground in half blocks (256 colours and more)
//
// rpg is drawn as tiles. MapviewSupport says what a display gets for a mode.

import (
	"math"
	"strings"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui"
)

// MapTier is what of a display decides how a mapview is drawn.
type MapTier struct {
	Depth  int  // display.DepthMono, Depth16, Depth256 or Depth24
	UTF8   bool // false: ASCII only
	Box    bool // only the VT100 line-drawing set besides ASCII: no blocks, arrows or symbols
	Reader bool // a screen reader: nothing is drawn in cells
	None   bool // headless: there is no screen
}

// MapTierFor is the tier of a head's capability record.
func MapTierFor(c display.Caps) MapTier {
	t := MapTier{Depth: c.Depth, UTF8: c.UTF8, Reader: c.Reader, None: c.Frontend == display.Headless}
	if c.Frontend == display.GUI {
		t.Depth, t.UTF8 = display.Depth24, true
		return t
	}
	term := strings.ToLower(c.Term.Name)
	vt := strings.HasPrefix(term, "vt1") || strings.HasPrefix(term, "vt2")
	t.Box = c.UTF8 && !c.Glyphs.Blocks && (vt || c.Depth < display.Depth16 || c.Glyphs.Box)
	return t
}

// MapviewSupport is what a display gets for one view mode of a mapview.
type MapviewSupport struct {
	Mode  string // the mode asked for
	Draws bool   // a map is drawn; false: only the widget's alt text can be shown
	As    string // the mode it is drawn in: "nodes", "plain" or "tiles"; "" when Draws is false
	Why   string // why it is not drawn, or not in the mode asked for; "" when it is
}

// MapviewModes are the view modes of a mapview, in switcher order.
var MapviewModes = []string{"nodes", "plain", "tiles", "rpg"}

// MapviewCapability reports what the cell renderer draws for mode ("" is nodes) on a display of
// tier t. It is the one place that decides: the painter draws what it says.
func MapviewCapability(t MapTier, mode string) MapviewSupport {
	if mode == "" {
		mode = "nodes"
	}
	s := MapviewSupport{Mode: mode, Draws: true, As: mode}
	switch {
	case t.None:
		return MapviewSupport{Mode: mode, Why: "this display has no screen"}
	case t.Reader:
		return MapviewSupport{Mode: mode, Why: "a screen reader is active; the map is described in words"}
	}
	switch mode {
	case "nodes", "plain":
		return s
	case "rpg":
		s.As, s.Why = "tiles", "the graphical world needs a graphical client"
	case "tiles":
	default:
		s.As, s.Why = "nodes", "unknown view mode"
		return s
	}
	switch {
	case !t.UTF8 || t.Box:
		s.As, s.Why = "plain", "tiles need block characters"
	case t.Depth < display.Depth256:
		s.As, s.Why = "plain", "tiles need 256 colours"
	}
	return s
}

// mapGlyphs is the character set of a tier.
type mapGlyphs struct {
	h, v                   rune
	tl, tr, bl, br         rune
	curH, curV             rune
	curTL, curTR, curBL    rune
	curBR                  rune
	hiH, hiV               rune
	hiTL, hiTR, hiBL, hiBR rune
	diagDown, diagUp       rune
	cross                  rune
	closed, locked         rune
	up, down, both         rune
	party, player          rune
	hostile, shop          rune
	stubH, stubV           rune
	sep                    string
	texture                map[string]rune
}

var mapUnicode = &mapGlyphs{
	h: '─', v: '│', tl: '╭', tr: '╮', bl: '╰', br: '╯',
	curH: '━', curV: '┃', curTL: '┏', curTR: '┓', curBL: '┗', curBR: '┛',
	hiH: '═', hiV: '║', hiTL: '╔', hiTR: '╗', hiBL: '╚', hiBR: '╝',
	diagDown: '╲', diagUp: '╱', cross: '╳',
	closed: '▯', locked: '▮',
	up: '▲', down: '▼', both: '↕',
	party: '♦', player: '●', hostile: '!', shop: '$',
	stubH: '╌', stubV: '╎', sep: " · ",
	texture: map[string]rune{"street": '·', "grass": '"', "forest": '♣', "water": '~', "deep": '≈', "hills": '∩', "rock": '^',
		"sand": '.', "snow": '∗', "swamp": ';', "ruins": '%', "cave": ':', "sewer": '=', "catacomb": ':', "lava": '≈', "sky": '˙'},
}

var mapASCII = &mapGlyphs{
	h: '-', v: '|', tl: '+', tr: '+', bl: '+', br: '+',
	curH: '=', curV: '|', curTL: '#', curTR: '#', curBL: '#', curBR: '#',
	hiH: '~', hiV: ':', hiTL: '+', hiTR: '+', hiBL: '+', hiBR: '+',
	diagDown: '\\', diagUp: '/', cross: 'X',
	closed: 'D', locked: '#',
	up: '^', down: 'v', both: '%',
	party: '&', player: 'o', hostile: '!', shop: '$',
	stubH: '.', stubV: '.', sep: " - ",
	texture: map[string]rune{"street": '.', "grass": '"', "forest": 'T', "water": '~', "deep": '~', "hills": 'n', "rock": '^',
		"sand": ',', "snow": '*', "swamp": ';', "ruins": '%', "cave": ':', "sewer": '=', "catacomb": ':', "lava": '~', "sky": '\''},
}

// mapVT100 is ASCII with the DEC special graphics lines.
var mapVT100 = func() *mapGlyphs {
	g := *mapASCII
	g.h, g.v, g.tl, g.tr, g.bl, g.br = '─', '│', '┌', '┐', '└', '┘'
	g.sep = " · "
	return &g
}()

var mapMaterial = map[string]display.RGB{
	"floor": {R: 0x8a, G: 0x7a, B: 0x64}, "street": {R: 0x7c, G: 0x80, B: 0x88}, "ruins": {R: 0x8d, G: 0x83, B: 0x78},
	"grass": {R: 0x4f, G: 0x8a, B: 0x3d}, "hills": {R: 0x8a, G: 0x8f, B: 0x46}, "forest": {R: 0x24, G: 0x5c, B: 0x2e},
	"swamp": {R: 0x56, G: 0x66, B: 0x3a}, "water": {R: 0x2f, G: 0x74, B: 0xb5}, "deep": {R: 0x1c, G: 0x3f, B: 0x80},
	"sand": {R: 0xc2, G: 0xa9, B: 0x6b}, "snow": {R: 0xc9, G: 0xd3, B: 0xdc}, "rock": {R: 0x6e, G: 0x66, B: 0x60},
	"cave": {R: 0x53, G: 0x48, B: 0x45}, "sewer": {R: 0x5d, G: 0x6b, B: 0x55}, "catacomb": {R: 0x6b, G: 0x5d, B: 0x70},
	"lava": {R: 0xc2, G: 0x4a, B: 0x1c}, "sky": {R: 0x7f, G: 0xb2, B: 0xde},
}

// mapMaterial16 are the grounds on a 16-colour terminal, chosen from the ANSI colours so the
// quantizer does not turn them black.
var mapMaterial16 = func() map[string]display.RGB {
	green, yellow, blue := display.RGB{G: 0xcd}, display.RGB{R: 0xcd, G: 0xcd}, display.RGB{B: 0xee}
	cyan, red, magenta := display.RGB{G: 0xcd, B: 0xcd}, display.RGB{R: 0xcd}, display.RGB{R: 0xcd, B: 0xcd}
	return map[string]display.RGB{"grass": green, "forest": green, "swamp": green, "hills": yellow, "sand": yellow,
		"water": blue, "deep": blue, "sky": cyan, "snow": cyan, "lava": red, "catacomb": magenta}
}()

var (
	mapAmber = display.RGB{R: 0xe0, G: 0xa5, B: 0x30}
	mapRed   = display.RGB{R: 0xe0, G: 0x48, B: 0x38}
	mapBlue  = display.RGB{R: 0x4a, G: 0xa3, B: 0xdf}
	mapGreen = display.RGB{R: 0x58, G: 0xc0, B: 0x6a}
	mapLink  = display.RGB{R: 0x5d, G: 0x82, B: 0x96}
	mapWall  = display.RGB{R: 0xb8, G: 0xb0, B: 0xa0}
)

type mapRoom struct {
	id, name, area, material, label string
	x, y                            int
	exits                           map[string]ui.Value
	doors                           map[string]ui.Value
	sides                           int
	hasSides                        bool
	unseen, hot                     bool
	fill                            display.RGB
	ownFill                         bool
	marks                           [4]bool // hostile, party, player, shop
	figures                         []string
}

const (
	markHostile = iota
	markParty
	markPlayer
	markShop
)

var mapDirs = map[string][2]int{"n": {0, -1}, "e": {1, 0}, "s": {0, 1}, "w": {-1, 0},
	"ne": {1, -1}, "se": {1, 1}, "sw": {-1, 1}, "nw": {-1, -1}}

var mapCardinal = [4]string{"n", "e", "s", "w"}

// door is what is in the way through r's exit dir: 0 a wall (no exit), 1 open, 2 closed, 3 locked.
func (r *mapRoom) door(dir string) int {
	d := 0
	for i, c := range mapCardinal {
		if c == dir && r.hasSides {
			return r.sides >> (2 * i) & 3
		}
	}
	if _, ok := r.exits[dir]; ok {
		d = 1
	}
	switch r.doors[dir] {
	case "open":
		d = 1
	case "closed":
		d = 2
	case "locked":
		d = 3
	}
	return d
}

type mapDraw struct {
	c      *composer
	g      *mapGlyphs
	t      MapTier
	area   Rect // the cells the map itself may use
	rooms  map[[2]int]*mapRoom
	byID   map[string]*mapRoom
	links  []ui.Value
	here   *mapRoom
	cx, cy int // the room coordinate at the middle
	zoom   float64
	world  bool // rpg asked for: indoor rooms get roofs and fronts
}

func (d *mapDraw) colour() bool { return d.t.Depth > display.DepthMono }

func (d *mapDraw) fg(c display.RGB) Style {
	if !d.colour() {
		return Style{}
	}
	return d.c.p.withBG(Style{FG: c, HasFG: true})
}

func (d *mapDraw) accent() display.RGB {
	if c, ok := d.c.p.roles["accent"]; ok {
		return c
	}
	return display.RGB{R: 0xff, G: 0xcc, B: 0x33}
}

func (d *mapDraw) ground(r *mapRoom) display.RGB {
	if d.t.Depth < display.Depth256 {
		if c, ok := mapMaterial16[r.material]; ok {
			return c
		}
		return display.RGB{R: 0xe5, G: 0xe5, B: 0xe5}
	}
	if r.ownFill {
		return r.fill
	}
	if c, ok := mapMaterial[r.material]; ok {
		return c
	}
	if r.fill != (display.RGB{}) {
		return r.fill
	}
	return mapMaterial["floor"]
}

// badge is the one character that says what is in r, beside its exits up and down.
func (d *mapDraw) badge(r *mapRoom) (rune, Style, bool) {
	g := d.g
	for i, m := range [4]struct {
		r rune
		c display.RGB
	}{{g.hostile, mapRed}, {g.party, mapBlue}, {g.player, mapAmber}, {g.shop, mapGreen}} {
		if r.marks[i] {
			st := d.fg(m.c)
			st.Attr |= Bold
			return m.r, st, true
		}
	}
	return 0, Style{}, false
}

func (d *mapDraw) stairs(r *mapRoom) (rune, bool) {
	_, u := r.exits["u"]
	_, dn := r.exits["d"]
	switch {
	case u && dn:
		return d.g.both, true
	case u:
		return d.g.up, true
	case dn:
		return d.g.down, true
	}
	return 0, false
}

// labelRune is a room's own one-character symbol, when this tier can show it.
func (d *mapDraw) labelRune(r *mapRoom) (rune, bool) {
	rs := []rune(r.label)
	if len(rs) != 1 || RuneWidth(rs[0]) != 1 || strings.ContainsRune("▲▼↕", rs[0]) {
		return 0, false
	}
	if (!d.t.UTF8 || d.t.Box) && rs[0] > 0x7e {
		return 0, false
	}
	return rs[0], true
}

func (c *composer) mapTier() MapTier {
	if c.mapT != nil {
		return *c.mapT
	}
	if c.noArt {
		return MapTier{Depth: display.Depth16, UTF8: true}
	}
	return MapTier{Depth: display.Depth24, UTF8: true}
}

func valMap(v ui.Value) map[string]ui.Value {
	m, _ := v.(map[string]ui.Value)
	return m
}

// paintMap draws n in r. It reports false when no map can be drawn: the caller shows the alt text.
func (c *composer) paintMap(n *ui.Node, r Rect) bool {
	view := valMap(n.Props["view"])
	mode, _ := view["mode"].(string)
	if mode == "" {
		mode, _ = n.Props["mode"].(string)
	}
	t := c.mapTier()
	sup := MapviewCapability(t, mode)
	list, _ := n.Props["rooms"].([]ui.Value)
	if !sup.Draws || len(list) == 0 || r.W < 5 || r.H < 3 {
		return false
	}
	d := &mapDraw{c: c, t: t, g: mapUnicode, area: r, zoom: 1, world: mode == "rpg",
		rooms: map[[2]int]*mapRoom{}, byID: map[string]*mapRoom{}}
	switch {
	case !t.UTF8:
		d.g = mapASCII
	case t.Box:
		d.g = mapVT100
	}
	if z, ok := num(view["zoom"]); ok && z > 0 {
		d.zoom = z
	}

	// the current room: where the "you" marker is
	markers, _ := n.Props["markers"].([]ui.Value)
	hereID := ""
	for _, mv := range markers {
		if m := valMap(mv); m["id"] == "you" || m["symbol"] == "marker.you" || m["kind"] == "you" {
			hereID, _ = m["room"].(string)
		}
	}
	floor, haveFloor := num(view["z"])
	var here map[string]ui.Value
	for _, rv := range list {
		if m := valMap(rv); hereID != "" && m["id"] == hereID {
			here = m
			break
		}
	}
	if !haveFloor {
		if here != nil {
			floor, _ = num(here["z"])
		} else {
			floor, _ = num(valMap(list[0])["z"])
		}
	}
	z := int(math.Round(floor))
	for _, rv := range list {
		m := valMap(rv)
		if rz, _ := num(m["z"]); int(math.Round(rz)) != z {
			continue
		}
		x, _ := num(m["x"])
		y, _ := num(m["y"])
		rm := &mapRoom{x: int(math.Round(x)), y: int(math.Round(y)), exits: valMap(m["exits"]), doors: valMap(m["doors"])}
		rm.id, _ = m["id"].(string)
		rm.name, _ = m["name"].(string)
		rm.area, _ = m["area"].(string)
		rm.label, _ = m["label"].(string)
		rm.material, _ = m["material"].(string)
		if rm.material == "" {
			rm.material, _ = m["terrain"].(string)
		}
		if s, ok := num(m["sides"]); ok {
			rm.sides, rm.hasSides = int(s), true
		}
		if s, ok := valMap(m["slots"])["fill"].(string); ok {
			rm.fill, _ = hexRGB(s)
			_, known := mapMaterial[rm.material]
			rm.ownFill = !known
		}
		states, _ := m["states"].([]ui.Value)
		for _, s := range states {
			switch s {
			case "unseen":
				rm.unseen = true
			case "shop":
				rm.marks[markShop] = true
			case "hostile":
				rm.marks[markHostile] = true
			}
		}
		d.rooms[[2]int{rm.x, rm.y}] = rm
		d.byID[rm.id] = rm
	}
	d.here = d.byID[hereID]
	for _, mv := range markers {
		m := valMap(mv)
		id, _ := m["room"].(string)
		rm := d.byID[id]
		if rm == nil {
			continue
		}
		kind := strings.ToLower(ui.Format(m["kind"]) + " " + ui.Format(m["symbol"]) + " " + ui.Format(m["id"]))
		fig := "npc"
		switch {
		case m["id"] == "you":
			fig = "you"
		case containsAny(kind, "hostile", "enemy", "mob"):
			fig = "hostile"
		case containsAny(kind, "party", "group"):
			fig = "party"
		}
		if fig == "you" {
			rm.figures = append([]string{fig}, rm.figures...)
		} else {
			rm.figures = append(rm.figures, fig)
		}
		switch {
		case m["id"] == "you":
		case containsAny(kind, "hostile", "enemy", "mob"):
			rm.marks[markHostile] = true
		case containsAny(kind, "party", "group"):
			rm.marks[markParty] = true
		case containsAny(kind, "shop", "merchant"):
			rm.marks[markShop] = true
		default:
			rm.marks[markPlayer] = true
		}
	}
	ids, _ := valMap(n.Props["highlight"])["ids"].([]ui.Value)
	for _, id := range ids {
		s, _ := id.(string)
		if rm := d.byID[s]; rm != nil {
			rm.hot = true
		}
	}
	d.links, _ = n.Props["links"].([]ui.Value)

	// the camera: on the current room while the view follows it, else where the view is
	vx, okx := num(view["x"])
	vy, oky := num(view["y"])
	follow := view["follow"] != nil && view["follow"] != false
	switch {
	case d.here != nil && (follow || !okx || !oky):
		d.cx, d.cy = d.here.x, d.here.y
	case okx && oky:
		d.cx, d.cy = int(math.Round(vx)), int(math.Round(vy))
	default:
		first := true
		var x0, x1, y0, y1 int
		for _, rm := range d.rooms {
			if first {
				x0, x1, y0, y1, first = rm.x, rm.x, rm.y, rm.y, false
			}
			x0, x1, y0, y1 = min(x0, rm.x), max(x1, rm.x), min(y0, rm.y), max(y1, rm.y)
		}
		d.cx, d.cy = (x0+x1)/2, (y0+y1)/2
	}

	if r.H >= 7 && r.W >= 20 {
		d.header(n, z)
		d.area.Y++
		d.area.H--
	}
	old := c.b.Clip(d.area.intersect(c.b.clip))
	defer c.b.Clip(old)
	switch sup.As {
	case "plain":
		d.plain()
	case "tiles":
		d.tiles()
	default:
		d.nodes()
	}
	return true
}

func containsAny(s string, words ...string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func (d *mapDraw) plainText(s string) string {
	if d.t.UTF8 {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r > 0x7e {
			return '?'
		}
		return r
	}, s)
}

// header is the line over the map: room name and area on the left, the floor on the right.
func (d *mapDraw) header(n *ui.Node, z int) {
	r, b := d.area, d.c.b
	chrome := valMap(n.Props["chrome"])
	name, _ := chrome["title"].(string)
	area, _ := chrome["area"].(string)
	if d.here != nil {
		if name == "" {
			name = d.here.name
		}
		if area == "" {
			area = d.here.area
		}
	}
	if name == "" {
		name = "Map"
	}
	right := "Floor " + ui.Format(float64(z))
	room := r.W - TextWidth(right) - 1
	st := d.fg(d.accent())
	st.Attr |= Bold
	name = d.plainText(name)
	used := b.Text(r.X, r.Y, room, name, st)
	if area != "" {
		rest := d.g.sep + d.plainText(area)
		if used+TextWidth(rest) <= room {
			b.Text(r.X+used, r.Y, room-used, rest, d.c.p.fg("secondary"))
		}
	}
	b.Text(r.X+r.W-TextWidth(right), r.Y, TextWidth(right), right, d.c.p.fg("secondary"))
}

// each calls f for every room whose cell block, pw x ph around its middle, touches the area, with
// the screen position of the block's top left.
func (d *mapDraw) each(pw, ph, w, h int, f func(rm *mapRoom, sx, sy int)) {
	ox := d.area.X + (d.area.W-w)/2
	oy := d.area.Y + (d.area.H-h)/2
	nx, ny := d.area.W/pw/2+2, d.area.H/ph/2+2
	for y := d.cy - ny; y <= d.cy+ny; y++ {
		for x := d.cx - nx; x <= d.cx+nx; x++ {
			if rm := d.rooms[[2]int{x, y}]; rm != nil {
				f(rm, ox+(x-d.cx)*pw, oy+(y-d.cy)*ph)
			}
		}
	}
}

// nodes draws room boxes joined by links: 5x3 boxes where there is room for them, else [@].
func (d *mapDraw) nodes() {
	// room boxes wherever a few of them fit; [@] only in a small widget or zoomed out
	big := d.area.W >= 24 && d.area.H >= 9 && d.zoom >= 0.75
	w, h, pw, ph := 3, 1, 5, 2
	if big {
		w, h, pw, ph = 5, 3, 8, 4
	}
	g, b := d.g, d.c.b
	ox := d.area.X + (d.area.W-w)/2 - d.cx*pw
	oy := d.area.Y + (d.area.H-h)/2 - d.cy*ph
	type pos = [2]int
	drawn := map[pos]rune{}
	link := func(a *mapRoom, dx, dy, door int) {
		st := d.fg(mapLink)
		sx, sy := ox+a.x*pw, oy+a.y*ph
		mark := rune(0)
		switch door {
		case 2:
			mark, st = g.closed, d.fg(mapAmber)
		case 3:
			mark, st = g.locked, d.fg(mapRed)
		}
		if door > 1 {
			st.Attr |= Bold
		}
		switch {
		case dy == 0:
			x0 := sx + w
			if dx < 0 {
				x0 = sx - (pw - w)
			}
			for i := range pw - w {
				ch := g.h
				if mark != 0 && i == (pw-w)/2 {
					ch = mark
				}
				b.Set(x0+i, sy+h/2, ch, st)
			}
		case dx == 0:
			y := sy + h
			if dy < 0 {
				y = sy - 1
			}
			ch := g.v
			if mark != 0 {
				ch = mark
			}
			b.Set(sx+w/2, y, ch, st)
		default:
			ch := g.diagDown
			if dx != dy {
				ch = g.diagUp
			}
			x, y := sx+w+(pw-w)/2, sy+h
			if dx < 0 {
				x = sx - 1 - (pw-w)/2
			}
			if dy < 0 {
				y = sy - 1
			}
			if prev, ok := drawn[pos{x, y}]; ok && prev != ch {
				ch = g.cross
			}
			if mark != 0 {
				ch = mark
			}
			drawn[pos{x, y}] = ch
			b.Set(x, y, ch, st)
		}
	}
	for _, lv := range d.links {
		m := valMap(lv)
		from, _ := m["from"].(string)
		to, _ := m["to"].(string)
		a, z := d.byID[from], d.byID[to]
		if a == nil || z == nil {
			continue
		}
		dx, dy := z.x-a.x, z.y-a.y
		if dx < -1 || dx > 1 || dy < -1 || dy > 1 || dx == 0 && dy == 0 {
			continue
		}
		door := 1
		switch valMap(m["slots"])["door"] {
		case "closed":
			door = 2
		case "locked":
			door = 3
		}
		for dir, o := range mapDirs {
			if o == [2]int{dx, dy} {
				door = max(door, a.door(dir))
			}
			if o == [2]int{-dx, -dy} {
				door = max(door, z.door(dir))
			}
		}
		link(a, dx, dy, door)
	}
	d.each(pw, ph, w, h, func(rm *mapRoom, sx, sy int) {
		// exits that lead to no mapped room: a stub
		for i, dir := range mapCardinal {
			to, ok := rm.exits[dir]
			if !ok || to != "" {
				continue
			}
			st := d.fg(mapLink)
			st.Attr |= Dim
			switch i {
			case 0:
				b.Set(sx+w/2, sy-1, g.stubV, st)
			case 1:
				b.Set(sx+w, sy+h/2, g.stubH, st)
			case 2:
				b.Set(sx+w/2, sy+h, g.stubV, st)
			case 3:
				b.Set(sx-1, sy+h/2, g.stubH, st)
			}
		}
		cur := rm == d.here
		st := d.fg(d.ground(rm))
		if d.t.Depth == display.Depth16 {
			st = d.fg(display.RGB{R: 0xe5, G: 0xe5, B: 0xe5})
		}
		hz, vt, tl, tr, bl, br := g.h, g.v, g.tl, g.tr, g.bl, g.br
		switch {
		case cur:
			hz, vt, tl, tr, bl, br = g.curH, g.curV, g.curTL, g.curTR, g.curBL, g.curBR
			st = d.fg(d.accent())
			st.Attr |= Bold
		case rm.hot:
			hz, vt, tl, tr, bl, br = g.hiH, g.hiV, g.hiTL, g.hiTR, g.hiBL, g.hiBR
			st = d.fg(d.accent())
		case rm.unseen:
			st.Attr |= Dim
		}
		mid, midSt, have := d.badge(rm)
		if cur {
			midSt = d.fg(d.accent())
			midSt.Attr |= Bold
		}
		stair, hasStair := d.stairs(rm)
		stSt := d.fg(display.RGB{R: 0xe5, G: 0xe5, B: 0xe5})
		label, hasLabel := d.labelRune(rm)
		if !big {
			l, rr := '[', ']'
			switch {
			case cur && d.t.UTF8 && !d.t.Box:
				l, rr = '┫', '┣'
			case cur:
				l, rr = '<', '>'
			case rm.hot && d.t.UTF8 && !d.t.Box:
				l, rr = '╡', '╞'
			case rm.hot:
				l, rr = '{', '}'
			}
			ch, cs := ' ', st
			switch {
			case cur:
				ch, cs = '@', midSt
			case have:
				ch, cs = mid, midSt
			case hasStair:
				ch, cs = stair, stSt
			case hasLabel:
				ch, cs = label, stSt
			}
			b.Set(sx, sy, l, st)
			b.Set(sx+1, sy, ch, cs)
			b.Set(sx+2, sy, rr, st)
			return
		}
		b.Set(sx, sy, tl, st)
		b.Set(sx+4, sy, tr, st)
		b.Set(sx, sy+2, bl, st)
		b.Set(sx+4, sy+2, br, st)
		for i := 1; i < 4; i++ {
			b.Set(sx+i, sy, hz, st)
			b.Set(sx+i, sy+2, hz, st)
		}
		b.Set(sx, sy+1, vt, st)
		b.Set(sx+4, sy+1, vt, st)
		inside := Style{}
		if d.t.Depth >= display.Depth256 {
			c := d.ground(rm)
			inside = Style{BG: display.RGB{R: c.R / 2, G: c.G / 2, B: c.B / 2}, HasBG: true}
			midSt.BG, midSt.HasBG = inside.BG, true
			stSt.BG, stSt.HasBG = inside.BG, true
		}
		b.Text(sx+1, sy+1, 3, "   ", inside)
		switch {
		case cur:
			b.Set(sx+2, sy+1, '@', midSt)
			if have {
				_, bs, _ := d.badge(rm)
				bs.BG, bs.HasBG = inside.BG, inside.HasBG
				b.Set(sx+1, sy+1, mid, bs)
			}
		case have:
			b.Set(sx+2, sy+1, mid, midSt)
		case hasLabel:
			b.Set(sx+2, sy+1, label, stSt)
		}
		if hasStair {
			b.Set(sx+3, sy+1, stair, stSt)
		}
	})
}

// wall is what stands between the cells a and b (either may be nil), dir being the way from a to b.
func wallBetween(a, b *mapRoom, dir, back string) int {
	switch {
	case a == nil && b == nil:
		return -1
	case a == nil:
		if d := b.door(back); d > 1 {
			return d
		}
		if b.door(back) == 1 {
			return -1
		}
		return 0
	case b == nil:
		if d := a.door(dir); d > 1 {
			return d
		}
		if a.door(dir) == 1 {
			return -1
		}
		return 0
	}
	x, y := a.door(dir), b.door(back)
	if x == 0 && y == 0 {
		return 0
	}
	if d := max(x, y); d > 1 {
		return d
	}
	return -1
}

// plain draws the rooms as cells of one lattice: ground inside, walls and doors on the lines.
func (d *mapDraw) plain() {
	w, h := 5, 2
	if d.area.W < 30 || d.area.H < 11 || d.zoom < 0.75 {
		w, h = 3, 1
	}
	pw, ph := w+1, h+1
	g, b := d.g, d.c.b
	ox := d.area.X + (d.area.W-pw-1)/2 - d.cx*pw
	oy := d.area.Y + (d.area.H-ph-1)/2 - d.cy*ph
	nx, ny := d.area.W/pw/2+2, d.area.H/ph/2+2
	at := func(x, y int) *mapRoom { return d.rooms[[2]int{x, y}] }
	wallSt := d.fg(mapWall)
	// hseg: the wall on the north of room x, y; vseg: the wall on its west. -1: nothing there.
	hseg := func(x, y int) int { return wallBetween(at(x, y), at(x, y-1), "n", "s") }
	vseg := func(x, y int) int { return wallBetween(at(x, y), at(x-1, y), "w", "e") }
	groundSt := func(rm *mapRoom) Style {
		if !d.colour() {
			return Style{}
		}
		c := d.ground(rm)
		ink := display.RGB{R: uint8(int(c.R) * 3 / 5), G: uint8(int(c.G) * 3 / 5), B: uint8(int(c.B) * 3 / 5)}
		if int(c.R)*3+int(c.G)*6+int(c.B) < 700 {
			ink = display.RGB{R: uint8(int(c.R)/2 + 128), G: uint8(int(c.G)/2 + 128), B: uint8(int(c.B)/2 + 128)}
		}
		if d.t.Depth < display.Depth256 {
			ink = display.RGB{}
			if c.B > c.R && c.B > c.G || c.R > 0 && c.G == 0 {
				ink = display.RGB{R: 0xff, G: 0xff, B: 0xff}
			}
		}
		return Style{FG: ink, HasFG: true, BG: c, HasBG: true}
	}
	for y := d.cy - ny; y <= d.cy+ny; y++ {
		for x := d.cx - nx; x <= d.cx+nx; x++ {
			sx, sy := ox+x*pw, oy+y*ph
			rm := at(x, y)
			if rm != nil {
				st := groundSt(rm)
				tex, has := g.texture[rm.material]
				for j := range h {
					for i := range w {
						ch := ' '
						if has && (i+2*j+x+y)&1 == 0 && (w == 3 || (i+j)%2 == 0) {
							ch = tex
						}
						ts := st
						if rm.unseen {
							ts.Attr |= Dim
						}
						b.Set(sx+1+i, sy+1+j, ch, ts)
					}
				}
			}
			// north and west lines of the cell
			line := func(kind, lx, ly, n int, horizontal bool, a, o *mapRoom) {
				if kind < 0 {
					if a != nil && o != nil { // open: the ground runs through
						st := groundSt(a)
						for i := range n {
							if horizontal {
								b.Set(lx+i, ly, ' ', st)
							} else {
								b.Set(lx, ly+i, ' ', st)
							}
						}
					}
					return
				}
				for i := range n {
					ch, st := g.v, wallSt
					if horizontal {
						ch = g.h
					}
					if kind > 1 && (horizontal && i == n/2 || !horizontal && i == 0) {
						ch, st = g.closed, d.fg(mapAmber)
						if kind == 3 {
							ch, st = g.locked, d.fg(mapRed)
						}
						st.Attr |= Bold
					}
					if horizontal {
						b.Set(lx+i, ly, ch, st)
					} else {
						b.Set(lx, ly+i, ch, st)
					}
				}
			}
			line(hseg(x, y), sx+1, sy, w, true, rm, at(x, y-1))
			line(vseg(x, y), sx, sy+1, h, false, rm, at(x-1, y))
			// the corner at the cell's north west
			mask := 0
			if vseg(x, y-1) >= 0 {
				mask |= 1 // up
			}
			if hseg(x, y) >= 0 {
				mask |= 2 // right
			}
			if vseg(x, y) >= 0 {
				mask |= 4 // down
			}
			if hseg(x-1, y) >= 0 {
				mask |= 8 // left
			}
			switch {
			case mask != 0:
				b.Set(sx, sy, d.junction(mask), wallSt)
			default:
				if rm != nil && at(x-1, y) != nil && at(x, y-1) != nil && at(x-1, y-1) != nil {
					b.Set(sx, sy, ' ', groundSt(rm))
				}
			}
		}
	}
	d.each(pw, ph, pw+1, ph+1, func(rm *mapRoom, sx, sy int) {
		mx, my := sx+1+w/2, sy+1+(h-1)/2
		base := groundSt(rm)
		over := func(x int, ch rune, st Style) {
			if d.colour() {
				st.BG, st.HasBG = display.RGB{R: 0x10, G: 0x10, B: 0x10}, true
			}
			b.Set(x, my, ch, st)
		}
		stair, hasStair := d.stairs(rm)
		badge, bst, have := d.badge(rm)
		label, hasLabel := d.labelRune(rm)
		switch {
		case rm == d.here:
			st := d.fg(d.accent())
			st.Attr |= Bold
			if !d.colour() {
				st.Attr |= Reverse
			}
			over(mx, '@', st)
			if have && w > 3 {
				over(mx-1, badge, bst)
			}
		case have:
			over(mx, badge, bst)
		case rm.hot:
			st := d.fg(d.accent())
			over(mx, '*', st)
		case hasLabel:
			base.Attr |= Bold
			b.Set(mx, my, label, base)
		}
		if hasStair {
			sxx := mx + 1
			if w == 3 && rm != d.here && !have {
				sxx = mx
			}
			if w > 3 || sxx == mx {
				over(sxx, stair, d.fg(display.RGB{R: 0xff, G: 0xff, B: 0xff}))
			}
		}
	})
}

// junction is the line character joining the walls of mask (1 up, 2 right, 4 down, 8 left).
func (d *mapDraw) junction(mask int) rune {
	if !d.t.UTF8 {
		switch mask {
		case 1, 4, 5:
			return '|'
		case 2, 8, 10:
			return '-'
		}
		return '+'
	}
	return []rune(" │─└││┌├─┘─┴┐┤┬┼")[mask]
}

// tiles draws the map as the graphical clients do, brought down to half blocks: the world
// tileset's ground, stone walls on the sides with no exit, doors, the markers' figures, and in
// the world view roofs over the rooms indoors. A room is as many cells as the widget has room for.
func (d *mapDraw) tiles() {
	// the largest rooms of which three still fit each way
	w, h := 4, 2
	if d.zoom >= 0.75 {
		for _, s := range [][2]int{{20, 10}, {16, 8}, {12, 6}, {8, 4}} {
			if s[0]*3 <= d.area.W && s[1]*5 <= d.area.H*2 {
				w, h = s[0], s[1]
				break
			}
		}
	}
	b := d.c.b
	ph := h * 2 // pixel rows
	wallPx := 1
	if w >= 16 {
		wallPx = 2
	}
	room := func(rm *mapRoom) *mapPixels {
		px := &mapPixels{w: w, h: ph, p: make([]display.RGB, w*ph)}
		for j := range ph {
			for i := range w {
				c, ok := terrainPixel(rm.material, rm.x*7+rm.y*3, i, j, w, ph)
				if !ok {
					c = d.ground(rm)
				}
				px.set(i, j, c)
			}
		}
		indoor := rm.material == "floor" || rm.material == "wood"
		roofed := d.world && indoor && w >= 8 && len(rm.figures) == 0
		if roofed {
			px.roof(rm.x + 2*rm.y)
		}
		for side, dir := range mapCardinal {
			k := rm.door(dir)
			if k == 1 || roofed && k == 0 {
				continue
			}
			n := w
			if side == 1 || side == 3 {
				n = ph
			}
			for along := range n {
				c := display.RGB{R: 0xaa, G: 0xa8, B: 0xa0}
				if (along/3)%2 == 1 {
					c = display.RGB{R: 0x84, G: 0x84, B: 0x80}
				}
				if k > 1 {
					if along >= n/2-max(1, n/5) && along < n/2+max(1, n/5) {
						c = mapAmber
						if k == 3 {
							c = mapRed
						}
					}
				}
				for t := range wallPx {
					f := scaleRGB(c, 1-0.3*float64(t))
					switch side {
					case 0:
						px.set(along, t, f)
					case 1:
						px.set(w-1-t, along, f)
					case 2:
						px.set(along, ph-1-t, f)
					default:
						px.set(t, along, f)
					}
				}
			}
		}
		if rm.unseen {
			for i, c := range px.p {
				px.p[i] = scaleRGB(c, 0.6)
			}
		}
		if rm == d.here {
			gold := display.RGB{R: 0xff, G: 0xe0, B: 0x7a}
			arm := max(1, w/4)
			for i := range arm {
				for _, c := range [4][2]int{{0, 0}, {w - 1, 0}, {0, ph - 1}, {w - 1, ph - 1}} {
					sx, sy := 1, 1
					if c[0] > 0 {
						sx = -1
					}
					if c[1] > 0 {
						sy = -1
					}
					px.set(c[0]+sx*i, c[1], gold)
					px.set(c[0], c[1]+sy*i, gold)
				}
			}
		} else if rm.hot {
			px.set(w/2, ph/2, d.accent())
			px.set(w/2-1, ph/2, d.accent())
		}
		if w >= 8 {
			figs := rm.figures
			if len(figs) > 3 {
				figs = figs[:3]
			}
			// the player stands in front, in the middle; the others at either side
			xs := [][]int{{w / 2}, {w / 3, w * 3 / 4}, {w / 2, w / 5, w * 4 / 5}}
			for n := len(figs) - 1; n >= 0; n-- {
				px.token(figs[n], xs[len(figs)-1][n], ph-1-wallPx, ph*3/4)
			}
		}
		return px
	}
	d.each(w, h, w, h, func(rm *mapRoom, sx, sy int) {
		px := room(rm)
		for row := range h {
			for i := range w {
				top, bot := px.p[row*2*w+i], px.p[(row*2+1)*w+i]
				if top == bot {
					b.Set(sx+i, sy+row, ' ', Style{BG: top, HasBG: true})
				} else {
					b.Set(sx+i, sy+row, '▀', Style{FG: top, HasFG: true, BG: bot, HasBG: true})
				}
			}
		}
		chip := func(x, y int, ch rune, st Style) {
			st.BG, st.HasBG = display.RGB{R: 0x10, G: 0x10, B: 0x10}, true
			b.Set(x, y, ch, st)
		}
		if w < 8 {
			mx, my := sx+w/2, sy
			badge, bst, have := d.badge(rm)
			switch {
			case rm == d.here:
				st := d.fg(d.accent())
				st.Attr |= Bold
				chip(mx, my, '@', st)
				if have {
					chip(mx-1, my, badge, bst)
				}
			case have:
				chip(mx, my, badge, bst)
			}
		}
		if label, ok := d.labelRune(rm); ok {
			chip(sx+1, sy, label, d.fg(display.RGB{R: 0xff, G: 0xff, B: 0xff}))
		}
		if stair, ok := d.stairs(rm); ok {
			chip(sx+w-2, sy, stair, d.fg(display.RGB{R: 0xff, G: 0xff, B: 0xff}))
		}
	})
}
