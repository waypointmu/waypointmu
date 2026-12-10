// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"os"
	"testing"

	m3e "github.com/waypointmu/gmcpkg/mud3de"
)

// Layers reads back the face and band of every pixel of a drawing, and agrees with the picture about what is drawn.
func TestZLayers(t *testing.T) {
	b, err := os.ReadFile("../../../gmcpkg/mud3de/testdata/dderidex.mud3de")
	if err != nil {
		t.Skip("no .mud3de test model: ", err)
	}
	d, err := m3e.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	mesh, err := d.Tessellate(1)
	if err != nil {
		t.Fatal(err)
	}
	z := ZFromMesh(mesh)
	r := NewZRenderer(z)
	l := r.Layers(ZOptions{W: 200, H: 150, Az: 38, El: 22, Workers: 1})
	if l.W != 200 || l.H != 150 || len(l.Face) != 200*150 {
		t.Fatalf("size %d x %d, %d pixels", l.W, l.H, len(l.Face))
	}
	zone, slot := z.FaceZoneSlot()
	n := 0
	for i, f := range l.Face {
		drawn := l.Image.NRGBAAt(i%200, i/200).A > 0
		if f >= 0 && !drawn { // a pixel with no face may still hold a light
			t.Fatalf("pixel %d: face %d but nothing drawn", i, f)
		}
		if f >= 0 {
			n++
			if int(zone[f]) >= len(z.Zones) || int(slot[f]) >= len(z.SlotNames()) || l.Band[i] > 16 {
				t.Fatalf("pixel %d: zone %d slot %d band %d", i, zone[f], slot[f], l.Band[i])
			}
		}
	}
	if n < 500 {
		t.Errorf("only %d pixels are drawn", n)
	}
}
