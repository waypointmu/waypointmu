// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// wpmu.ui._raw.mud3d.camera_*: the viewscreen camera and magnification maths (ui/mud3d camera.go, magnify.go), so a
// pack's Lua or JS calls the same Go functions as the client does, and the Studio's headless engine has them too. Pure:
// no window changes. Numbers in and out are degrees and metres as the Go functions take them. An infinite apparent
// size (a distance of 0 or less) is returned as null: JSON cannot carry infinity.

import (
	"encoding/json"
	"math"

	"github.com/waypointmu/waypointmu/ui/mud3d"
)

// rawFields reads the named numbers of an object argument.
func rawFields(a rawArgs, i int) map[string]float64 {
	out := map[string]float64{}
	var m map[string]json.Number
	if i < len(a) {
		_ = json.Unmarshal(a[i], &m)
	}
	for k, v := range m {
		f, _ := v.Float64()
		out[k] = f
	}
	return out
}

func rawView(v mud3d.CameraView) map[string]any {
	return map[string]any{"bearing": v.Bearing, "mark": v.Mark, "roll": v.Roll, "frame_m": v.FrameM, "fov_h": v.FovH}
}

// rawCameraFor(mode, own {bearing, mark, roll}, target {bearing, mark, size_m}): the view, or null for free.
func rawCameraFor(_ RawHost, a rawArgs) (any, error) {
	mode, err := mud3d.ParseCameraMode(a.str(0))
	if err != nil {
		return nil, err
	}
	own, tg := rawFields(a, 1), rawFields(a, 2)
	v, ok := mud3d.CameraFor(mode, mud3d.CamOwn{Bearing: own["bearing"], Mark: own["mark"], Roll: own["roll"]},
		mud3d.CamContact{Bearing: tg["bearing"], Mark: tg["mark"], SizeM: tg["size_m"]})
	if !ok {
		return nil, nil
	}
	return rawView(v), nil
}

// rawCameraFromFeed(view_bearing, view_mark, fov_h).
func rawCameraFromFeed(_ RawHost, a rawArgs) (any, error) {
	return rawView(mud3d.FromFeed(a.num(0), a.num(1), a.num(2))), nil
}

// rawMagFov(base_deg, mag).
func rawMagFov(_ RawHost, a rawArgs) (any, error) { return mud3d.MagFov(a.num(0), a.num(1)), nil }

// rawAutoMag(size_m, distance_m, want_fraction, steps, current): steps is an array or null for the default.
func rawAutoMag(_ RawHost, a rawArgs) (any, error) {
	var steps []float64
	if i := 3; i < len(a) {
		_ = json.Unmarshal(a[i], &steps)
	}
	return mud3d.AutoMag(a.num(0), a.num(1), a.num(2), steps, a.num(4)), nil
}

// rawApparentPx(picture_w, size_m, distance_m, fov_h): pixels, or null at a distance of 0 or less.
func rawApparentPx(_ RawHost, a rawArgs) (any, error) {
	px := mud3d.ApparentPx(a.num(0), a.num(1), a.num(2), a.num(3))
	if math.IsInf(px, 0) || math.IsNaN(px) {
		return nil, nil
	}
	return px, nil
}

// rawVerticalFov(fov_h, w, h).
func rawVerticalFov(_ RawHost, a rawArgs) (any, error) {
	return mud3d.VerticalFov(a.num(0), int(a.num(1)), int(a.num(2))), nil
}

