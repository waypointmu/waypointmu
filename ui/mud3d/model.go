// SPDX-License-Identifier: GPL-3.0-or-later

// Package mud3d is the client's renderer of 3D models: the host renderer of cairn.mud3d
// (cairn-lua docs/mud3d.md, "Host ABI"). Models are read by github.com/waypointmu/gmcpkg/mud3d
// (.m3b, or .mud3d for a folder under development), which checks and bounds them; this package
// holds one copy of each for the whole client, and draws them as bitmaps off the engine loop.
// Experimental: neither file form is part of the package standard.
package mud3d

import (
	"errors"
	"math"
	"slices"

	m3 "github.com/waypointmu/gmcpkg/mud3d"
)

// MaxBytes is the largest model file taken.
const MaxBytes = m3.MaxBytes

type rgb [3]float32

func colour(c m3.Colour) rgb { return rgb{float32(c[0]), float32(c[1]), float32(c[2])} }

// ramp is a colour slot: highlight, mid, shadow, and the colour of its lines.
type ramp struct {
	c   [3]rgb
	rim rgb
}

func toRamp(r m3.Ramp) ramp {
	return ramp{c: [3]rgb{colour(r[0]), colour(r[1]), colour(r[2])}, rim: colour(r[3])}
}

type glowColour struct {
	c    rgb
	name string // taken from the palette in use
}

type glow struct {
	radius float32
	colour glowColour
}

type paletteEntry struct {
	ramp   *ramp
	colour glowColour
}

// Model is a model laid out for drawing: flat arrays, never written to again.
type Model struct {
	Name, Title    string
	Faces          int
	Vertices       int
	Zones          []string // sorted
	Palettes       []string // sorted
	Heading, Elev  float64  // the view the file suggests
	radius, aspect float64
	lineWidth      float64
	haloR          float64     // 0: not a globe
	globe          *globeData  // a ball drawn from a grid, or nil
	sprite         *spriteData // a bitmap facing the viewer, or nil
	field          *fieldData  // many rocks scattered from a seed, or nil
	vortex         *vortexData // a swirling disc drawn from parameters, or nil
	smoothFace     []bool      // faces shaded smoothly (version 2 shading), or nil
	cornerN        []float32   // the smoothed normal of each corner of a smooth face, three each
	cornerNb       []int32     // the face across the edge that starts at each corner of a smooth face, -1 none
	cornerCrease   []bool      // that edge is sharper than creaseLine, so it is drawn
	Kind           string
	halo           rgb

	vx, vy, vz []float32
	normals    []float32 // three each
	slots      []ramp
	slotNames  []string
	palettes   map[string]map[string]paletteEntry
	faction    string
	glows      []glow

	fk           []uint8  // corners of a face; 0 is a glow
	fslot        []uint16 // colour slot, or the glow
	fzone        []uint16
	fn           []uint16
	fat          []int32 // first corner
	corner       []uint16
	code         []int16 // edge codes
	first, count []int32 // the BSP tree; -1 is none
	plane        []int32
	front, back  []int32
}

// size is what a model holds in memory, near enough.
func (m *Model) size() int {
	return 12*len(m.vx) + 4*len(m.normals) + 11*len(m.fk) + 4*len(m.corner) + 20*len(m.first) + 32*len(m.glows) + 64*len(m.slots) + 2048
}

// Parse reads a model in either form. Every error starts "mud3d:".
func Parse(b []byte) (*Model, error) {
	src, err := m3.Read(b)
	if err != nil {
		return nil, err
	}
	return prepare(src)
}

func prepare(src *m3.Model) (m *Model, err error) {
	defer func() { // the reader checked it; a fault of ours must still not take the client down
		if recover() != nil {
			m, err = nil, errors.New("mud3d: the model cannot be read")
		}
	}()
	nv, nf, nt := len(src.Vertices)/3, len(src.Faces), len(src.Tree)
	m = &Model{Name: src.Name, Title: src.Title, Faces: nf, Vertices: nv, Zones: src.Zones, Palettes: src.PaletteNames(),
		Heading: src.Heading, Elev: src.Elevation, faction: src.Faction, palettes: map[string]map[string]paletteEntry{}}
	m.vx, m.vy, m.vz = make([]float32, nv), make([]float32, nv), make([]float32, nv)
	var mx, my, mz float64
	for i := range nv {
		x := float64(src.Vertices[3*i]) / src.Q
		y := float64(src.Vertices[3*i+1]) / src.Q
		z := float64(src.Vertices[3*i+2]) / src.Q
		m.vx[i], m.vy[i], m.vz[i] = float32(x), float32(y), float32(z)
		mx, my, mz = max(mx, math.Abs(x)), max(my, math.Abs(y)), max(mz, math.Abs(z))
	}
	m.normals = make([]float32, len(src.Normals))
	for i, v := range src.Normals {
		m.normals[i] = float32(v) / 1000
	}
	for _, s := range src.Slots {
		m.slots = append(m.slots, toRamp(s.Ramp))
		m.slotNames = append(m.slotNames, s.Name)
	}
	for _, p := range src.Palettes {
		out := map[string]paletteEntry{}
		for _, e := range p.Entries {
			if e.Ramp != nil {
				r := toRamp(*e.Ramp)
				out[e.Name] = paletteEntry{ramp: &r}
			} else {
				out[e.Name] = paletteEntry{colour: glowColour{colour(e.Colour.Colour), e.Colour.Ref}}
			}
		}
		m.palettes[p.Name] = out
	}
	for _, g := range src.Glows {
		m.glows = append(m.glows, glow{g.Radius, glowColour{colour(g.Colour.Colour), g.Colour.Ref}})
	}
	m.fk, m.fslot, m.fzone, m.fn, m.fat = make([]uint8, nf), make([]uint16, nf), make([]uint16, nf), make([]uint16, nf), make([]int32, nf)
	for i, f := range src.Faces {
		m.fk[i], m.fslot[i], m.fzone[i], m.fn[i], m.fat[i] = f.K, f.Slot, f.Zone, f.Normal, f.First
	}
	m.corner, m.code = src.Corners, src.Codes

	// the tree from its preorder form
	m.first, m.count, m.plane = make([]int32, nt), make([]int32, nt), make([]int32, nt)
	m.front, m.back = make([]int32, nt), make([]int32, nt)
	var waiting []int // i+1 for a front child, -(i+1) for a back one
	face := 0
	for i, n := range src.Tree {
		if i > 0 {
			slot := waiting[len(waiting)-1]
			waiting = waiting[:len(waiting)-1]
			if slot > 0 {
				m.front[slot-1] = int32(i)
			} else {
				m.back[-slot-1] = int32(i)
			}
		}
		items := int(n.Items)
		m.first[i], m.count[i], m.plane[i], m.front[i], m.back[i] = int32(face), int32(max(0, items)), -1, -1, -1
		face += max(0, items)
		if items < 0 {
			m.plane[i] = int32(-items - 1)
		} else if n.Children > 0 && items > 0 && m.fk[m.first[i]] > 0 {
			m.plane[i] = int32(m.fn[m.first[i]])
		}
		if n.Children&2 != 0 {
			waiting = append(waiting, -(i + 1))
		}
		if n.Children&1 != 0 {
			waiting = append(waiting, i+1)
		}
	}

	m.Kind = src.Kind
	if src.Shading != nil {
		smoothNormals(m, src)
	}
	m.globe = newGlobe(src.Globe)
	m.vortex = newVortex(src.Vortex)
	m.field = newField(src.Field)
	m.sprite = newSprite(src.Sprite)
	m.radius = src.Radius
	if m.radius == 0 {
		m.radius = math.Sqrt(mx*mx + my*my + mz*mz)
		if m.globe != nil {
			m.radius = max(m.radius, m.globe.extent())
		}
		if m.vortex != nil {
			m.radius = max(m.radius, m.vortex.r)
		}
		if m.field != nil {
			m.radius = max(m.radius, m.field.r*1.05)
		}
		if m.sprite != nil {
			m.radius = max(m.radius, m.sprite.size*0.5*math.Max(1, float64(m.sprite.h)/float64(m.sprite.w)))
		}
	}
	if m.radius == 0 {
		m.radius = 1
	}
	// long flat ships may use a wide frame's width; round or tall things must fit its height
	m.aspect = 1
	if nv == 0 {
		// a globe alone: round, so the frame is as high as it is wide
	} else if !(min(mx, my) > 0.75*m.radius || mz > 0.5*m.radius) {
		m.aspect = min(1.5, max(1, m.radius/max(min(mx, my), mz*1.3, 1)))
	}
	m.lineWidth = src.LineWidth
	if m.lineWidth == 0 {
		m.lineWidth = 0.8
	}
	if src.Halo != nil {
		m.haloR, m.halo = src.Halo.Radius, colour(src.Halo.Colour)
	}
	m.Zones = slices.Clone(m.Zones)
	return m, nil
}

// creaseLine is the angle in degrees past which an edge between two faces of a smooth surface is drawn as a line.
const creaseLine = 35

// smoothNormals gives each corner of a face in a smooth zone the average normal of the faces of its zone that meet at
// its vertex within the crease angle of the face's own normal, so a rounded surface shades without facets.
func smoothNormals(m *Model, src *m3.Model) {
	nf := len(src.Faces)
	byVertex := map[uint16][]int32{}
	for f, face := range src.Faces {
		if face.K == 0 {
			continue
		}
		for j := range int(face.K) {
			v := src.Corners[int(face.First)+j]
			byVertex[v] = append(byVertex[v], int32(f))
		}
	}
	cos := math.Cos(src.Shading.Crease * math.Pi / 180)
	m.smoothFace = make([]bool, nf)
	m.cornerN = make([]float32, 3*len(src.Corners))
	m.cornerNb = make([]int32, len(src.Corners))
	m.cornerCrease = make([]bool, len(src.Corners))
	type edge struct{ a, b uint16 }
	byEdge := map[edge][]int32{}
	for f, face := range src.Faces {
		k := int(face.K)
		for j := range k {
			a, b := src.Corners[int(face.First)+j], src.Corners[int(face.First)+(j+1)%k]
			byEdge[edge{min(a, b), max(a, b)}] = append(byEdge[edge{min(a, b), max(a, b)}], int32(f))
		}
	}
	lineCos := math.Cos(creaseLine * math.Pi / 180)
	nrm := func(f int) [3]float64 {
		n := src.Faces[f].Normal
		return [3]float64{float64(src.Normals[3*n]) / 1000, float64(src.Normals[3*n+1]) / 1000, float64(src.Normals[3*n+2]) / 1000}
	}
	for f, face := range src.Faces {
		if face.K == 0 || !src.SmoothZone(int(face.Zone)) {
			continue
		}
		m.smoothFace[f] = true
		own := nrm(f)
		for j := range int(face.K) {
			at := int(face.First) + j
			a, b := src.Corners[at], src.Corners[int(face.First)+(j+1)%int(face.K)]
			m.cornerNb[at] = -1
			for _, g := range byEdge[edge{min(a, b), max(a, b)}] {
				if int(g) != f && src.Faces[g].K > 0 {
					m.cornerNb[at] = g
					n := nrm(int(g))
					m.cornerCrease[at] = n[0]*own[0]+n[1]*own[1]+n[2]*own[2] < lineCos
					break
				}
			}
			// an edge with no face across it is not drawn: loft seams and part ends are open edges, and they are not creases
		}
		for j := range int(face.K) {
			at := int(face.First) + j
			var sum [3]float64
			for _, g := range byVertex[src.Corners[at]] {
				if src.Faces[g].Zone != face.Zone {
					continue
				}
				n := nrm(int(g))
				if n[0]*own[0]+n[1]*own[1]+n[2]*own[2] >= cos {
					sum[0], sum[1], sum[2] = sum[0]+n[0], sum[1]+n[1], sum[2]+n[2]
				}
			}
			l := math.Sqrt(sum[0]*sum[0] + sum[1]*sum[1] + sum[2]*sum[2])
			if l == 0 {
				sum, l = own, 1
			}
			m.cornerN[3*at], m.cornerN[3*at+1], m.cornerN[3*at+2] = float32(sum[0]/l), float32(sum[1]/l), float32(sum[2]/l)
		}
	}
}
