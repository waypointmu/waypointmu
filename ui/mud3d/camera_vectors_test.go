// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

// cameraVector is one row of the shared conformance file (testdata/camera_vectors.json), which the TypeScript side of
// wp-mudart-render reads too. Inputs are the same numbers the RenderHost passes; outputs are the view.
type cameraVector struct {
	Mode    string    `json:"mode"`
	Own     [3]float64 `json:"own"` // bearing, mark, roll
	Target  [3]float64 `json:"target"` // bearing, mark, size_m
	OK      bool      `json:"ok"`
	View    [5]float64 `json:"view"` // bearing, mark, roll, frame_m, fov_h
}

// TestCameraVectors checks CameraFor against testdata/camera_vectors.json. Set CAMERA_WRITE=1 to rewrite the file from
// the current code (do that on purpose, and say why in the commit).
func TestCameraVectors(t *testing.T) {
	type in struct {
		mode   CameraMode
		own    CamOwn
		target CamContact
	}
	cases := []in{}
	for _, m := range []CameraMode{CamForward, CamAft, CamPort, CamStarboard, CamTrack, CamFollow, CamFree} {
		for _, own := range []CamOwn{{Bearing: 0}, {Bearing: 350, Mark: 5, Roll: 2}, {Bearing: 90, Mark: 40}, {Bearing: 10, Mark: -20, Roll: -30}} {
			cases = append(cases, in{m, own, CamContact{Bearing: 200, Mark: -15, SizeM: 200}})
		}
	}
	var rows []cameraVector
	for _, c := range cases {
		v, ok := CameraFor(c.mode, c.own, c.target)
		rows = append(rows, cameraVector{Mode: string(c.mode), Own: [3]float64{c.own.Bearing, c.own.Mark, c.own.Roll},
			Target: [3]float64{c.target.Bearing, c.target.Mark, c.target.SizeM}, OK: ok,
			View: [5]float64{v.Bearing, v.Mark, v.Roll, v.FrameM, v.FovH}})
	}
	const path = "testdata/camera_vectors.json"
	if os.Getenv("CAMERA_WRITE") != "" {
		b, _ := json.MarshalIndent(rows, "", " ")
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var want []cameraVector
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	if len(want) != len(rows) {
		t.Fatalf("%d vectors, the code makes %d", len(want), len(rows))
	}
	for i := range rows {
		if rows[i].Mode != want[i].Mode || rows[i].OK != want[i].OK {
			t.Fatalf("row %d: mode or ok differs", i)
		}
		for j := range rows[i].View {
			if math.Abs(rows[i].View[j]-want[i].View[j]) > 1e-9 {
				t.Fatalf("row %d (%s) view[%d] = %v, the file says %v", i, rows[i].Mode, j, rows[i].View[j], want[i].View[j])
			}
		}
	}
}
