// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"fmt"
	"math"
	"sort"
)

// The 3D viewscreen's scene state (SCENE.md): what a pack feeds in, and where each contact falls on the picture. The
// placement is the engine's and is done in float64, camera-relative, before anything is rounded: a contact 1e11 metres
// away at a magnification of 1e6 keeps its place. A host draws what Place returns.

// Limits, so a pack cannot make the engine do unbounded work.
const (
	MaxContacts = 256
	MaxMarkers  = 64
	MaxLabelLen = 256
)

// Contact is a ship, station or body seen from own: where it is, and what it looks like. Bearing and Mark are absolute
// (the direction to it), degrees; DistanceM is centre to centre in metres. SizeM is its diameter; 0 is generic by band.
type SceneContact struct {
	Model                     string // a path, when a model is drawn; empty for a body or a marker
	BodyKind, BodyRecipe      string // planet or star, with its recipe path
	Bearing, Mark             float64
	DistanceM                 float64
	SizeM                     float64
	Heading, MarkAngle, Roll  float64
	HasHeading                bool
	FacingBearing, FacingMark float64 // tracked contacts: the face the contact presents, degrees
	HasFacing                 bool
	Palette                   string
	Damage                    []string
	Kind, Class, Faction      string // for the fallback choice only
}

// Marker is an unidentified contact: drawn as a marker, never as a model.
type SceneMarker struct {
	Bearing, Mark float64
	DistanceM     float64
	Glyph         string
}

// View is where the viewer looks (CameraFor's or FromFeed's view) and how it is magnified.
type SceneView struct {
	Bearing, Mark, Roll float64
	FrameM              float64
	FovH                float64 // horizontal field, degrees; 0 means DefaultFovH
	Mag                 float64 // magnification; 0 or below means 1
}

// Own is the own ship: its place in metres and its attitude, degrees.
type SceneOwn struct {
	X, Y, Z             float64
	Bearing, Mark, Roll float64
}

// Scene is one viewscreen's state.
type Scene struct {
	ID       string
	FovH     float64
	Own      SceneOwn
	View     SceneView
	Contacts map[string]*SceneContact
	Markers  map[string]*SceneMarker
	Target   string // "" for none
	Labels   map[string]string
}

// NewScene makes an empty scene.
func NewScene(id string, fovH float64) *Scene {
	return &Scene{ID: id, FovH: fovH, Contacts: map[string]*SceneContact{}, Markers: map[string]*SceneMarker{}, Labels: map[string]string{}}
}

// Placed is where a contact or marker falls on a picture of width W pixels: its screen position (pixels from the top
// left), its apparent width in pixels, its depth along the view, and whether it is drawn as a marker.
type Placed struct {
	Key                string
	X, Y               float64
	Px                 float64 // apparent width; +Inf at a distance of 0 or less
	Depth              float64 // metres along the view
	Marker             bool
	Label              string
	Target             bool
	Heading, MarkAngle float64 // the orientation used (contacts only), degrees
}

// markerPx is the apparent width under which a contact is drawn as a marker, pixels.
const markerPx = 4

// effectiveFov is the horizontal field the view is drawn with: the field, narrowed by the magnification.
func (s *Scene) effectiveFov() float64 {
	base := s.View.FovH
	if base <= 0 {
		base = s.FovH
	}
	if base <= 0 {
		base = DefaultFovH
	}
	if s.View.Mag > 1 {
		return MagFov(base, s.View.Mag)
	}
	return base
}

// dirOf is the unit vector of a bearing and mark (the engine's convention: bearing 0 is +X, counter-clockwise).
func dirOf(bearing, mark float64) [3]float64 {
	b, m := rad(bearing), rad(mark)
	return [3]float64{math.Cos(m) * math.Cos(b), math.Cos(m) * math.Sin(b), math.Sin(m)}
}

// headingFromFacing orients a tracked contact by the face it presents to us: 0 is its nose towards us, 90 its port.
// The bearing from it to us is its absolute bearing plus 180; its heading is that bearing minus the facing.
func headingFromFacing(bearing, facing float64) float64 {
	return wrap360(bearing + 180 - facing)
}

// Place works out where every contact and marker falls on a W by H picture, relative to the own ship and in float64.
// The result is sorted by key, and drawn in that order when several overlap (a host may use depth instead).
func (s *Scene) Place(w, h int) []Placed {
	fov := s.effectiveFov()
	right, up, fwd := s.viewBasis()
	view := [3][3]float64{right, up, fwd}
	var out []Placed
	keys := sortedKeys(s.Contacts)
	for _, k := range keys {
		c := s.Contacts[k]
		heading, hasHeading := c.Heading, c.HasHeading
		if !hasHeading && c.HasFacing {
			heading, hasHeading = headingFromFacing(c.Bearing, c.FacingBearing), true
		}
		p := s.placeOne(view, fov, w, h, c.Bearing, c.Mark, c.DistanceM, c.SizeM)
		p.Key = k
		p.Label = s.Labels[k]
		p.Target = s.Target == k
		p.Heading, p.MarkAngle = heading, c.MarkAngle
		if !hasHeading {
			p.Heading = math.NaN() // no orientation: a host draws its default
		}
		if p.Px < markerPx {
			p.Marker = true
		}
		out = append(out, p)
	}
	for _, k := range sortedKeys(s.Markers) {
		m := s.Markers[k]
		p := s.placeOne(view, fov, w, h, m.Bearing, m.Mark, m.DistanceM, 0)
		p.Key, p.Label, p.Marker = k, s.Labels[k], true
		p.Target = s.Target == k
		p.Heading = math.NaN()
		out = append(out, p)
	}
	return out
}

// viewBasis is the viewer's right, up and forward vectors in the stage frame, rolled with the view.
func (s *Scene) viewBasis() (right, up, fwd [3]float64) {
	fwd = dirOf(s.View.Bearing, s.View.Mark)
	// the level right and up at the view's bearing and mark, then rolled about the view direction
	right, up = basisOf(s.View.Bearing, s.View.Mark)
	r := rad(s.View.Roll) * rollRight
	cr, sr := math.Cos(r), math.Sin(r)
	for i := range right {
		right[i], up[i] = right[i]*cr+up[i]*sr, up[i]*cr-right[i]*sr
	}
	return
}

// basisOf is the starboard and up vectors of a view at a bearing and mark, level at roll 0 (the same as basis).
func basisOf(bearing, mark float64) (star, up [3]float64) {
	nose, st, u := basis(CamOwn{Bearing: bearing, Mark: mark})
	_ = nose
	return st, u
}

// placeOne projects a point at a bearing, mark and distance from own. Everything is camera-relative: the vector from
// the viewer is distance times the direction, in float64, before any screen arithmetic.
func (s *Scene) placeOne(view [3][3]float64, fov float64, w, h int, bearing, mark, distance, size float64) Placed {
	// the point relative to the viewer: the direction scaled by the distance (the own ship is the origin)
	d := dirOf(bearing, mark)
	rel := [3]float64{d[0] * distance, d[1] * distance, d[2] * distance}
	right, up, fwd := view[0], view[1], view[2]
	x := dot3(rel, right)
	y := dot3(rel, up)
	z := dot3(rel, fwd)
	p := Placed{Depth: z, Px: math.Inf(1)}
	if z > 0 {
		// the horizontal half field in pixels per unit of tan: the picture's half width over tan(fov/2)
		k := float64(w) / (2 * math.Tan(rad(fov)/2))
		p.X = float64(w)/2 + k*x/z
		p.Y = float64(h)/2 - k*y/z
	} else {
		p.X, p.Y = math.NaN(), math.NaN()
	}
	p.Px = ApparentPx(float64(w), size, distance, fov)
	if size <= 0 {
		p.Px = ApparentPx(float64(w), 0, distance, fov) // no size: a marker only when far enough
	}
	return p
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Validate checks a scene's values against the limits: a refused scene changes nothing.
func (s *Scene) Validate() error {
	if len(s.Contacts) > MaxContacts {
		return fmt.Errorf("scene: %d contacts; the limit is %d", len(s.Contacts), MaxContacts)
	}
	if len(s.Markers) > MaxMarkers {
		return fmt.Errorf("scene: %d markers; the limit is %d", len(s.Markers), MaxMarkers)
	}
	if s.View.Mark < -90 || s.View.Mark > 90 {
		return fmt.Errorf("scene: view mark %v outside -90..90", s.View.Mark)
	}
	for k, l := range s.Labels {
		if len(l) > MaxLabelLen {
			return fmt.Errorf("scene: label %q is longer than %d bytes", k, MaxLabelLen)
		}
	}
	return nil
}
