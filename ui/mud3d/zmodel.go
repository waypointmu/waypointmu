// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"math"
	"slices"
	"sync"

	m3e "github.com/waypointmu/gmcpkg/mud3de"
)

// A ZModel is a model as polygons for the depth-buffer renderer (zbuf.go): no draw order, no stored edge data. It
// comes from a .mud3de file (gmcpkg/mud3de tessellates it) or from a version 1 model (its faces, which the cutting
// for a draw order has split, draw correctly all the same).

type zface struct {
	n         [3]float32
	part, grp int32
	slot      int32
	cos       float32 // faces of one group meet as a crease when their normals are less alike than this
}

type zglow struct {
	at   [3]float32
	r    float32
	dir  [3]float32
	zone int32
	col  string // #rrggbb or @name
	rgb  rgb    // when col is empty
}

// ZModel is immutable after construction; renderers share it.
type ZModel struct {
	Name, Title string
	Radius      float32
	Heading     float64
	Elev        float64
	SizeM       float64
	Faces       int // polygons
	Triangles   int
	Zones       []string // sorted
	Palettes    []string // sorted
	Level       int      // level of detail of a .mud3de model, else 0

	vx, vy, vz []float32
	cv         []int32
	cn         []float32 // three per corner; nil for flat shading everywhere
	tri        []int32   // three corners each
	triFace    []int32
	face       []zface
	partZone   []int32 // part -> zone index
	slotName   []string
	glows      []zglow

	rampsFor func(palette string) (ramps []ramp, glow map[string]rgb)
	mu       sync.Mutex
	cache    map[string]*zpal
}

type zpal struct {
	ramps []ramp
	glow  map[string]rgb
}

func (m *ZModel) palette(name string) *zpal {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.cache[name]; ok {
		return p
	}
	r, g := m.rampsFor(name)
	p := &zpal{r, g}
	if m.cache == nil {
		m.cache = map[string]*zpal{}
	}
	m.cache[name] = p
	return p
}

func rgbOf(c m3e.Colour) rgb { return rgb{float32(c[0]), float32(c[1]), float32(c[2])} }

func rampOfM(r m3e.Ramp) ramp {
	return ramp{c: [3]rgb{rgbOf(r[0]), rgbOf(r[1]), rgbOf(r[2])}, rim: rgbOf(r[3])}
}

// ZFromMesh prepares a tessellated .mud3de model.
func ZFromMesh(src *m3e.Mesh) *ZModel {
	m := &ZModel{Name: src.Name, Title: src.Title, Radius: max(src.Radius, 1e-3), Heading: src.View[0], Elev: src.View[1], SizeM: src.SizeM,
		Faces: len(src.Faces), Zones: slices.Clone(src.Zones), Level: src.Level,
		vx: src.X, vy: src.Y, vz: src.Z, cv: src.Corners}
	m.cn = make([]float32, 3*len(src.CornerN))
	for i, n := range src.CornerN {
		m.cn[3*i], m.cn[3*i+1], m.cn[3*i+2] = n[0], n[1], n[2]
	}
	for _, f := range src.Faces {
		m.face = append(m.face, zface{n: f.N, part: f.Part, grp: f.Grp, slot: f.Slot, cos: src.Parts[f.Grp].Crease})
		for j := int32(1); j+1 < f.Count; j++ {
			m.tri = append(m.tri, f.First, f.First+j, f.First+j+1)
			m.triFace = append(m.triFace, int32(len(m.face)-1))
		}
	}
	m.Triangles = len(m.triFace)
	for _, p := range src.Parts {
		z, _ := slices.BinarySearch(m.Zones, p.Zone)
		m.partZone = append(m.partZone, int32(z))
	}
	for _, s := range src.Slots {
		m.slotName = append(m.slotName, s.Name)
	}
	for _, g := range src.Glows {
		m.glows = append(m.glows, zglow{at: g.At, r: g.Radius, dir: g.Dir, zone: m.partZone[g.Part], col: g.Colour})
	}
	m.Palettes = src.PaletteNamesOf()
	faction := src.Faction
	m.rampsFor = func(name string) ([]ramp, map[string]rgb) {
		if name == "" {
			name = faction
		}
		ramps := make([]ramp, len(src.Slots))
		for i := range src.Slots {
			ramps[i] = rampOfM(src.RampOf(int32(i), name))
		}
		glow := map[string]rgb{}
		for _, f := range []string{faction, name} {
			if p := src.Palette[f]; p != nil {
				for k, c := range p.Colours {
					glow[k] = rgbOf(c)
				}
			}
		}
		return ramps, glow
	}
	return m
}

// ZFromModel prepares a version 1 or 2 model: its polygons, in whatever order its tree lists them.
func ZFromModel(src *Model) *ZModel {
	m := &ZModel{Name: src.Name, Title: src.Title, Radius: float32(max(src.radius, 1e-3)), Heading: src.Heading, Elev: src.Elev,
		Zones: slices.Clone(src.Zones), Palettes: slices.Clone(src.Palettes), vx: src.vx, vy: src.vy, vz: src.vz}
	cos46 := float32(math.Cos(46 * math.Pi / 180))
	partOf := map[uint16]int32{}
	for f := range src.fk {
		k := int(src.fk[f])
		if k == 0 { // a glow: its vertex is the one corner
			v := src.corner[src.fat[f]]
			n := src.fn[f]
			g := src.glows[min(int(src.fslot[f]), len(src.glows)-1)]
			m.glows = append(m.glows, zglow{at: [3]float32{src.vx[v], src.vy[v], src.vz[v]}, r: float32(g.radius),
				dir: [3]float32{src.normals[3*n], src.normals[3*n+1], src.normals[3*n+2]}, zone: int32(src.fzone[f]), col: g.colour.name, rgb: g.colour.c})
			continue
		}
		if k < 3 {
			continue
		}
		n := src.fn[f]
		fi := int32(len(m.face))
		part := int32(src.fzone[f])
		partOf[src.fzone[f]] = part
		m.face = append(m.face, zface{n: [3]float32{src.normals[3*n], src.normals[3*n+1], src.normals[3*n+2]}, part: part, grp: part, slot: int32(src.fslot[f]), cos: cos46})
		first := int32(len(m.cv))
		for j := range k {
			c := int(src.fat[f]) + j
			m.cv = append(m.cv, int32(src.corner[c]))
			if src.smoothFace != nil {
				var cn [3]float32
				if src.smoothFace[f] {
					cn = [3]float32{src.cornerN[3*c], src.cornerN[3*c+1], src.cornerN[3*c+2]}
				} else {
					cn = m.face[fi].n
				}
				m.cn = append(m.cn, cn[0], cn[1], cn[2])
			}
		}
		for j := int32(1); j+1 < int32(k); j++ {
			m.tri = append(m.tri, first, first+j, first+j+1)
			m.triFace = append(m.triFace, fi)
		}
	}
	m.Faces, m.Triangles = len(m.face), len(m.triFace)
	m.partZone = make([]int32, len(m.Zones))
	for i := range m.partZone {
		m.partZone[i] = int32(i)
	}
	m.slotName = src.slotNames
	m.rampsFor = func(name string) ([]ramp, map[string]rgb) {
		ramps := slices.Clone(src.slots)
		pal, own := src.palettes[name], src.palettes[src.faction]
		glow := map[string]rgb{}
		for _, p := range []map[string]paletteEntry{own, pal} {
			for k, e := range p {
				if e.ramp == nil && e.colour.name == "" {
					glow[k] = e.colour.c
				}
			}
		}
		for i, s := range src.slotNames {
			if e, ok := pal[s]; ok && e.ramp != nil {
				ramps[i] = *e.ramp
			}
		}
		return ramps, glow
	}
	return m
}
