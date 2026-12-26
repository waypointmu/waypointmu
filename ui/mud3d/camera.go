// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"fmt"
	"math"
)

// Camera modes for a viewscreen: where the viewer looks from its own ship. The same function serves the TUI, the 3D
// client and (through the host) cairn, so the maths of following and framing exists once. The names are those of the
// viewscreen verb (viewscreen.set(mode, contact)).
type CameraMode string

const (
	CamForward   CameraMode = "forward"   // along the own ship's heading
	CamAft       CameraMode = "aft"       // the reverse of the heading
	CamPort      CameraMode = "port"      // to the left, 90 degrees off the heading
	CamStarboard CameraMode = "starboard" // to the right
	CamTrack     CameraMode = "track"     // at the contact, framed on it
	CamFollow    CameraMode = "follow"    // at the contact, framed on it with the own ship's margin
	CamFree      CameraMode = "free"      // the user's own orbit: CameraFor returns ok false and nothing changes
)

// ParseCameraMode reads a mode name.
func ParseCameraMode(s string) (CameraMode, error) {
	switch m := CameraMode(s); m {
	case CamForward, CamAft, CamPort, CamStarboard, CamTrack, CamFollow, CamFree:
		return m, nil
	}
	return "", fmt.Errorf("camera mode %q is not one of forward, aft, port, starboard, track, follow, free", s)
}

// CamOwn is the own ship's attitude, in degrees: its heading (bearing: 0 is +X, 90 is +Y, counter-clockwise from above),
// its mark (nose-up positive) and its roll (positive: starboard wing down).
type CamOwn struct{ Bearing, Mark, Roll float64 }

// CamContact is a contact's absolute bearing and mark (Space.Contacts sends both), in degrees, and its size in metres
// (size_m, the diameter; 0 asks for the renderer's default framing).
type CamContact struct {
	Bearing, Mark float64
	SizeM         float64
}

// CameraView is where the viewer looks: a direction, given as the absolute bearing and mark it points at, the roll of
// the own ship, and the framing as the half frame in metres (0 means the renderer's default). The renderer converts
// metres to its own model units.
type CameraView struct {
	Bearing, Mark, Roll float64
	FrameM              float64
	FovH                float64 // horizontal field of view, degrees (the feed's fov); 0 means the renderer's default, 90
}

// FromFeed is the view the viewscreen feed gives (Ship.Viewscreen: view_bearing, view_mark and fov). When the feed is
// present a client uses it directly; CameraFor is the fallback and the local modes. fov 0 keeps the default.
func FromFeed(viewBearing, viewMark, fov float64) CameraView {
	return CameraView{Bearing: wrap360(viewBearing), Mark: viewMark, FovH: fov}
}

// rollRight is the sign of a positive roll. The space engine: roll positive is the starboard wing down (a right bank),
// so the roll angle turns the starboard vector towards -Z.
const rollRight = -1.0

// basis is the own ship's nose, starboard and up unit vectors in the stage frame, from its heading, mark and roll. The
// space engine's convention: bearing 0 is +X, 90 is +Y (so it grows counter-clockwise seen from above), mark is
// nose-up towards +Z.
func basis(own CamOwn) (nose, star, up [3]float64) {
	b, m, r := rad(own.Bearing), rad(own.Mark), rad(own.Roll)*rollRight
	sb, cb, sm, cm := math.Sin(b), math.Cos(b), math.Sin(m), math.Cos(m)
	nose = [3]float64{cm * cb, cm * sb, sm}
	s0 := [3]float64{sb, -cb, 0}             // starboard at mark 0: relative bearing 270, the bearing minus 90
	u0 := [3]float64{-sm * cb, -sm * sb, cm} // up at roll 0
	sr, cr := math.Sin(r), math.Cos(r)
	for i := range star {
		star[i] = s0[i]*cr + u0[i]*sr
		up[i] = u0[i]*cr - s0[i]*sr
	}
	return
}

// angles reads a direction back as an absolute bearing and mark, degrees.
func angles(d [3]float64) (bearing, mark float64) {
	bearing = wrap360(deg(math.Atan2(d[1], d[0])))
	mark = deg(math.Asin(math.Max(-1, math.Min(1, d[2]))))
	return
}

// CameraFor is the view for a mode. ok is false for CamFree, which keeps the user's own orbit.
func CameraFor(mode CameraMode, own CamOwn, target CamContact) (v CameraView, ok bool) {
	v.Roll = own.Roll
	nose, star, _ := basis(own)
	neg := func(d [3]float64) [3]float64 { return [3]float64{-d[0], -d[1], -d[2]} }
	var dir [3]float64
	switch mode {
	case CamForward:
		dir = nose
	case CamAft:
		dir = neg(nose)
	case CamStarboard:
		dir = star
	case CamPort:
		dir = neg(star) // port is the bearing plus 90
	case CamTrack, CamFollow:
		v.Bearing, v.Mark = wrap360(target.Bearing), target.Mark
		v.FrameM = frameFor(target.SizeM, mode == CamFollow)
		v.FovH = 90
		return v, true
	default:
		return CameraView{}, false
	}
	v.Bearing, v.Mark = angles(dir)
	v.FovH = 90
	return v, true
}

// frameFor is the half frame, in metres, that shows a model of this size. Track frames the contact alone; follow
// leaves a quarter more frame round it, for the own ship's side of the picture. A size of 0 asks for no framing.
func frameFor(sizeM float64, follow bool) float64 {
	if sizeM <= 0 {
		return 0
	}
	if follow {
		return 0.75 * sizeM
	}
	return 0.6 * sizeM
}

func rad(d float64) float64 { return d * math.Pi / 180 }
func deg(r float64) float64 { return r * 180 / math.Pi }

func wrap360(d float64) float64 {
	d = math.Mod(d, 360)
	if d < 0 {
		d += 360
	}
	return d
}

// VerticalFov is the vertical field of view, degrees, that goes with a horizontal one on a w by h picture: the
// renderer's camera (ZCamera.FovDeg) takes the vertical. A horizontal field of 90 on a 4:3 picture is about 73.7.
func VerticalFov(horizDeg float64, w, h int) float64 {
	if w <= 0 || h <= 0 || horizDeg <= 0 {
		return 0
	}
	t := math.Tan(rad(horizDeg)/2) * float64(h) / float64(w)
	return deg(2 * math.Atan(t))
}
