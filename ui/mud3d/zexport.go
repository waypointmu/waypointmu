// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"slices"
)

// A ZExport is a ZModel as flat arrays, for a renderer in another language: the Studio's WebGL viewer draws the same
// polygons with the same bands of light, so turning a model costs nothing in Go. Nothing here is drawn; it is the data.

// ZGlowExport is one light of the model.
type ZGlowExport struct {
	At     [3]float32 `json:"at"`
	R      float32    `json:"r"`
	Dir    [3]float32 `json:"dir"`
	Zone   int32      `json:"zone"`
	Colour string     `json:"colour"`
	RGB    [3]float32 `json:"rgb"` // when Colour is empty
}

// ZExport is the polygons of a model as arrays with three vertices to a triangle.
type ZExport struct {
	Name, Title      string
	Radius           float32
	Heading, Elev    float64
	SizeM            float64
	Zones, Palettes  []string
	Slots            []string
	Faces, Triangles int
	Smooth           bool // corner normals are real; else the face normal stands in for them

	Pos []float32 // x, y, z of each vertex
	CN  []float32 // the normal at each vertex (the face's own where the model has none)
	FN  []float32 // the face normal at each vertex: the back-face test
	Ids []int32   // face, part, slot, 0 at each vertex

	FaceN    []float32 // per face: normal x, y, z, and the cosine under which neighbours of its group meet as a crease
	FaceI    []int32   // per face: group, part, slot, 0
	PartZone []int32   // zone index of each part
	Glows    []ZGlowExport
}

// Export lays the model's triangles out vertex by vertex.
func (m *ZModel) Export() *ZExport {
	e := &ZExport{Name: m.Name, Title: m.Title, Radius: m.Radius, Heading: m.Heading, Elev: m.Elev, SizeM: m.SizeM,
		Zones: slices.Clone(m.Zones), Palettes: slices.Clone(m.Palettes), Slots: slices.Clone(m.slotName),
		Faces: m.Faces, Triangles: m.Triangles, Smooth: m.cn != nil, PartZone: slices.Clone(m.partZone)}
	nt := len(m.triFace)
	e.Pos, e.CN, e.FN = make([]float32, 0, 9*nt), make([]float32, 0, 9*nt), make([]float32, 0, 9*nt)
	e.Ids = make([]int32, 0, 12*nt)
	for t := range nt {
		f := m.triFace[t]
		fc := m.face[f]
		for k := range 3 {
			c := m.tri[3*t+k]
			v := m.cv[c]
			e.Pos = append(e.Pos, m.vx[v], m.vy[v], m.vz[v])
			if m.cn != nil {
				e.CN = append(e.CN, m.cn[3*c], m.cn[3*c+1], m.cn[3*c+2])
			} else {
				e.CN = append(e.CN, fc.n[0], fc.n[1], fc.n[2])
			}
			e.FN = append(e.FN, fc.n[0], fc.n[1], fc.n[2])
			e.Ids = append(e.Ids, f, fc.part, fc.slot, 0)
		}
	}
	for _, f := range m.face {
		e.FaceN = append(e.FaceN, f.n[0], f.n[1], f.n[2], f.cos)
		e.FaceI = append(e.FaceI, f.grp, f.part, f.slot, 0)
	}
	for _, g := range m.glows {
		e.Glows = append(e.Glows, ZGlowExport{At: g.at, R: g.r, Dir: g.dir, Zone: g.zone, Colour: g.col, RGB: g.rgb})
	}
	return e
}

// ZTables are the colours of a drawing in one palette: for each of the tables (slot s is table 2s, damaged 2s+1) the
// 17 bands of light as 0xAABBGGRR, the outline and crease colours, and the colour of each light.
type ZTables struct {
	Tabs     []uint32 `json:"tabs"` // 17 per table
	Rim      []uint32 `json:"rim"`
	Crease   []uint32 `json:"crease"`
	GlowRGB  [][3]float32
	Hurt     [3]float32 `json:"hurt"` // the colour of a damaged light
	Palette  string
	Outlines string
}

// ExportTables makes the colour tables of a palette ("" for the model's own) and outline colour.
func (m *ZModel) ExportTables(palette string, outline ZOutline) *ZTables {
	tabs, rim, crs := m.buildTables(ZOptions{Palette: palette, Outline: outline})
	t := &ZTables{Rim: rim, Crease: crs, Hurt: [3]float32{255, 42, 26}, Palette: palette}
	for _, row := range tabs {
		t.Tabs = append(t.Tabs, row[:]...)
	}
	pal := m.palette(palette)
	for _, g := range m.glows {
		c := g.rgb
		if g.col != "" {
			c = zGlowColour(g.col, pal)
		}
		t.GlowRGB = append(t.GlowRGB, [3]float32(c))
	}
	return t
}
