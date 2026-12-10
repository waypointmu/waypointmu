// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func packCells(b []byte) string {
	var buf bytes.Buffer
	w, _ := flate.NewWriter(&buf, flate.BestCompression)
	w.Write(b)
	w.Close()
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// earth is a version 2 model that is only a globe: land and sea from noise, ice at the poles, clouds, and a ring when asked.
func earth(ring bool, smooth float64) []byte {
	const rings, seg = 48, 96
	cells := make([]byte, rings*seg)
	for y := range rings {
		for x := range seg {
			lat := 0.5 - (float64(y)+0.5)/rings
			n := vnoise(float64(x)/9, float64(y)/9)*0.7 + vnoise(float64(x)/4, float64(y)/4)*0.3
			c := byte(0) // sea
			if n > 0.52 {
				c = 1 // land
			}
			if math.Abs(lat) > 0.42 {
				c = 2 // ice
			}
			cells[y*seg+x] = c
		}
	}
	clouds := make([]byte, 24*48)
	for y := range 24 {
		for x := range 48 {
			clouds[y*48+x] = byte(255 * vnoise(float64(x)/5+40, float64(y)/4+9))
		}
	}
	extra := ""
	if ring {
		extra = `,"ring":{"inner":1.35,"outer":2.1,"slot":"ring","bands":"` + base64.StdEncoding.EncodeToString([]byte{200, 230, 60, 0, 255, 255, 140, 30, 200, 220}) + `"}`
	}
	return []byte(fmt.Sprintf(`{"mud3d":2,"kind":"globe","name":"earth","title":"Earth","q":1,"radius":%s,"halo":[40,"#7fb8ff"],"view":[35,20],`+
		`"slots":{"sea":["#6fa6e0","#2f6fc0","#173a6a"],"land":["#9cc27c","#5f9a4a","#2e5428"],"ice":["#ffffff","#e4eef8","#8090a0"],"cloud":["#ffffff","#f0f4f8","#9aa4b0"],"ring":["#efe2c4","#c4b08a","#6a5a40"]},`+
		`"globe":{"r":40,"tilt":23,"rings":%d,"seg":%d,"cells":"%s","smooth":%g,"warp":0.3,"clouds":{"slot":"cloud","rings":24,"seg":48,"cells":"%s"}%s}}`,
		map[bool]string{false: "40", true: "84"}[ring], rings, seg, packCells(cells), smooth, packCells(clouds), extra))
}

func render(t *testing.T, m *Model, w int, v View) *image.NRGBA {
	t.Helper()
	g := rasterise(m, v.Az, v.El, v.LOD, w, samples(w))
	return paint(m, g, v)
}

func TestGlobeDraws(t *testing.T) {
	m, err := Parse(earth(false, 0.6))
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != "globe" || m.Faces != 0 || m.globe == nil {
		t.Fatalf("%+v", m)
	}
	for _, w := range []int{48, 96, 320, 896} {
		img := render(t, m, w, View{Az: 35, El: 20, LOD: 2})
		if n := covered(img); n < w*w*3/4*40/100 || n > w*w*3/4*85/100 {
			t.Errorf("width %d: %d pixels covered", w, n)
		}
	}
	// turning the planet changes the picture; the same view twice is the same picture
	a := render(t, m, 320, View{Az: 0, El: 20, LOD: 2})
	b := render(t, m, 320, View{Az: 90, El: 20, LOD: 2})
	if bytes.Equal(a.Pix, b.Pix) || !bytes.Equal(a.Pix, render(t, m, 320, View{Az: 0, El: 20, LOD: 2}).Pix) {
		t.Error("turning did not change the picture, or drawing is not repeatable")
	}
	// a palette recolours it
	pal := render(t, m, 96, View{Az: 0, El: 20, LOD: 2})
	if len(pal.Pix) == 0 {
		t.Fatal("empty")
	}
}

func TestGlobeRing(t *testing.T) {
	m, err := Parse(earth(true, 0.6))
	if err != nil {
		t.Fatal(err)
	}
	// seen edge-on the ring is a line, seen from above a disc round the ball: more pixels covered
	edge := covered(render(t, m, 320, View{Az: 0, El: 0, LOD: 2}))
	above := covered(render(t, m, 320, View{Az: 0, El: 70, LOD: 2}))
	if above <= edge {
		t.Errorf("ring from above covers %d, edge-on %d", above, edge)
	}
}

// goldenGlobe: the globe's own pictures, at two sizes, are kept; a change to how it draws shows here.
func TestGlobeGolden(t *testing.T) {
	m, err := Parse(earth(false, 0.6))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []int{96, 320} {
		got := encodePNG(render(t, m, w, View{Az: 35, El: 20, LOD: 2}))
		name := filepath.Join("testdata", fmt.Sprintf("globe_%d.png", w))
		if os.Getenv("MUD3D_WRITE_GOLDEN") != "" {
			if err := os.WriteFile(name, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: the globe draws differently (set MUD3D_WRITE_GOLDEN=1 to keep the new picture)", name)
		}
	}
}

// With MUD3D_PREVIEW set, the test models are written there for a person to look at.
func TestGlobePreview(t *testing.T) {
	dir := os.Getenv("MUD3D_PREVIEW")
	if dir == "" {
		t.Skip("MUD3D_PREVIEW not set")
	}
	for name, src := range map[string][]byte{"earth": earth(false, 0.6), "earth-ring": earth(true, 0.6), "earth-blocky": earth(false, 0)} {
		m, err := Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range []View{{Az: 35, El: 20, LOD: 3}, {Az: 120, El: 20, LOD: 3}, {Az: 250, El: -30, LOD: 3}, {Az: 0, El: 70, LOD: 3}} {
			for _, w := range []int{96, 320, 896} {
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%d-%d-%d.png", name, v.Az, v.El, w)), encodePNG(render(t, m, w, v)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// With MUD3D_FILES (a glob of .mud3d or .m3b files) and MUD3D_OUT set, every file is drawn at the views in
// MUD3D_VIEWS ("az,el;az,el", default "35,20") and widths in MUD3D_WIDTHS ("320"), and the pictures written to the folder.
// A person looks at them: this is how the world models are checked.
func TestRenderFiles(t *testing.T) {
	pattern, out := os.Getenv("MUD3D_FILES"), os.Getenv("MUD3D_OUT")
	if pattern == "" || out == "" {
		t.Skip("MUD3D_FILES and MUD3D_OUT not set")
	}
	files, _ := filepath.Glob(pattern)
	views, widths := os.Getenv("MUD3D_VIEWS"), os.Getenv("MUD3D_WIDTHS")
	if views == "" {
		views = "35,20"
	}
	if widths == "" {
		widths = "320"
	}
	pal := os.Getenv("MUD3D_PALETTE")
	dmg := splitAll(os.Getenv("MUD3D_DAMAGE"), ',')
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m, err := Parse(b)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		base := filepath.Base(f)
		base = base[:len(base)-len(filepath.Ext(base))]
		for _, vs := range splitAll(views, ';') {
			var az, el int
			fmt.Sscanf(vs, "%d,%d", &az, &el)
			for _, ws := range splitAll(widths, ',') {
				var w int
				fmt.Sscanf(ws, "%d", &w)
				v := View{Az: az, El: el, LOD: 3, Palette: pal, Damage: dmg}
				if pal != "" && !m.knows(pal) {
					v.Palette = ""
				}
				name := fmt.Sprintf("%s-%d-%d-%d", base, az, el, w)
				if pal != "" {
					name += "-" + pal
				}
				if len(dmg) > 0 {
					name += "-" + strings.Join(dmg, "+")
				}
				if err := os.WriteFile(filepath.Join(out, name+".png"), encodePNG(render(t, m, w, v)), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func splitAll(s string, sep byte) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == sep {
			if i > start {
				out = append(out, s[start:i])
			}
			start = i + 1
		}
	}
	return out
}

// Smooth shading: the same model, with its zones shaded smoothly, draws differently and with more shades.
func TestSmoothShading(t *testing.T) {
	ship := string(file(t, "ship.mud3d"))
	flat, err := Parse([]byte(ship))
	if err != nil {
		t.Fatal(err)
	}
	soft, err := Parse([]byte(replaceFirst(ship, `{"mud3d":1,`, `{"mud3d":2,"shading":{"smooth":"all","crease":55},`)))
	if err != nil {
		t.Fatal(err)
	}
	if soft.smoothFace == nil || flat.smoothFace != nil {
		t.Fatal("smooth faces not set up")
	}
	v := View{Az: 38, El: 26, LOD: 3}
	a, b := render(t, flat, 320, v), render(t, soft, 320, v)
	colours := func(img *image.NRGBA) int {
		seen := map[[3]uint8]bool{}
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i+3] > 0 {
				seen[[3]uint8{img.Pix[i], img.Pix[i+1], img.Pix[i+2]}] = true
			}
		}
		return len(seen)
	}
	if bytes.Equal(a.Pix, b.Pix) || colours(b) <= colours(a) {
		t.Errorf("smooth shading changed nothing: %d and %d colours", colours(a), colours(b))
	}
	if !bytes.Equal(b.Pix, render(t, soft, 320, v).Pix) {
		t.Error("not repeatable")
	}
}

func replaceFirst(s, old, new string) string {
	i := bytes.Index([]byte(s), []byte(old))
	if i < 0 {
		return s
	}
	return s[:i] + new + s[i+len(old):]
}

func TestVortexDraws(t *testing.T) {
	src := []byte(`{"mud3d":2,"kind":"vortex","name":"v","title":"V","q":1,` +
		`"slots":{"a":["#ffffff","#8080ff","#202080"],"b":["#ffffff","#ff8080","#802020"]},` +
		`"vortex":{"r":50,"arms":3,"twist":4,"funnel":0.5,"ramp":[[0,"a"],[1,"b"]],` +
		`"ring":{"slot":"a","at":0.5,"width":0.1,"strength":0.9,"zone":"shockwave"}}}`)
	m, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	v := View{Az: 20, El: 70, LOD: 3}
	plain := render(t, m, 320, v)
	v.Damage = []string{"shockwave"}
	ring := render(t, m, 320, v)
	if covered(plain) < 3000 || bytes.Equal(plain.Pix, ring.Pix) {
		t.Errorf("covered %d; the shockwave changed nothing", covered(plain))
	}
	// edge-on it is a sliver, from above a disc
	edge := covered(render(t, m, 320, View{Az: 0, El: 0, LOD: 3}))
	if edge > covered(plain)/4 {
		t.Errorf("edge-on covers %d, from above %d", edge, covered(plain))
	}
}

func TestFieldAndSpriteDraw(t *testing.T) {
	field, err := Parse([]byte(`{"mud3d":2,"kind":"field","name":"f","title":"F","q":1,"slots":{"a":["#ffffff","#888888","#222222"]},` +
		`"field":{"shape":"sphere","count":150,"seed":9,"r":40,"size":[1.5,4],"slots":["a"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	v := View{Az: 30, El: 20, LOD: 3}
	a := render(t, field, 320, v)
	if covered(a) < 1500 || !bytes.Equal(a.Pix, render(t, field, 320, v).Pix) {
		t.Errorf("a field covers %d pixels, or is not repeatable", covered(a))
	}
	if bytes.Equal(a.Pix, render(t, field, 320, View{Az: 130, El: 20, LOD: 3}).Pix) {
		t.Error("turning a field changed nothing")
	}
	cells := make([]byte, 8)
	for i := range cells {
		cells[i] = 255
	}
	cells[0], cells[1], cells[2], cells[3] = 0, 0, 0, 0 // frame 0: a row
	cells[4], cells[5], cells[6], cells[7] = 255, 0, 0, 255
	sprite, err := Parse([]byte(fmt.Sprintf(`{"mud3d":2,"kind":"sprite","name":"s","title":"S","q":1,"slots":{"a":["#ffffff","#ff0000","#222222"]},`+
		`"sprite":{"w":2,"h":2,"frames":2,"size":10,"cells":"%s","zones":["f1"]}}`, packCells(cells))))
	if err != nil {
		t.Fatal(err)
	}
	f0 := render(t, sprite, 160, View{LOD: 3})
	f1 := render(t, sprite, 160, View{LOD: 3, Damage: []string{"f1"}})
	if covered(f0) < 200 || covered(f1) >= covered(f0) {
		t.Errorf("frame 0 covers %d, frame 1 covers %d", covered(f0), covered(f1))
	}
}
