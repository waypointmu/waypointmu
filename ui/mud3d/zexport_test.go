// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"reflect"
	"testing"
)

// The export lays the triangles out vertex by vertex: sizes agree, and it is the same every time.
func TestZExportSizesAndDeterminism(t *testing.T) {
	z := loadZ(t, 1)
	a, b := z.Export(), z.Export()
	if !reflect.DeepEqual(a, b) {
		t.Fatal("two exports of one model differ")
	}
	nv := 3 * a.Triangles
	if len(a.Pos) != 3*nv || len(a.CN) != 3*nv || len(a.FN) != 3*nv || len(a.Ids) != 4*nv {
		t.Fatalf("sizes: pos %d cn %d fn %d ids %d for %d vertices", len(a.Pos), len(a.CN), len(a.FN), len(a.Ids), nv)
	}
	if len(a.FaceN) != 4*a.Faces || len(a.FaceI) != 4*a.Faces {
		t.Fatalf("face arrays: %d %d for %d faces", len(a.FaceN), len(a.FaceI), a.Faces)
	}
	tb := z.ExportTables("", OutlineLight)
	if len(tb.Tabs) != 17*len(tb.Rim) || len(tb.Rim) != len(tb.Crease) || len(tb.Rim) != 2*len(a.Slots) {
		t.Fatalf("tables: %d bands, %d rims, %d creases, %d slots", len(tb.Tabs), len(tb.Rim), len(tb.Crease), len(a.Slots))
	}
	if len(tb.GlowRGB) != len(a.Glows) {
		t.Fatalf("glow colours %d for %d glows", len(tb.GlowRGB), len(a.Glows))
	}
}
