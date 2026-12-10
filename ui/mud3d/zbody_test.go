package mud3d

import (
	"crypto/sha256"
	"fmt"
	"image"
	"testing"

	"github.com/waypointmu/gmcpkg/mud3de"
)

const testPlanet = `{"mud3de":1,"kind":"planet","name":"t","planet":{"seed":7,"tilt":14,"incl":18,
"terrain":{"freq":2,"oct":6,"sea":0.5,"moist":2.4},"water":["#06224f","#2f7fc4"],
"land":[[0,"#2f6b2c"],[0.6,"#7a8a45"],[1,"#e8e4dc"]],"clouds":{"cover":0.4,"freq":2.4,"oct":5,"shadow":0.5},
"atmo":{"color":"#79b2ff","thick":0.1,"scatter":0.9,"haze":0.2},"lights":{"color":"#ffd48a","density":0.4}}}`

func testBody(t *testing.T) *mud3de.Body {
	d, err := mud3de.Parse([]byte(testPlanet))
	if err != nil {
		t.Fatal(err)
	}
	return d.Body
}

func renderTest(b *mud3de.Body, maps *BodyMaps) *image.NRGBA {
	v := NewBodyView(b, [3]float32{-0.55, 0.35, -0.76}, 0, 0, 0)
	v.Maps = maps
	return RenderBody(b, v, BodyPicture{W: 96, H: 96, Zoom: 1, AA: false, Workers: 1, BG: [3]uint8{5, 8, 15}})
}

func TestBodyRenderDeterministicAndGolden(t *testing.T) {
	b := testBody(t)
	a, c := renderTest(b, nil), renderTest(b, nil)
	ha, hc := fmt.Sprintf("%x", sha256.Sum256(a.Pix)), fmt.Sprintf("%x", sha256.Sum256(c.Pix))
	if ha != hc {
		t.Fatal("two renders of the same body differ")
	}
	const golden = "bb497908e9e01731"
	if ha[:16] != golden {
		t.Errorf("golden hash is %s", ha[:16])
	}
	if p := a.NRGBAAt(48, 48); p.R == 5 && p.G == 8 && p.B == 15 {
		t.Errorf("the middle of the planet is the background: %v", p)
	}
	if p := a.NRGBAAt(1, 1); p.R != 5 || p.G != 8 || p.B != 15 {
		t.Errorf("the corner is not the background: %v", p)
	}
}

// the baked maps wrapped on the body should look like the recipe worked out per pixel
func TestBodyTextureMatchesRecipe(t *testing.T) {
	b := testBody(t)
	m := BakeBody(b, BakeOptions{W: 512})
	maps := NewBodyMaps(m.Albedo, m.Clouds, m.Lights, m.Height)
	r, x := renderTest(b, nil), renderTest(b, maps)
	var sum, n float64
	for i := 0; i < len(r.Pix); i += 4 {
		for k := 0; k < 3; k++ {
			d := float64(r.Pix[i+k]) - float64(x.Pix[i+k])
			if d < 0 {
				d = -d
			}
			sum += d
			n++
		}
	}
	if mean := sum / n; mean > 12 {
		t.Errorf("the baked maps differ from the recipe by %.1f levels on average", mean)
	}
}
