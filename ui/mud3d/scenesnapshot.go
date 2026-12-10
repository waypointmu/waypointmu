// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"fmt"
	"math"
)

// Snapshot is what a host needs to draw a scene: each placement with what to draw there and from which side the
// viewer sees it, so a host does no placement or attitude maths of its own.

// SnapItem is one placed contact or marker.
type SnapItem struct {
	Placed
	Model, BodyKind, BodyRecipe, Palette string
	Damage                               []string
	SizeM, DistanceM                     float64
	// ViewAz and ViewEl are the side of the model the viewer sees, in the model viewer's camera angles (the model's
	// x forward, y starboard, z up). Roll turns the picture clockwise so the model's up stands as it does on the screen.
	ViewAz, ViewEl, Roll float64
}

// Snapshot places a scene on a w by h picture. The second result is the horizontal field drawn (after magnification).
func (st *SceneStore) Snapshot(id string, w, h int) ([]SnapItem, float64, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.m[id]
	if !ok {
		return nil, 0, fmt.Errorf("scene: no scene %q", id)
	}
	right, up, _ := s.viewBasis()
	var out []SnapItem
	for _, p := range s.Place(w, h) {
		it := SnapItem{Placed: p}
		if c := s.Contacts[p.Key]; c != nil {
			it.Model, it.BodyKind, it.BodyRecipe, it.Palette, it.Damage = c.Model, c.BodyKind, c.BodyRecipe, c.Palette, c.Damage
			it.SizeM, it.DistanceM = c.SizeM, c.DistanceM
			heading := p.Heading
			if math.IsNaN(heading) {
				heading = c.Bearing + 135 // no attitude: a three-quarter view
			}
			nose, star, top := basis(CamOwn{Bearing: heading, Mark: c.MarkAngle, Roll: c.Roll})
			d := dirOf(c.Bearing, c.Mark)
			v := [3]float64{-d[0], -d[1], -d[2]}
			it.ViewAz = deg(math.Atan2(dot3(v, star), dot3(v, nose)))
			it.ViewEl = deg(math.Asin(math.Max(-1, math.Min(1, dot3(v, top)))))
			if x, y := dot3(top, right), dot3(top, up); math.Hypot(x, y) > 0.1 {
				it.Roll = deg(math.Atan2(x, y))
			}
		} else if m := s.Markers[p.Key]; m != nil {
			it.DistanceM = m.DistanceM
		}
		out = append(out, it)
	}
	return out, s.effectiveFov(), nil
}
