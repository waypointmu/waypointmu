// SPDX-License-Identifier: GPL-3.0-or-later

package tui

// mapimage.go: the tiles view as a picture, for a terminal that shows images (kitty graphics,
// iTerm2 inline images or sixel). The world tileset's ground, stone walls, doors and the markers'
// figures with name plates, drawn at the pixel size of the map's cells. Compose records where the
// picture goes in Buffer.Images; the cells under it hold the character drawing, which is what
// shows until a host writes the picture and again when it takes the picture away.

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui"
)

// MapImage is one picture of a composed frame: the cells it covers, the window and node those
// cells belong to (a host shows it only while they all still do), and a key that changes
// whenever the picture would.
type MapImage struct {
	Rect   Rect
	Window string
	Node   ui.NodeID
	Key    string

	render func() *image.RGBA
}

// Image draws the picture.
func (m *MapImage) Image() *image.RGBA { return m.render() }

// Visible reports whether every cell of the picture still belongs to its widget in b: false when
// another window, a menu or a hint was drawn over any of it.
func (m *MapImage) Visible(b *Buffer) bool {
	if m.Rect.X < 0 || m.Rect.Y < 0 || m.Rect.X+m.Rect.W > b.W || m.Rect.Y+m.Rect.H > b.H || m.Rect.W < 1 || m.Rect.H < 1 {
		return false
	}
	for y := m.Rect.Y; y < m.Rect.Y+m.Rect.H; y++ {
		for x := m.Rect.X; x < m.Rect.X+m.Rect.W; x++ {
			if c := b.Cells[y*b.W+x]; c.Window != m.Window || c.Node != m.Node {
				return false
			}
		}
	}
	return true
}

// KittyDelete removes the pictures shown under a kitty image id and frees them.
func KittyDelete(id int) string { return "\x1b_Ga=d,d=I,i=" + strconv.Itoa(id) + ",q=2\x1b\\" }

var mapSeqCache struct {
	sync.Mutex
	key, seq string
}

// Sequence is what draws the picture in protocol proto ("kitty", "iterm" or "sixel") with the
// cursor on the rectangle's top left cell. id is the kitty image id. It is "" for a protocol that
// is none of the three.
func (m *MapImage) Sequence(proto string, id int) string {
	key := proto + "/" + strconv.Itoa(id) + "/" + m.Key
	mapSeqCache.Lock()
	defer mapSeqCache.Unlock()
	if mapSeqCache.key == key {
		return mapSeqCache.seq
	}
	var seq string
	switch proto {
	case "kitty", "iterm":
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if enc.Encode(&buf, m.render()) != nil {
			return ""
		}
		data := base64.StdEncoding.EncodeToString(buf.Bytes())
		if proto == "iterm" {
			seq = fmt.Sprintf("\x1b]1337;File=inline=1;size=%d;width=%d;height=%d;preserveAspectRatio=0;doNotMoveCursor=1:%s\x07", buf.Len(), m.Rect.W, m.Rect.H, data)
			break
		}
		var sb strings.Builder
		for first := true; len(data) > 0; first = false {
			n := min(4096, len(data))
			more := 0
			if n < len(data) {
				more = 1
			}
			if first {
				fmt.Fprintf(&sb, "\x1b_Ga=T,f=100,q=2,C=1,i=%d,c=%d,r=%d,m=%d;", id, m.Rect.W, m.Rect.H, more)
			} else {
				fmt.Fprintf(&sb, "\x1b_Gm=%d;", more)
			}
			sb.WriteString(data[:n])
			sb.WriteString("\x1b\\")
			data = data[n:]
		}
		seq = sb.String()
	case "sixel":
		seq = sixel(m.render())
	default:
		return ""
	}
	mapSeqCache.key, mapSeqCache.seq = key, seq
	return seq
}

// sixel encodes img with a palette of its most used colours.
func sixel(img *image.RGBA) string {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	bucket := func(i int) int {
		return int(img.Pix[i]>>3)<<10 | int(img.Pix[i+1]>>3)<<5 | int(img.Pix[i+2]>>3)
	}
	type bin struct{ n, r, g, b int }
	bins := make([]bin, 1<<15)
	for i := 0; i < len(img.Pix); i += 4 {
		e := &bins[bucket(i)]
		e.n++
		e.r += int(img.Pix[i])
		e.g += int(img.Pix[i+1])
		e.b += int(img.Pix[i+2])
	}
	var used []int
	for k := range bins {
		if bins[k].n > 0 {
			used = append(used, k)
		}
	}
	sort.Slice(used, func(a, b int) bool { return bins[used[a]].n > bins[used[b]].n })
	var pal [][3]int
	index := make([]uint8, 1<<15)
	for _, k := range used {
		e := bins[k]
		c := [3]int{e.r / e.n, e.g / e.n, e.b / e.n}
		if len(pal) < 255 {
			index[k] = uint8(len(pal))
			pal = append(pal, c)
			continue
		}
		best, bd := 0, math.MaxInt
		for i, p := range pal {
			dr, dg, db := p[0]-c[0], p[1]-c[1], p[2]-c[2]
			if d := 3*dr*dr + 6*dg*dg + db*db; d < bd {
				best, bd = i, d
			}
		}
		index[k] = uint8(best)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "\x1bP0;1;0q\"1;1;%d;%d", w, h)
	for i, p := range pal {
		fmt.Fprintf(&sb, "#%d;2;%d;%d;%d", i, (p[0]*100+127)/255, (p[1]*100+127)/255, (p[2]*100+127)/255)
	}
	rows := make([][]byte, len(pal))
	for y0 := 0; y0 < h; y0 += 6 {
		var here []int
		for y := y0; y < min(y0+6, h); y++ {
			for x := range w {
				c := index[bucket(img.PixOffset(x, y))]
				if rows[c] == nil {
					rows[c] = make([]byte, w)
					here = append(here, int(c))
				}
				rows[c][x] |= 1 << (y - y0)
			}
		}
		for n, c := range here {
			if n > 0 {
				sb.WriteByte('$')
			}
			fmt.Fprintf(&sb, "#%d", c)
			row := rows[c]
			for x := 0; x < w; {
				e := x + 1
				for e < w && row[e] == row[x] {
					e++
				}
				ch := 63 + row[x]
				if e-x > 3 {
					fmt.Fprintf(&sb, "!%d%c", e-x, ch)
				} else {
					for range e - x {
						sb.WriteByte(ch)
					}
				}
				x = e
			}
			rows[c] = nil
		}
		sb.WriteByte('-')
	}
	sb.WriteString("\x1b\\")
	return sb.String()
}

// mapImageProtocol reports whether a tier draws the tiles view as a picture.
func (t MapTier) mapImageProtocol() bool {
	switch t.Images {
	case "kitty", "iterm", "sixel":
		return t.Depth >= display.Depth256
	}
	return false
}

// addImage records the picture of the tiles view over the map's cells.
func (d *mapDraw) addImage() {
	cw, ch := d.t.CellW, d.t.CellH
	if cw <= 0 || ch <= 0 {
		cw, ch = 8, 16 // unknown: small enough that a sixel stays inside its cells
	}
	a := d.area.intersect(d.c.b.clip)
	if a.W < 12 || a.H < 5 || a.W*cw > 4096 || a.H*ch > 4096 {
		return
	}
	h := fnv.New64a()
	fmt.Fprint(h, a.W, a.H, cw, ch, d.fit, d.zoom, d.cx, d.cy)
	keys := make([][2]int, 0, len(d.rooms))
	for p := range d.rooms {
		keys = append(keys, p)
	}
	sort.Slice(keys, func(i, j int) bool {
		return keys[i][1] < keys[j][1] || keys[i][1] == keys[j][1] && keys[i][0] < keys[j][0]
	})
	for _, p := range keys {
		r := d.rooms[p]
		fmt.Fprint(h, p, r.id, r.material, r.fill, r.sides, r.hasSides, r.exits, r.doors, r.unseen, r.hot, r.marks, r.folk, r == d.here)
	}
	snap := *d
	snap.c = nil
	accent := d.accent()
	d.c.b.Images = append(d.c.b.Images, MapImage{Rect: a, Window: d.c.b.window, Node: d.c.b.node, Key: strconv.FormatUint(h.Sum64(), 36),
		render: func() *image.RGBA { return snap.picture(a.W*cw, a.H*ch, accent) }})
}

func rgba(c display.RGB, a uint8) color.NRGBA { return color.NRGBA{R: c.R, G: c.G, B: c.B, A: a} }

func fillRect(img *image.RGBA, x0, y0, x1, y1 int, c color.NRGBA) {
	op := draw.Over
	if c.A == 255 {
		op = draw.Src
	}
	draw.Draw(img, image.Rect(x0, y0, x1, y1), image.NewUniform(c), image.Point{}, op)
}

func glow(img *image.RGBA, cx, cy, r int, c display.RGB, peak float64) {
	for y := cy - r; y <= cy+r; y++ {
		for x := cx - r; x <= cx+r; x++ {
			if !(image.Point{X: x, Y: y}).In(img.Rect) {
				continue
			}
			f := 1 - math.Hypot(float64(x-cx), float64(y-cy))/float64(r)
			if f <= 0 {
				continue
			}
			f = f * f * peak
			i := img.PixOffset(x, y)
			img.Pix[i] = uint8(float64(img.Pix[i])*(1-f) + float64(c.R)*f)
			img.Pix[i+1] = uint8(float64(img.Pix[i+1])*(1-f) + float64(c.G)*f)
			img.Pix[i+2] = uint8(float64(img.Pix[i+2])*(1-f) + float64(c.B)*f)
		}
	}
}

var mapFont = sync.OnceValue(func() *opentype.Font {
	f, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return nil
	}
	return f
})

// picture draws the map into W x H pixels.
func (d *mapDraw) picture(W, H int, accent display.RGB) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	fillRect(img, 0, 0, W, H, rgba(mapVoid, 255))
	e := d.extent()
	nx, ny := e.x1-e.x0+1, e.y1-e.y0+1
	S := 0
	whole := false
	if d.fit {
		S = min((W-16)/nx, (H-16)/ny, 224)
		if S >= 48 {
			S = S / 8 * 8
			whole = true
		} else {
			S = min(96, H/3)
		}
	} else {
		S = max(24, min(224, int(48*d.zoom)))
	}
	var ox, oy int
	if whole {
		ox = (W-nx*S)/2 - e.x0*S
		oy = (H-ny*S)/2 - e.y0*S
	} else {
		ox = (W-S)/2 - d.cx*S
		oy = (H-S)/2 - d.cy*S
	}
	// survey dots
	for y := ((oy+S/2)%S + S) % S; y < H; y += S {
		for x := ((ox+S/2)%S + S) % S; x < W; x += S {
			fillRect(img, x-1, y-1, x+1, y+1, rgba(rgbHex(0x222c3d), 255))
		}
	}
	var order [][2]int
	for p := range d.rooms {
		order = append(order, p)
	}
	sort.Slice(order, func(i, j int) bool {
		return order[i][1] < order[j][1] || order[i][1] == order[j][1] && order[i][0] < order[j][0]
	})
	seen := func(x, y int) bool { return x+S > 0 && y+S > 0 && x < W && y < H }
	var ghosts [][2]int
	for p := range e.ghosts {
		ghosts = append(ghosts, p)
	}
	for _, p := range ghosts {
		if x, y := ox+p[0]*S, oy+p[1]*S; seen(x, y) {
			d.pictureGhost(img, x, y, S)
		}
	}
	for _, p := range order {
		if x, y := ox+p[0]*S, oy+p[1]*S; seen(x, y) {
			d.pictureGround(img, d.rooms[p], x, y, S)
		}
	}
	for _, p := range order {
		if x, y := ox+p[0]*S, oy+p[1]*S; seen(x, y) {
			d.pictureWalls(img, d.rooms[p], x, y, S)
		}
	}
	// diagonal ways
	for _, p := range order {
		rm := d.rooms[p]
		for _, dir := range []string{"se", "sw", "ne", "nw"} {
			to, ok := rm.exits[dir]
			o := mapDirs[dir]
			q := [2]int{p[0] + o[0], p[1] + o[1]}
			if !ok || d.rooms[q] == nil && !(to == "" && e.ghosts[q]) {
				continue
			}
			cx, cy := ox+p[0]*S+S/2, oy+p[1]*S+S/2
			r := max(2, S/28)
			for k := 0; k <= 4; k++ {
				t := .38 + .24*float64(k)/4
				x, y := cx+int(t*float64(o[0]*S)), cy+int(t*float64(o[1]*S))
				fillRect(img, x-r-1, y-r-1, x+r+1, y+r+1, rgba(rgbHex(0x06201e), 170))
				fillRect(img, x-r, y-r, x+r, y+r, rgba(rgbHex(0x3fe0c8), 255))
			}
		}
	}
	for _, p := range order {
		if x, y := ox+p[0]*S, oy+p[1]*S; seen(x, y) {
			d.pictureMarks(img, d.rooms[p], x, y, S, accent)
		}
	}
	// name plates over everything, for the room the player is in
	if d.here != nil {
		d.picturePlates(img, d.here, ox+d.here.x*S, oy+d.here.y*S, S)
	}
	return img
}

func (d *mapDraw) pictureGhost(img *image.RGBA, x, y, S int) {
	in := S / 10
	t := max(2, S/48)
	fillRect(img, x+in, y+in, x+S-in, y+S-in, rgba(rgbHex(0x131a27), 255))
	dash := max(4, S/10)
	c := rgba(mapGhost, 255)
	for a := in; a < S-in; a += dash * 2 {
		b := min(a+dash, S-in)
		fillRect(img, x+a, y+in, x+b, y+in+t, c)
		fillRect(img, x+a, y+S-in-t, x+b, y+S-in, c)
		fillRect(img, x+in, y+a, x+in+t, y+b, c)
		fillRect(img, x+S-in-t, y+a, x+S-in, y+b, c)
	}
	if f := mapFace(float64(S) * .42); f != nil {
		defer f.Close()
		wd := font.MeasureString(f, "?").Round()
		(&font.Drawer{Dst: img, Src: image.NewUniform(rgba(rgbHex(0x7f8fae), 255)), Face: f,
			Dot: fixed.P(x+(S-wd)/2, y+S/2+S*15/100)}).DrawString("?")
	}
}

func mapFace(size float64) font.Face {
	f := mapFont()
	if f == nil {
		return nil
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil
	}
	return face
}

func (d *mapDraw) pictureGround(img *image.RGBA, rm *mapRoom, x0, y0, S int) {
	t, ok := mapTerrain[rm.material]
	if !ok {
		t = mapTerrain["floor"]
	}
	src := mapTerrainOnce()[t.file]
	texel := max(1, (S+32)/64)
	dark := 1.0
	if rm.unseen {
		dark = .55
	}
	for j := range S {
		py := y0 + j
		if py < 0 || py >= img.Rect.Dy() {
			continue
		}
		for i := range S {
			px := x0 + i
			if px < 0 || px >= img.Rect.Dx() {
				continue
			}
			c := d.groundOf(rm).bg
			if src != nil {
				b := src.Bounds()
				u := (((rm.x*S+i)/texel)%b.Dx() + b.Dx()) % b.Dx()
				v := (((rm.y*S+j)/texel)%b.Dy() + b.Dy()) % b.Dy()
				r, g, bl, _ := src.At(b.Min.X+u, b.Min.Y+v).RGBA()
				k := func(v uint32, f float64) uint8 { return uint8(min(255, float64(v>>8)*f)) }
				c = display.RGB{R: k(r, t.r), G: k(g, t.g), B: k(bl, t.b)}
			}
			if rm.ownFill {
				c = mixRGB(c, rm.fill, .45)
			}
			o := img.PixOffset(px, py)
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = uint8(float64(c.R)*dark), uint8(float64(c.G)*dark), uint8(float64(c.B)*dark), 255
		}
	}
}

func (d *mapDraw) pictureWalls(img *image.RGBA, rm *mapRoom, x, y, S int) {
	t := max(3, S/13)
	edge := func(side, a, b, in0, in1 int) (int, int, int, int) {
		switch side {
		case 0:
			return x + a, y + in0, x + b, y + in1
		case 1:
			return x + S - in1, y + a, x + S - in0, y + b
		case 2:
			return x + a, y + S - in1, x + b, y + S - in0
		}
		return x + in0, y + a, x + in1, y + b
	}
	rect := func(c display.RGB, al uint8) func(a, b, c2, e int) {
		return func(a, b, c2, e int) { fillRect(img, a, b, c2, e, rgba(c, al)) }
	}
	for side, dir := range mapCardinal {
		k := d.joined(rm.x, rm.y, dir, mapCardinal[(side+2)%4])
		if k == 1 {
			continue
		}
		rect(display.RGB{}, 90)(edge(side, 0, S, t, t+max(2, t/2))) // shadow on the floor
		brick := max(6, S/4)
		for a := 0; a < S; a += brick {
			b := min(a+brick, S)
			rect(rgbHex(0x8f9096), 255)(edge(side, a, b, 0, t))
			rect(rgbHex(0xbfc0c4), 255)(edge(side, a, b, 0, max(1, t/3)))
			rect(rgbHex(0x5a5b62), 255)(edge(side, a, b, t-max(1, t/4), t))
			rect(rgbHex(0x46474e), 255)(edge(side, b-max(1, t/4), b, 0, t))
		}
		if k > 1 {
			c := mapDoor
			if k == 3 {
				c = mapLock
			}
			a, b, c2, e := edge(side, S/2, S/2+1, t/2, t/2+1)
			glow(img, (a+c2)/2, (b+e)/2, S*2/5, c, .5)
			rect(rgbHex(0x17110a), 255)(edge(side, S*3/10, S*7/10, 0, t))
			rect(c, 255)(edge(side, S*3/10+1, S*7/10-1, t/6, t-t/6))
			if k == 3 {
				rect(rgbHex(0x17110a), 255)(edge(side, S/2-t/3, S/2+t/3, t/4, t-t/4))
			}
		}
	}
}

func (d *mapDraw) pictureMarks(img *image.RGBA, rm *mapRoom, x, y, S int, accent display.RGB) {
	here := rm == d.here
	if here {
		glow(img, x+S/2, y+S/2, S*7/10, mapGold, .28)
		t, arm := max(2, S/28), S/4
		c := rgba(mapGold, 255)
		for _, q := range [4][4]int{{0, 0, 1, 1}, {S, 0, -1, 1}, {0, S, 1, -1}, {S, S, -1, -1}} {
			cx, cy := x+q[0], y+q[1]
			fillRect(img, min(cx, cx+q[2]*arm), min(cy, cy+q[3]*t), max(cx, cx+q[2]*arm), max(cy, cy+q[3]*t), c)
			fillRect(img, min(cx, cx+q[2]*t), min(cy, cy+q[3]*arm), max(cx, cx+q[2]*t), max(cy, cy+q[3]*arm), c)
		}
	} else if rm.hot {
		glow(img, x+S/2, y+S/2, S/4, accent, .8)
	}
	_, up := rm.exits["u"]
	_, down := rm.exits["d"]
	if up || down {
		n := 0
		sz := max(5, S/7)
		tri := func(dir int) {
			cx, cy := x+S-S/8-sz/2-2-n*(sz+3), y+S/8+sz/2+2
			fillRect(img, cx-sz/2-2, cy-sz/2-2, cx+sz/2+2, cy+sz/2+2, rgba(rgbHex(0x0c0f16), 190))
			for j := range sz {
				row := j
				if dir < 0 {
					row = sz - 1 - j
				}
				half := (row + 1) / 2
				fillRect(img, cx-half, cy-sz/2+j, cx+half, cy-sz/2+j+1, rgba(rgbHex(0xffffff), 255))
			}
			n++
		}
		if down {
			tri(-1)
		}
		if up {
			tri(1)
		}
	}
	folk := append([]mapFolk(nil), rm.folk...)
	add := func(kind string, on bool) {
		if !on {
			return
		}
		for _, f := range folk {
			if f.kind == kind {
				return
			}
		}
		folk = append(folk, mapFolk{kind: kind})
	}
	add("you", here)
	add("hostile", rm.marks[markHostile])
	add("shop", rm.marks[markShop])
	if len(folk) == 0 || S < 24 {
		return
	}
	if len(folk) > 4 {
		folk = folk[:4]
	}
	n := len(folk)
	th := S * 58 / 100
	if n > 2 {
		th = S * 50 / 100
	}
	// those behind first, the player last and in front
	for i := n - 1; i >= 0; i-- {
		slot := []float64{.5}
		switch n {
		case 2:
			slot = []float64{.36, .68}
		case 3:
			slot = []float64{.5, .22, .78}
		case 4:
			slot = []float64{.38, .16, .84, .63}
		}
		foot := y + S - S/8
		if n > 2 && (i == 1 || i == 2) {
			foot -= S / 7
		}
		drawToken(img, folk[i].kind, x+int(slot[i]*float64(S)), foot, th)
	}
}

func drawToken(img *image.RGBA, kind string, cx, foot, th int) {
	src := mapTokensOnce()[mapTokens[kind]]
	if src == nil || th < 6 {
		return
	}
	b := src.Bounds()
	tw := max(2, th*b.Dx()/b.Dy())
	if kind == "hostile" {
		th = th * 3 / 4
		tw = th * b.Dx() / b.Dy()
	}
	ring := mapFolkBG[kind]
	ry := max(2, th/9)
	for dy := -ry; dy <= ry; dy++ {
		half := int(float64(tw) * .58 * math.Sqrt(1-float64(dy*dy)/float64(ry*ry+1)))
		fillRect(img, cx-half, foot+dy-ry/2, cx+half, foot+dy-ry/2+1, rgba(ring, 130))
	}
	for j := range th {
		for i := range tw {
			c := color.NRGBAModel.Convert(src.At(b.Min.X+i*b.Dx()/tw, b.Min.Y+j*b.Dy()/th)).(color.NRGBA)
			if c.A == 0 {
				continue
			}
			px, py := cx-tw/2+i, foot-th+1+j
			fillRect(img, px, py, px+1, py+1, c)
		}
	}
}

func (d *mapDraw) picturePlates(img *image.RGBA, rm *mapRoom, x, y, S int) {
	size := math.Max(9, math.Min(15, float64(S)/10))
	f := mapFace(size)
	if f == nil {
		return
	}
	defer f.Close()
	ph := int(size * 1.55)
	var list []mapFolk
	for _, p := range rm.folk {
		if p.kind == "you" && p.name == "" {
			p.name = "You"
		}
		if p.name != "" && len(list) < 4 {
			list = append(list, p)
		}
	}
	if len(list) == 0 || S < 56 {
		return
	}
	top := y + S*28/100 - len(list)*(ph+2)
	top = max(2, top)
	for i := range list {
		p := list[len(list)-1-i] // the player's plate nearest the figures
		name := p.name
		if r := []rune(name); len(r) > 18 {
			name = string(r[:17]) + "…"
		}
		dot := ph / 3
		wd := font.MeasureString(f, name).Ceil() + dot + ph
		px := min(max(2, x+S/2-wd/2), img.Rect.Dx()-wd-2)
		py := top + i*(ph+2)
		fillRect(img, px, py, px+wd, py+ph, rgba(mapFolkBG[p.kind], 255))
		fillRect(img, px+1, py+1, px+wd-1, py+ph-1, rgba(rgbHex(0x0c1019), 240))
		c := rgba(mapFolkBG[p.kind], 255)
		cx, cy := px+ph/2, py+ph/2
		fillRect(img, cx-dot/2, cy-dot/2, cx+dot-dot/2, cy+dot-dot/2, c)
		(&font.Drawer{Dst: img, Src: image.NewUniform(rgba(rgbHex(0xf1f4f9), 255)), Face: f,
			Dot: fixed.P(px+ph/2+dot, py+ph/2+int(size*.36))}).DrawString(name)
	}
}
