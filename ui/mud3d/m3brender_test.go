// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"os"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg/m3b"
)

const m3bVectors = "/Users/rock/mush/plans/m3b-test-vectors/"

func openVector(t *testing.T, name string) *M3BModel {
	t.Helper()
	b, err := os.ReadFile(m3bVectors + name)
	if err != nil {
		t.Skip("no test vectors:", err)
	}
	f, err := m3b.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return OpenM3B(f)
}

func TestM3BRenderRecipe(t *testing.T) {
	m := openVector(t, "solid-intrepid.m3b")
	res, err := m.Render(M3BRequest{W: 200, H: 150, Heading: 38, Elevation: 22, Level: -1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Way.Style != "recipe" || res.Image == nil || res.Way.Level != 1 {
		t.Fatalf("way %+v, image %v", res.Way, res.Image != nil)
	}
	if res.Alt == "" {
		t.Error("no alt text")
	}
}

func TestM3BRenderFallsDownTheLadder(t *testing.T) {
	m := openVector(t, "solid-intrepid.m3b")
	res, err := m.Render(M3BRequest{Heading: 90, Caps: &m3b.Caps{Views: true, Text: true}})
	if err != nil || res.Way.Style != "views" || res.ArtView != "side" || len(res.Art) == 0 {
		t.Fatalf("views: %+v %v", res.Way, err)
	}
	res, err = m.Render(M3BRequest{Caps: &m3b.Caps{Text: true}})
	if err != nil || res.Way.Style != "text" || len(res.Thumbnail) == 0 {
		t.Fatalf("text: %+v %v", res.Way, err)
	}
}

// A planet from the shared vectors is drawn through the body renderer: at least a fifth of a 128x128 picture is not the
// background.
func TestM3BRenderPlanet(t *testing.T) {
	m := openVector(t, "planet-class-m.m3b")
	res, err := m.Render(M3BRequest{W: 128, H: 128, Level: -1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Way.Style != "recipe" || res.Image == nil {
		t.Fatalf("way %+v, image %v", res.Way, res.Image != nil)
	}
	n := 0
	img := res.Image
	for y := 0; y < img.Rect.Dy(); y++ {
		for x := 0; x < img.Rect.Dx(); x++ {
			i := img.PixOffset(x, y)
			if img.Pix[i] != 0 || img.Pix[i+1] != 0 || img.Pix[i+2] != 0 {
				n++
			}
		}
	}
	if total := img.Rect.Dx() * img.Rect.Dy(); n*5 < total {
		t.Fatalf("%d of %d pixels differ from the background: want at least a fifth", n, total)
	}
}

// A damaged vector is refused with the container's error, never a picture.
func TestM3BCorruptIsRefused(t *testing.T) {
	b, err := os.ReadFile(m3bVectors + "corrupt-bad-magic.m3b")
	if err != nil {
		t.Skip("no test vectors:", err)
	}
	_, err = m3b.Parse(b)
	if err == nil || !strings.HasPrefix(err.Error(), "m3b: ") {
		t.Fatalf("corrupt file: %v, want an m3b: error", err)
	}
}

// The planet's painted maps are read from the file and wrapped on the body: the picture differs from the recipe alone.
func TestM3BPlanetMapsChangeThePicture(t *testing.T) {
	m := openVector(t, "planet-class-m.m3b")
	withMaps, err := m.renderBodyWith(M3BRequest{W: 128, H: 128, Level: -1}, true)
	if err != nil {
		t.Fatal(err)
	}
	recipeOnly, err := m.renderBodyWith(M3BRequest{W: 128, H: 128, Level: -1}, false)
	if err != nil {
		t.Fatal(err)
	}
	diff := 0
	for i := range withMaps.Pix {
		if withMaps.Pix[i] != recipeOnly.Pix[i] {
			diff++
		}
	}
	if diff*100 < len(withMaps.Pix)*5 {
		t.Fatalf("the maps change %d of %d bytes: want at least 5%%", diff, len(withMaps.Pix))
	}
	if m.doc.Body.Maps.Albedo == "" {
		t.Fatal("the recipe names no albedo map")
	}
}
