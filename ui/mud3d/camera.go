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

// CamOwn is the own ship's attitude, in degrees: its heading (bearing), its mark (elevation) and its roll.
type CamOwn struct{ Bearing, Mark, Roll float64 }

// CamContact is a contact seen from the own ship: its bearing relative to the own nose and its mark, in degrees; its
// distance and its size, in metres. Size is the model's size (size_m), which frames it.
type CamContact struct {
	Rel, Mark float64
	DistanceM float64
	SizeM     float64
}

// CameraView is where the viewer looks: the direction of the view as a bearing and mark in the stage's frame (degrees,
// the own ship's heading is its bearing), the roll, and the framing (half the frame, in model units; 0 means the
// renderer's own default).
type CameraView struct {
	Bearing, Mark, Roll float64
	Extent              float64
}

// CameraFor is the view for a mode. ok is false for CamFree, which keeps the user's own orbit.
func CameraFor(mode CameraMode, own CamOwn, target CamContact) (v CameraView, ok bool) {
	v.Roll = own.Roll
	switch mode {
	case CamForward:
		v.Bearing, v.Mark = own.Bearing, own.Mark
	case CamAft:
		v.Bearing, v.Mark = own.Bearing+180, own.Mark
	case CamPort:
		v.Bearing, v.Mark = own.Bearing-90, own.Mark
	case CamStarboard:
		v.Bearing, v.Mark = own.Bearing+90, own.Mark
	case CamTrack:
		v.Bearing, v.Mark = own.Bearing+target.Rel, target.Mark
		v.Extent = frameFor(target.SizeM, false)
	case CamFollow:
		v.Bearing, v.Mark = own.Bearing+target.Rel, target.Mark
		v.Extent = frameFor(target.SizeM, true)
	default:
		return CameraView{}, false
	}
	v.Bearing = wrap360(v.Bearing)
	return v, true
}

// frameFor is the half frame, in model units, that shows a model of this size. Track frames the contact alone; follow
// leaves a quarter more frame round it, for the own ship's side of the picture. A size of 0 asks for no framing.
func frameFor(size float64, follow bool) float64 {
	if size <= 0 {
		return 0
	}
	if follow {
		return 0.75 * size
	}
	return 0.6 * size
}

func wrap360(d float64) float64 {
	d = math.Mod(d, 360)
	if d < 0 {
		d += 360
	}
	return d
}
