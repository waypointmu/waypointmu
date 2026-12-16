// SPDX-License-Identifier: GPL-3.0-or-later

package tui

// mapcells.go: the tiles view in character cells. It is designed for cells rather than scaled down
// from the graphical tileset: every room is a tile of its terrain's colour with a light texture,
// walls are box drawing with openings where the exits are, doors are coloured bars in the
// openings, exits not yet walked lead to ghost rooms, and whoever is in a room stands in it as a
// chip with their initial. The tiles are as large as lets the known map fit the widget.

import (
	"math"
	"sort"
	"strings"

	"github.com/waypointmu/waypointmu/display"
)

// mapGround is a material in cells: its ground colour, the ink of its texture and the texture's
// characters, with how many cells in a hundred carry one.
type mapGround struct {
	bg, ink display.RGB
	chars   []rune
	density int
}

func rgbHex(v uint32) display.RGB {
	return display.RGB{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}
}

var mapGrounds = map[string]mapGround{
	"floor":    {rgbHex(0x4d4038), rgbHex(0x7d6a5a), []rune("·╴·╶·"), 26},
	"wood":     {rgbHex(0x553b27), rgbHex(0x87643f), []rune("─╴╶─"), 30},
	"street":   {rgbHex(0x3d4451), rgbHex(0x748093), []rune("∘·•∘·"), 34},
	"ruins":    {rgbHex(0x4b4740), rgbHex(0x857e6e), []rune("%·∘:"), 28},
	"dirt":     {rgbHex(0x56432b), rgbHex(0x8d7047), []rune("·,.:"), 28},
	"grass":    {rgbHex(0x274a25), rgbHex(0x5f9e45), []rune("\"',`\""), 40},
	"hills":    {rgbHex(0x49501f), rgbHex(0x96a04a), []rune("∩\",∩"), 32},
	"forest":   {rgbHex(0x163820), rgbHex(0x3f8b45), []rune("♣♠♣\"'"), 38},
	"swamp":    {rgbHex(0x333d20), rgbHex(0x7d8f3e), []rune(";~,\""), 32},
	"water":    {rgbHex(0x154a70), rgbHex(0x4fa8d8), []rune("~≈~~"), 36},
	"deep":     {rgbHex(0x0f2a50), rgbHex(0x2f69b0), []rune("≈~≈"), 34},
	"sand":     {rgbHex(0x8b7445), rgbHex(0xc9b075), []rune("·.∙:"), 30},
	"snow":     {rgbHex(0x8798a6), rgbHex(0xe4eef5), []rune("*·∙"), 26},
	"rock":     {rgbHex(0x45454f), rgbHex(0x8c8c9d), []rune("^▴^·"), 28},
	"cave":     {rgbHex(0x2e2839), rgbHex(0x6f6188), []rune(":·∙.◦"), 34},
	"sewer":    {rgbHex(0x2b3a2e), rgbHex(0x6b8c5f), []rune("=~·"), 28},
	"catacomb": {rgbHex(0x3a2f40), rgbHex(0x8b6f95), []rune(":†·∙"), 26},
	"lava":     {rgbHex(0x6e1c0c), rgbHex(0xff8a2a), []rune("≈*~∙"), 38},
	"sky":      {rgbHex(0x3c6185), rgbHex(0xa9d0ee), []rune("˙·∙"), 20},
}

func (d *mapDraw) groundOf(rm *mapRoom) mapGround {
	if rm.ownFill {
		return mapGround{scaleRGB(rm.fill, .55), scaleRGB(rm.fill, 1.15), []rune("·∙"), 24}
	}
	if g, ok := mapGrounds[rm.material]; ok {
		return g
	}
	return mapGrounds["floor"]
}

func mixRGB(a, b display.RGB, t float64) display.RGB {
	k := func(x, y uint8) uint8 { return uint8(float64(x)*(1-t) + float64(y)*t + .5) }
	return display.RGB{R: k(a.R, b.R), G: k(a.G, b.G), B: k(a.B, b.B)}
}

func scaleRGB(c display.RGB, f float64) display.RGB {
	k := func(v uint8) uint8 { return uint8(max(0, min(255, float64(v)*f))) }
	return display.RGB{R: k(c.R), G: k(c.G), B: k(c.B)}
}

func mapHash(a, b, c, e int) uint32 {
	h := uint32(a)*374761393 + uint32(b)*668265263 + uint32(c)*2246822519 + uint32(e)*3266489917
	h = (h ^ h>>13) * 1274126177
	return h ^ h>>16
}

var (
	mapVoid   = rgbHex(0x0a0d14)
	mapStone  = rgbHex(0x9a9a9f)
	mapGold   = rgbHex(0xffd166)
	mapDoor   = rgbHex(0xf0a52c)
	mapLock   = rgbHex(0xf0493a)
	mapGhost  = rgbHex(0x56627a)
	mapPath   = rgbHex(0x8fb6c9)
	mapYou    = rgbHex(0xffc933)
	mapFolkBG = map[string]display.RGB{"you": mapYou, "party": rgbHex(0x2f86d8), "npc": rgbHex(0xc77d1e),
		"hostile": rgbHex(0xd03a30), "shop": rgbHex(0x2f9a55)}
)

// mapSize is one step of the zoom ladder: a room's cells with its walls, and the gap between rooms.
type mapSize struct{ w, h, gx, gy int }

var mapSizes = []mapSize{
	{27, 11, 3, 1}, {23, 9, 3, 1}, {19, 9, 3, 1}, {17, 7, 3, 1}, {15, 7, 3, 1}, {13, 5, 3, 1},
	{11, 5, 3, 1}, {9, 5, 1, 1}, {9, 3, 1, 1}, {7, 3, 1, 1}, {5, 3, 1, 0}, {3, 1, 1, 0},
}

// mapExtent is the rooms of the floor and the places unwalked exits lead to.
type mapExtent struct {
	ghosts         map[[2]int]bool
	x0, y0, x1, y1 int
}

func (d *mapDraw) extent() mapExtent {
	e := mapExtent{ghosts: map[[2]int]bool{}}
	first := true
	add := func(x, y int) {
		if first {
			e.x0, e.x1, e.y0, e.y1, first = x, x, y, y, false
		}
		e.x0, e.x1, e.y0, e.y1 = min(e.x0, x), max(e.x1, x), min(e.y0, y), max(e.y1, y)
	}
	for p, rm := range d.rooms {
		add(p[0], p[1])
		for dir, o := range mapDirs {
			to, ok := rm.exits[dir]
			q := [2]int{p[0] + o[0], p[1] + o[1]}
			if ok && to == "" && d.rooms[q] == nil {
				e.ghosts[q] = true
				add(q[0], q[1])
			}
		}
	}
	return e
}

// joined is how a and the room at dir from it are connected: 0 not, 1 open, 2 closed, 3 locked.
func (d *mapDraw) joined(x, y int, dir, back string) int {
	k := 0
	if a := d.rooms[[2]int{x, y}]; a != nil {
		k = a.door(dir)
	}
	o := mapDirs[dir]
	if b := d.rooms[[2]int{x + o[0], y + o[1]}]; b != nil {
		k = max(k, b.door(back))
	}
	return k
}

// cellTiles draws the tiles view in cells.
func (d *mapDraw) cellTiles() {
	b, a := d.c.b, d.area
	void := Style{BG: mapVoid, HasBG: true}
	b.Fill(a, ' ', void)
	legend := a.H >= 16 && a.W >= 50
	view := a
	if legend {
		view.H--
	}
	e := d.extent()
	nx, ny := e.x1-e.x0+1, e.y1-e.y0+1
	s, whole := mapSizes[len(mapSizes)-1], false
	if d.fit {
		for _, c := range mapSizes {
			if nx*(c.w+c.gx)-c.gx <= view.W && ny*(c.h+c.gy)-c.gy <= view.H {
				s, whole = c, true
				break
			}
			if c.w == 7 && view.W >= 30 && view.H >= 11 {
				s = mapSize{11, 5, 3, 1} // too much to frame: readable rooms around the player instead
				break
			}
		}
	} else {
		// the view's zoom: 2 is the graphical clients' usual size
		i := int(math.Round(5 - 2.5*math.Log2(d.zoom/2)))
		s = mapSizes[max(0, min(len(mapSizes)-1, i))]
		for s.w > view.W || s.h > view.H {
			if i++; i >= len(mapSizes) {
				break
			}
			s = mapSizes[max(0, i)]
		}
	}
	pw, ph := s.w+s.gx, s.h+s.gy
	var ox, oy int
	if whole {
		ox = view.X + (view.W-(nx*pw-s.gx))/2 - e.x0*pw
		oy = view.Y + (view.H-(ny*ph-s.gy))/2 - e.y0*ph
	} else {
		ox = view.X + (view.W-s.w)/2 - d.cx*pw
		oy = view.Y + (view.H-s.h)/2 - d.cy*ph
	}
	old := b.Clip(view.intersect(b.clip))

	// a faint survey grid under everything, so the empty part of the pane belongs to the map
	for y := view.Y; y < view.Y+view.H; y++ {
		for x := view.X; x < view.X+view.W; x++ {
			if s.w >= 7 && (x-ox-s.w/2)%pw == 0 && (y-oy-s.h/2)%ph == 0 {
				b.Set(x, y, '·', Style{FG: rgbHex(0x1d2533), HasFG: true, BG: mapVoid, HasBG: true})
			}
		}
	}
	for p := range e.ghosts {
		d.ghostTile(ox+p[0]*pw, oy+p[1]*ph, s)
	}
	var order [][2]int
	for p := range d.rooms {
		order = append(order, p)
	}
	sort.Slice(order, func(i, j int) bool {
		return order[i][1] < order[j][1] || order[i][1] == order[j][1] && order[i][0] < order[j][0]
	})
	for _, p := range order {
		sx, sy := ox+p[0]*pw, oy+p[1]*ph
		if sx+pw < view.X || sy+ph < view.Y || sx > view.X+view.W || sy > view.Y+view.H {
			continue
		}
		d.roomTile(d.rooms[p], sx, sy, s)
	}
	for _, p := range order {
		d.connect(d.rooms[p], ox+p[0]*pw, oy+p[1]*ph, s, e)
	}
	d.ways(ox, oy, pw, ph, s.w, s.h, void)
	b.Clip(old)
	if legend {
		d.legend(Rect{X: a.X, Y: a.Y + a.H - 1, W: a.W, H: 1})
	}
}

// opening is where along a wall of n cells its doorway is: first cell and length.
func opening(n int) (int, int) {
	k := max(1, n/3)
	if (n-k)%2 != 0 {
		k++
	}
	k = min(k, max(1, n-2))
	return (n - k) / 2, k
}

func (d *mapDraw) ghostTile(sx, sy int, s mapSize) {
	b := d.c.b
	bg := rgbHex(0x10151f)
	st := Style{FG: mapGhost, HasFG: true, BG: bg, HasBG: true}
	if s.h < 3 {
		b.Text(sx, sy, s.w, " ? ", st)
		return
	}
	for j := range s.h {
		for i := range s.w {
			ch := ' '
			switch {
			case i == 0 && j == 0:
				ch = '╭'
			case i == s.w-1 && j == 0:
				ch = '╮'
			case i == 0 && j == s.h-1:
				ch = '╰'
			case i == s.w-1 && j == s.h-1:
				ch = '╯'
			case j == 0 || j == s.h-1:
				ch = '╌'
			case i == 0 || i == s.w-1:
				ch = '╎'
			}
			b.Set(sx+i, sy+j, ch, st)
		}
	}
	b.Set(sx+s.w/2, sy+s.h/2, '?', Style{FG: rgbHex(0x8b9ab8), HasFG: true, BG: bg, HasBG: true, Attr: Bold})
	if s.h >= 7 && s.w >= 15 {
		t := "unexplored"
		b.Text(sx+(s.w-len(t))/2, sy+s.h/2+2, len(t), t, st)
	}
}

func (d *mapDraw) roomTile(rm *mapRoom, sx, sy int, s mapSize) {
	b := d.c.b
	g := d.groundOf(rm)
	here := rm == d.here
	dark := 1.0
	if rm.unseen {
		dark = .6
	}
	smooth := d.t.Depth >= display.Depth24
	floor := func(i, j int) Style {
		c := g.bg
		if smooth {
			// lamplight: brighter in the middle, a little grain
			dx, dy := (float64(i)+.5)/float64(s.w)*2-1, (float64(j)+.5)/float64(s.h)*2-1
			f := 1.16 - .2*(dx*dx+dy*dy) + float64(int(mapHash(rm.x, rm.y, i, j)%9)-4)/100
			if here {
				f += .14
			}
			c = scaleRGB(c, f)
		}
		return Style{FG: scaleRGB(g.ink, dark), HasFG: true, BG: scaleRGB(c, dark), HasBG: true}
	}
	if s.h < 3 { // the smallest rooms: one row
		st := floor(1, 0)
		ch := ' '
		if stair, ok := d.stairs(rm); ok {
			ch = stair
		}
		b.Text(sx, sy, s.w, "   ", st)
		b.Set(sx+1, sy, ch, st)
		if len(rm.folk) > 0 || here || rm.marks[markHostile] || rm.marks[markShop] {
			d.folk(rm, Rect{X: sx, Y: sy, W: s.w, H: 1}, st)
		}
		return
	}
	for j := 1; j < s.h-1; j++ {
		for i := 1; i < s.w-1; i++ {
			st, ch := floor(i, j), ' '
			if h := mapHash(rm.x, rm.y, i+31, j+17); int(h%100) < g.density && s.w >= 7 {
				ch = g.chars[int(h/100)%len(g.chars)]
			}
			b.Set(sx+i, sy+j, ch, st)
		}
	}
	// the walls
	wall := mixRGB(g.ink, mapStone, .65)
	hz, vt, tl, tr, bl, br := '─', '│', '╭', '╮', '╰', '╯'
	switch {
	case here:
		wall = mapGold
		hz, vt, tl, tr, bl, br = '━', '┃', '┏', '┓', '┗', '┛'
	case rm.hot:
		wall = d.accent()
	}
	wst := Style{FG: scaleRGB(wall, dark), HasFG: true, BG: scaleRGB(g.bg, .55*dark), HasBG: true}
	if here {
		wst.Attr = Bold
	}
	b.Set(sx, sy, tl, wst)
	b.Set(sx+s.w-1, sy, tr, wst)
	b.Set(sx, sy+s.h-1, bl, wst)
	b.Set(sx+s.w-1, sy+s.h-1, br, wst)
	for side, dir := range mapCardinal {
		k := d.joined(rm.x, rm.y, dir, mapCardinal[(side+2)%4])
		across := side == 0 || side == 2
		n := s.h
		if across {
			n = s.w
		}
		at, ln := opening(n)
		for q := 1; q < n-1; q++ {
			x, y, ch, st := sx+q, sy, hz, wst
			switch side {
			case 1:
				x, y, ch = sx+s.w-1, sy+q, vt
			case 2:
				y = sy + s.h - 1
			case 3:
				x, y, ch = sx, sy+q, vt
			}
			if k > 0 && q >= at && q < at+ln {
				ch = ' '
				i, j := x-sx, y-sy
				st = floor(i, j)
				if k > 1 {
					c := mapDoor
					if k == 3 {
						c = mapLock
					}
					st = Style{FG: c, HasFG: true, BG: scaleRGB(c, .28), HasBG: true, Attr: Bold}
					ch = '━'
					if !across {
						ch = '┃'
					}
					if k == 3 && q == at+ln/2 && ln >= 3 {
						ch = '■'
					}
				}
			}
			b.Set(x, y, ch, st)
		}
	}
	inner := s.w - 2
	white := func(i, j int, c display.RGB) Style {
		st := floor(i, j)
		st.FG, st.Attr = c, Bold
		return st
	}
	// stairs in the top right corner
	_, up := rm.exits["u"]
	_, down := rm.exits["d"]
	if up || down {
		t := ""
		if up {
			t += "▲"
		}
		if down {
			t += "▼"
		}
		n := len([]rune(t))
		x, y := s.w-1-n, 1
		if s.w >= 11 {
			x--
		}
		if s.h == 3 {
			x, y = s.w-1-n, 0
		}
		b.Text(sx+x, sy+y, n, t, Style{FG: rgbHex(0xffffff), HasFG: true, BG: scaleRGB(g.bg, .5), HasBG: true, Attr: Bold})
	}
	if label, ok := d.labelRune(rm); ok {
		x, y := 1, 1
		if s.w >= 11 {
			x = 2
		}
		b.Set(sx+x, sy+y, label, white(x, y, rgbHex(0xffffff)))
	}
	mid := s.h / 2
	nameRow := -1
	if s.h >= 7 && s.w >= 13 && rm.name != "" {
		nameRow = s.h - 2
	}
	if len(rm.folk) > 0 || here || rm.marks[markHostile] || rm.marks[markShop] {
		rows := s.h - 2
		if nameRow > 0 {
			rows--
		}
		d.folk(rm, Rect{X: sx + 1, Y: sy + 1, W: inner, H: rows}, floor(s.w/2, mid))
	} else if rm.hot {
		b.Set(sx+s.w/2, sy+mid, '●', white(s.w/2, mid, d.accent()))
	}
	if nameRow > 0 {
		t := d.shortName(rm.name, inner-2)
		n := TextWidth(t)
		ink := rgbHex(0xb9bfcc)
		if here {
			ink = mapGold
		}
		x := (s.w - n) / 2
		for i, r := range []rune(t) {
			st := floor(x+i, nameRow)
			st.BG, st.FG = scaleRGB(st.BG, .78), scaleRGB(ink, dark)
			if here {
				st.Attr = Bold
			}
			b.Set(sx+x+i, sy+nameRow, r, st)
		}
	}
}

// shortName fits a room's name in n cells, cutting at a word where one ends soon enough.
func (d *mapDraw) shortName(name string, n int) string {
	name = strings.TrimSpace(d.plainText(name))
	if TextWidth(name) <= n {
		return name
	}
	for _, p := range []string{"The ", "A ", "An "} {
		if t, ok := strings.CutPrefix(name, p); ok && TextWidth(t) <= n {
			return t
		}
	}
	out, w := "", 0
	for _, r := range name {
		if w+RuneWidth(r) > n-1 {
			break
		}
		out, w = out+string(r), w+RuneWidth(r)
	}
	if i := strings.LastIndexByte(out, ' '); i >= n/2 {
		out = out[:i]
	}
	return strings.TrimRight(out, " '") + "…"
}

func folkMark(f mapFolk) rune {
	switch {
	case f.kind == "you":
		return '@'
	case f.kind == "hostile":
		return '!'
	case f.kind == "shop":
		return '$'
	}
	for _, r := range strings.ToUpper(f.name) {
		if RuneWidth(r) == 1 && r > ' ' {
			return r
		}
	}
	return '•'
}

// folk draws who is in rm as chips centred in r: " @ " in as many rows as they need where there
// is room, one character each where there is not, and +n for those that do not fit.
func (d *mapDraw) folk(rm *mapRoom, r Rect, floor Style) {
	list := append([]mapFolk(nil), rm.folk...)
	has := func(kind string) bool {
		for _, f := range list {
			if f.kind == kind {
				return true
			}
		}
		return false
	}
	if rm == d.here && !has("you") {
		list = append([]mapFolk{{kind: "you"}}, list...)
	}
	if rm.marks[markHostile] && !has("hostile") {
		list = append(list, mapFolk{kind: "hostile"})
	}
	if rm.marks[markShop] && !has("shop") {
		list = append(list, mapFolk{kind: "shop"})
	}
	if len(list) == 0 {
		return
	}
	cw, gap := 3, 1
	per := max(1, (r.W+1)/4)
	rows := (len(list) + per - 1) / per
	if rows > r.H || r.W < 3 {
		cw, gap = 1, 0
		per, rows = r.W, 1
		if len(list)*3 <= r.W {
			cw = 3
			per = r.W / 3
		}
	} else if rows > 1 {
		per = (len(list) + rows - 1) / rows
	}
	more := 0
	if len(list) > per*rows {
		more = len(list) - max(1, per-2)
		list = list[:len(list)-more]
	}
	y := r.Y + (r.H-rows)/2
	for len(list) > 0 {
		row := list[:min(per, len(list))]
		list = list[len(row):]
		total := len(row)*cw + (len(row)-1)*gap
		if more > 0 {
			total += 2
		}
		cx := r.X + max(0, (r.W-total)/2)
		for _, f := range row {
			ink := rgbHex(0xffffff)
			if f.kind == "you" {
				ink = rgbHex(0x1a1200)
			}
			st := Style{FG: ink, HasFG: true, BG: mapFolkBG[f.kind], HasBG: true, Attr: Bold}
			t := string(folkMark(f))
			if cw == 3 {
				t = " " + t + " "
			}
			cx += d.c.b.Text(cx, y, cw, t, st) + gap
		}
		if more > 0 && r.W >= 3 {
			floor.FG, floor.Attr = rgbHex(0xffffff), Bold
			d.c.b.Text(cx, y, 2, "+"+string(rune('0'+min(more, 9))), floor)
		}
		y++
	}
}

// connect draws what joins rm to its neighbours across the gaps between tiles: a passage for an
// open side, a bar for a door, a stroke for a diagonal.
func (d *mapDraw) connect(rm *mapRoom, sx, sy int, s mapSize, e mapExtent) {
	b := d.c.b
	g := d.groundOf(rm)
	for side, dir := range mapCardinal {
		o := mapDirs[dir]
		q := [2]int{rm.x + o[0], rm.y + o[1]}
		other := d.rooms[q]
		if other == nil && !e.ghosts[q] {
			continue
		}
		if other != nil && (side == 0 || side == 3) {
			continue // drawn from the other room
		}
		k := d.joined(rm.x, rm.y, dir, mapCardinal[(side+2)%4])
		if k == 0 {
			continue
		}
		c := g.bg
		if other != nil {
			c = mixRGB(c, d.groundOf(other).bg, .5)
		} else {
			c = mixRGB(c, mapGhost, .4)
		}
		st := Style{FG: scaleRGB(mapPath, .8), HasFG: true, BG: scaleRGB(c, .9), HasBG: true}
		if k > 1 {
			st.FG = mapDoor
			if k == 3 {
				st.FG = mapLock
			}
			st.Attr = Bold
		}
		if side == 0 || side == 2 {
			at, ln := opening(s.w)
			y := sy + s.h
			if side == 0 {
				y = sy - s.gy
			}
			for j := range s.gy {
				for i := range ln {
					ch := ' '
					if i == ln/2 && s.w >= 7 {
						ch = '┊'
					}
					b.Set(sx+at+i, y+j, ch, st)
				}
			}
			continue
		}
		at, ln := opening(s.h)
		x := sx + s.w
		if side == 3 {
			x = sx - s.gx
		}
		for j := range ln {
			for i := range s.gx {
				ch := ' '
				if j == ln/2 && s.gx >= 3 {
					ch = '┄'
				}
				b.Set(x+i, sy+at+j, ch, st)
			}
		}
	}
	for _, dg := range []struct {
		dir, back string
	}{{"se", "nw"}, {"sw", "ne"}, {"ne", "sw"}, {"nw", "se"}} {
		to, ok := rm.exits[dg.dir]
		if !ok {
			continue
		}
		o := mapDirs[dg.dir]
		q := [2]int{rm.x + o[0], rm.y + o[1]}
		if d.rooms[q] == nil && !(to == "" && e.ghosts[q]) {
			continue
		}
		if other := d.rooms[q]; other != nil && o[1] < 0 {
			if _, back := other.exits[dg.back]; back {
				continue // drawn from the other room
			}
		}
		ch := '╲'
		if o[0] != o[1] {
			ch = '╱'
		}
		st := Style{FG: mapPath, HasFG: true, BG: mapVoid, HasBG: true, Attr: Bold}
		if k := d.joined(rm.x, rm.y, dg.dir, dg.back); k > 1 {
			st.FG = mapDoor
			if k == 3 {
				st.FG = mapLock
			}
		}
		gx, gy := max(s.gx, 1), max(s.gy, 1)
		x, y := sx+s.w+gx/2, sy+s.h
		if o[0] < 0 {
			x = sx - 1 - gx/2
		}
		if o[1] < 0 {
			y = sy - gy
		}
		if gx >= 3 { // two strokes read as one long diagonal
			step := o[0] * o[1]
			b.Set(x-step, y-func() int {
				if o[1] < 0 {
					return -1
				}
				return 1
			}(), ch, Style{FG: st.FG, HasFG: true, BG: scaleRGB(g.bg, .55), HasBG: true, Attr: Bold})
			b.Set(x+step, y+func() int {
				if o[1] < 0 {
					return -1
				}
				return 1
			}(), ch, Style{FG: st.FG, HasFG: true, BG: scaleRGB(g.bg, .55), HasBG: true, Attr: Bold})
		}
		b.Set(x, y, ch, st)
	}
}

// legend names the chips on the map and the marks that are not self-evident.
func (d *mapDraw) legend(r Rect) {
	b := d.c.b
	b.Fill(r, ' ', Style{BG: mapVoid, HasBG: true})
	type item struct {
		chip  string
		st    Style
		label string
	}
	var items []item
	if d.here != nil {
		seen := map[string]bool{}
		list := d.here.folk
		for _, f := range list {
			name := f.name
			if f.kind == "you" {
				name = "You"
			}
			if name == "" || seen[name] || len(items) >= 6 {
				continue
			}
			seen[name] = true
			ink := rgbHex(0xffffff)
			if f.kind == "you" {
				ink = rgbHex(0x1a1200)
			}
			items = append(items, item{" " + string(folkMark(f)) + " ", Style{FG: ink, HasFG: true, BG: mapFolkBG[f.kind], HasBG: true, Attr: Bold}, d.plainText(name)})
		}
	}
	door, lock, stairs := false, false, false
	for _, rm := range d.rooms {
		for _, dir := range mapCardinal {
			door = door || rm.door(dir) == 2
			lock = lock || rm.door(dir) == 3
		}
		_, st := d.stairs(rm)
		stairs = stairs || st
	}
	ink := func(c display.RGB) Style { return Style{FG: c, HasFG: true, BG: mapVoid, HasBG: true, Attr: Bold} }
	if stairs {
		items = append(items, item{"▲▼", ink(rgbHex(0xffffff)), "stairs"})
	}
	if door {
		items = append(items, item{"━━", ink(mapDoor), "door"})
	}
	if lock {
		items = append(items, item{"━■", ink(mapLock), "locked"})
	}
	width := func() int {
		n := 0
		for i, it := range items {
			n += TextWidth(it.chip) + 1 + TextWidth(it.label)
			if i > 0 {
				n += 3
			}
		}
		return n
	}
	for len(items) > 0 && width() > r.W-2 {
		items = items[:len(items)-1]
	}
	x := r.X + (r.W-width())/2
	for _, it := range items {
		x += b.Text(x, r.Y, 0, it.chip, it.st) + 1
		x += b.Text(x, r.Y, 0, it.label, Style{FG: rgbHex(0x8791a5), HasFG: true, BG: mapVoid, HasBG: true}) + 3
	}
}
