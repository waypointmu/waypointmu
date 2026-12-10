// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import "math"

// Magnification for a viewscreen: the ship-wide setting narrows the horizontal field of view, so a contact looks
// larger. The maths is here, beside CameraFor, so the 3D client, the TUI and cairn call the same functions.

// DefaultFovH is the horizontal field of a viewscreen at magnification 1, degrees.
const DefaultFovH = 90

// MagSteps are the magnifications a viewscreen offers, ascending (1 is the plain view): the engine's list, 17 steps
// from 1 to 1e8. A feed's mag_steps replaces them where it is given.
var MagSteps = []float64{1, 3, 10, 30, 100, 300, 1e3, 3e3, 1e4, 3e4, 1e5, 3e5, 1e6, 3e6, 1e7, 3e7, 1e8}

// MagFov is the horizontal field of view at a magnification: fov = 2*atan(tan(base/2)/mag). A magnification below 1
// is 1, and a base of 0 means DefaultFovH.
func MagFov(baseDeg, mag float64) float64 {
	if baseDeg <= 0 {
		baseDeg = DefaultFovH
	}
	if mag < 1 {
		mag = 1
	}
	return deg(2 * math.Atan(math.Tan(rad(baseDeg)/2)/mag))
}

// AutoMag is the magnification that makes a target about wantFraction of the view's width at its distance, chosen from
// steps (MagSteps when nil) by the nearest in ratio. A distant contact gets the largest step: the view zooms to keep
// it in sight, as the viewscreen does. current is the magnification in use: while it is within 25 per cent of the
// wanted one it is kept, so the view does not flicker when the range changes. A distance of 0 or less (the contact
// is on top of the ship) gives the widest view, the first step.
func AutoMag(targetSizeM, distanceM, wantFraction float64, steps []float64, current float64) float64 {
	if steps == nil {
		steps = MagSteps
	}
	if len(steps) == 0 {
		return 1
	}
	if wantFraction <= 0 {
		wantFraction = 0.25
	}
	if distanceM <= 0 {
		return steps[0]
	}
	if targetSizeM <= 0 {
		return steps[0]
	}
	// the magnification at which the target fills wantFraction of the width: 2*d*f/size, with f = tan(base/2) = 1
	want := 2 * distanceM * wantFraction / targetSizeM
	want = math.Max(steps[0], want)
	if current >= steps[0] && math.Abs(math.Log(current/want)) < math.Log(1.25) {
		return current
	}
	best := steps[0]
	for _, s := range steps {
		if math.Abs(math.Log(s/want)) < math.Abs(math.Log(best/want)) {
			best = s
		}
	}
	return best
}

// ApparentPx is the width on the picture, in pixels, of an object of this size (its diameter, metres) at this distance
// (metres, centre to the eye), in a picture pictureW pixels across with a horizontal field fovH degrees. A backend
// draws a marker instead of the model when this is only a few pixels. A distance of 0 or less is +Inf.
func ApparentPx(pictureW, sizeM, distanceM, fovH float64) float64 {
	if distanceM <= 0 {
		return math.Inf(1)
	}
	if fovH <= 0 {
		fovH = DefaultFovH
	}
	return pictureW * (sizeM / distanceM) / (2 * math.Tan(rad(fovH)/2))
}
