// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"encoding/json"
	"math"
	"testing"
)

func rawCall(t *testing.T, name string, args ...string) any {
	t.Helper()
	op, ok := rawOps[name]
	if !ok {
		t.Fatalf("no primitive %s", name)
	}
	var a rawArgs
	for _, s := range args {
		a = append(a, json.RawMessage(s))
	}
	v, err := op.fn(nil, a)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

func TestRawCameraPrimitives(t *testing.T) {
	v := rawCall(t, "mud3d.camera_for", `"track"`, `{"bearing":100,"mark":30,"roll":0}`, `{"bearing":200,"mark":-15,"size_m":200}`).(map[string]any)
	if v["bearing"].(float64) != 200 || v["mark"].(float64) != -15 || v["frame_m"].(float64) != 120 {
		t.Fatalf("track: %v", v)
	}
	if rawCall(t, "mud3d.camera_for", `"free"`, `{}`, `{}`) != nil {
		t.Fatal("free gives a view")
	}
	if got := rawCall(t, "mud3d.mag_fov", `90`, `2`).(float64); math.Abs(got-53.13) > 0.01 {
		t.Fatalf("mag_fov %v", got)
	}
	if got := rawCall(t, "mud3d.vertical_fov", `90`, `800`, `600`).(float64); math.Abs(got-73.74) > 0.01 {
		t.Fatalf("vertical_fov %v", got)
	}
	if rawCall(t, "mud3d.apparent_px", `800`, `100`, `0`, `90`) != nil {
		t.Fatal("distance 0 must be null")
	}
	if got := rawCall(t, "mud3d.apparent_px", `800`, `100`, `1000`, `90`).(float64); math.Abs(got-40) > 1e-9 {
		t.Fatalf("apparent_px %v", got)
	}
	if got := rawCall(t, "mud3d.auto_mag", `100`, `800`, `0.25`, `null`, `0`).(float64); got != 3 && got != 5 {
		t.Fatalf("auto_mag %v", got)
	}
}
