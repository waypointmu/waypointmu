// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"image"
	"image/color"
	"math"
)

// The picture of a 3D view, for a host that only shows pictures: the same placement a drawing host is given, with
// each model drawn by the depth-buffer renderer from the side the engine says is seen. It has no text: labels are the
// host's.

type drawnScene struct {
	v      sceneValue
	assets []*asset
}

const (
	maxSprite   = 1536
	spriteSpan  = 0.92 // a model's diameter in its own square picture (ZOptions.NoFit)
	markerArm   = 6
	sceneAspect = 0.75 // height over width: the client's 4:3 box
)

var skyColour = color.NRGBA{4, 5, 12, 255}

func (d *drawnScene) asset(key string) *asset {
	for _, a := range d.assets {
		if a.key == key {
			return a
		}
	}
	return nil
}

func (d *drawnScene) draw(width int) *image.NRGBA {
	W := width
	H := max(1, int(float64(W)*sceneAspect))
	img := image.NewNRGBA(image.Rect(0, 0, W, H))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = skyColour.R, skyColour.G, skyColour.B, 255
	}
	seed := uint64(7)
	rnd := func() float64 { seed = seed * 16807 % 2147483647; return float64(seed) / 2147483647 }
	for range 260 {
		x, y, _, a := rnd()*float64(W), rnd()*float64(H), rnd(), 0.35+rnd()*0.6
		putPx(img, int(x), int(y), color.NRGBA{207, 216, 255, uint8(a * 255)})
	}
	for _, p := range d.v.Parts {
		cx, cy := float64(W)/2+p.X*float64(W), float64(H)/2+p.Y*float64(W)
		size := p.S * float64(W)
		switch p.Kind {
		case "model", "body":
			if size < 3 || !d.thing(img, p, cx, cy, size) {
				disc(img, cx, cy, math.Max(1.5, size/2), color.NRGBA{139, 147, 168, 255})
			}
		case "marker":
			c := color.NRGBA{255, 204, 102, 255}
			for k := range markerArm + 1 {
				for _, s := range [][2]int{{1, 1}, {-1, 1}, {1, -1}, {-1, -1}} {
					putPx(img, int(cx)+s[0]*k, int(cy)+s[1]*(markerArm-k), c)
				}
			}
		default:
			disc(img, cx, cy, math.Max(3, size*0.18), color.NRGBA{139, 147, 168, 255})
		}
		if p.Target {
			r := int(math.Max(16, size*0.52))
			c, arm := color.NRGBA{255, 85, 68, 255}, max(6, r*3/10)
			for _, s := range [][2]int{{1, 1}, {-1, 1}, {1, -1}, {-1, -1}} {
				for k := range arm {
					for t := range 2 {
						putPx(img, int(cx)+s[0]*r-s[0]*t, int(cy)+s[1]*(r-k), c)
						putPx(img, int(cx)+s[0]*(r-k), int(cy)+s[1]*r-s[1]*t, c)
					}
				}
			}
		}
	}
	return img
}

// thing draws one model or body centred at cx, cy with the given diameter, in pixels.
func (d *drawnScene) thing(dst *image.NRGBA, p scenePart, cx, cy, size float64) (ok bool) {
	a := d.asset(p.Asset)
	if a == nil {
		return false
	}
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	a.mu.Lock()
	defer a.mu.Unlock()
	var sprite *image.NRGBA
	var span float64 // the sprite's side over the diameter
	if a.body != nil {
		maps, _, err := a.bodyMaps()
		if err != nil {
			return false
		}
		quad := float64(max(a.body.Quad, 1))
		side := int(math.Min(maxSprite, math.Ceil(size*quad)))
		v := NewBodyView(a.body, [3]float32{-0.5, 0.4, -0.75}, 0, 0, 0)
		v.Maps = maps
		sprite = RenderBody(a.body, v, BodyPicture{W: side, H: side, AA: true, Transparent: true})
		span = float64(a.body.Quad)
	} else {
		side := int(math.Min(maxSprite, math.Ceil(size/spriteSpan)))
		r, err := a.renderer(levelFor(side))
		if err != nil {
			return false
		}
		sprite = r.Render(ZOptions{W: side, H: side, Az: p.Az, El: p.El, Palette: p.Pal, Damage: p.Damage, NoFit: true, AA: true, Creases: true})
		span = 1 / spriteSpan
	}
	stamp(dst, sprite, cx, cy, size*span, p.Roll)
	return true
}

// stamp puts a square picture side pixels wide at cx, cy, turned clockwise by roll degrees.
func stamp(dst, src *image.NRGBA, cx, cy, side, roll float64) {
	n := float64(src.Bounds().Dx())
	if side <= 0 || n <= 0 {
		return
	}
	s, c := math.Sincos(roll * math.Pi / 180)
	half := side / 2 * (math.Abs(s) + math.Abs(c))
	b := dst.Bounds()
	for y := max(b.Min.Y, int(cy-half)); y < min(b.Max.Y, int(cy+half)+1); y++ {
		for x := max(b.Min.X, int(cx-half)); x < min(b.Max.X, int(cx+half)+1); x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			u, v := (dx*c+dy*s)/side+0.5, (-dx*s+dy*c)/side+0.5
			if u < 0 || u >= 1 || v < 0 || v >= 1 {
				continue
			}
			px := src.NRGBAAt(int(u*n), int(v*n))
			if px.A != 0 {
				putPx(dst, x, y, px)
			}
		}
	}
}

func putPx(img *image.NRGBA, x, y int, c color.NRGBA) {
	if !(image.Point{x, y}).In(img.Bounds()) {
		return
	}
	p := img.Pix[img.PixOffset(x, y):]
	a := uint32(c.A)
	p[0] = uint8((uint32(c.R)*a + uint32(p[0])*(255-a)) / 255)
	p[1] = uint8((uint32(c.G)*a + uint32(p[1])*(255-a)) / 255)
	p[2] = uint8((uint32(c.B)*a + uint32(p[2])*(255-a)) / 255)
}

func disc(img *image.NRGBA, cx, cy, r float64, c color.NRGBA) {
	for y := int(cy - r); y <= int(cy+r); y++ {
		for x := int(cx - r); x <= int(cx+r); x++ {
			if math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) <= r {
				putPx(img, x, y, c)
			}
		}
	}
}

// levelFor is the level of detail for a picture side pixels across: fine detail is wasted on a small one.
func levelFor(side int) int {
	switch {
	case side <= 120:
		return 0
	case side <= 240:
		return 1
	case side <= 480:
		return 2
	}
	return 3
}
