// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

// What a mud3d node asks for, rounded: the rule cairn has (testdata/behaviour.json "quantise"),
// so that a change that rounds to the same view costs nothing.

import (
	"math"
	"slices"
	"strconv"
	"strings"

	m3 "github.com/waypointmu/gmcpkg/mud3d"
)

// View is one drawing of a model: whole degrees, a level of detail, a palette and damaged zones.
type View struct {
	Az, El, LOD int
	Palette     string
	Damage      []string // sorted
}

// Key is the view as text, the part of a cache key that follows the model's.
func (v View) Key() string {
	return strconv.Itoa(v.Az) + "|" + strconv.Itoa(v.El) + "|" + strconv.Itoa(v.LOD) + "|" + v.Palette + "|" + strings.Join(v.Damage, ",")
}

// The levels of detail: from this width in pixels, and the step angles are rounded to.
var (
	levelFrom = [4]float64{0, 96, 200, 420}
	levelStep = [4]float64{15, 10, 5, 5}
)

func finite(v any, def float64) (float64, bool) {
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return def, false
		}
		n = f
	default:
		return def, false
	}
	if math.IsNaN(n) || n > 1e9 || n < -1e9 {
		return def, false
	}
	return n, true
}

// Quantise rounds a node's props: heading, elevation, pixels (cairn calls it size), palette,
// damage, and lod and step, which override what the width chooses.
func Quantise(heading, elevation, pixels, palette, damage, lodProp, stepProp any) View {
	var v View
	if l, ok := finite(lodProp, 0); ok {
		v.LOD = int(max(0, min(3, math.Floor(l))))
	} else {
		size, _ := finite(pixels, 320)
		for i := 1; i < 4; i++ {
			if size >= levelFrom[i] {
				v.LOD = i
			}
		}
	}
	step := levelStep[v.LOD]
	if s, ok := finite(stepProp, 0); ok {
		step = max(1, min(45, math.Floor(s)))
	}
	h, _ := finite(heading, 35)
	h -= math.Floor(h/360) * 360
	az := math.Floor(h/step+0.5) * step
	v.Az = int(az - math.Floor(az/360)*360)
	e, _ := finite(elevation, 28)
	el := math.Floor(max(-90, min(90, e))/step+0.5) * step
	v.El = int(max(-90, min(90, el)))
	if s, ok := palette.(string); ok && m3.IsName(s) {
		v.Palette = s
	}
	add := func(s string) {
		if m3.IsName(s) && !slices.Contains(v.Damage, s) && len(v.Damage) < 64 {
			v.Damage = append(v.Damage, s)
		}
	}
	switch l := damage.(type) {
	case []any:
		for _, x := range l {
			if s, ok := x.(string); ok {
				add(s)
			}
		}
	case []string:
		for _, s := range l {
			add(s)
		}
	}
	slices.Sort(v.Damage)
	return v
}

// known drops the palette and zones the model does not have, so that views that look the same
// are one drawing.
func (m *Model) known(v View) View {
	if _, ok := m.palettes[v.Palette]; !ok {
		v.Palette = ""
	}
	var d []string
	for _, z := range v.Damage {
		if _, ok := slices.BinarySearch(m.Zones, z); ok {
			d = append(d, z)
		}
	}
	v.Damage = d
	return v
}

// HostView is what this renderer draws for a node. It is fast enough not to need cairn's rounding
// or its size-based levels of detail, both of which show: every ship is drawn in full detail (see
// samples) at the angle asked, to the degree. A node that sets lod or step gets just that.
func HostView(heading, elevation, palette, damage, lod, step any) View {
	if _, ok := finite(lod, 0); !ok {
		lod = float64(3)
	}
	if _, ok := finite(step, 0); !ok {
		step = float64(1)
	}
	return Quantise(heading, elevation, nil, palette, damage, lod, step)
}
