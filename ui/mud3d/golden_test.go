// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

// goldenViews are the pictures of the test models whose bytes are held in testdata/golden_solids.json. They were
// made before the globe existed: a model of version 1 must draw exactly as it did.
var goldenViews = []View{{Az: 0, El: 0, LOD: 1}, {Az: 35, El: 25, LOD: 2}, {Az: 90, El: 90, LOD: 3, Palette: "karath"}, {Az: 215, El: -20, LOD: 0}}

func goldenKeys(t *testing.T) map[string]string {
	out := map[string]string{}
	for _, name := range []string{"box.mud3d", "ship.mud3d"} {
		m, err := Parse(file(t, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []int{96, 320} {
			for _, v := range goldenViews {
				if v.Palette != "" && !m.knows(v.Palette) {
					v.Palette = ""
				}
				g := rasterise(m, v.Az, v.El, v.LOD, w, samples(w))
				sum := sha256.Sum256(encodePNG(paint(m, g, v)))
				out[fmt.Sprintf("%s/%d/%s", name, w, v.Key())] = hex.EncodeToString(sum[:8])
			}
		}
	}
	return out
}

func (m *Model) knows(p string) bool {
	_, ok := m.palettes[p]
	return ok
}

func TestGoldenSolids(t *testing.T) {
	got := goldenKeys(t)
	if os.Getenv("MUD3D_WRITE_GOLDEN") != "" {
		b, _ := json.MarshalIndent(got, "", " ")
		if err := os.WriteFile("testdata/golden_solids.json", append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	var want map[string]string
	if err := json.Unmarshal(file(t, "golden_solids.json"), &want); err != nil {
		t.Fatal(err)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %s, want %s: a model of version 1 draws differently", k, got[k], v)
		}
	}
	if len(want) != len(got) {
		t.Errorf("%d pictures, want %d", len(got), len(want))
	}
}
