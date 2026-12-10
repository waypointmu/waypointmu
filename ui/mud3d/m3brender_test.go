// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"os"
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

func TestM3BRenderBodyFallsToText(t *testing.T) {
	m := openVector(t, "planet-class-m.m3b")
	res, err := m.Render(M3BRequest{W: 100, H: 100})
	if err != nil || res.Way.Style != "text" {
		t.Fatalf("a planet has no views here: %+v %v", res.Way, err)
	}
}
