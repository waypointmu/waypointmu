// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"math"
	"testing"
)

func TestRawSceneRoundTrip(t *testing.T) {
	id := rawCall(t, "mud3d.scene_open", `{}`).(string)
	if _, err := rawOps["mud3d.scene_set"].fn(nil, rawArgs{[]byte(`"` + id + `"`), []byte(`{"view":{"bearing":0,"mark":0,"mag":1e6},"contacts":{"far":{"bearing":0,"distance_m":1e11,"size_m":1e7}}}`)}); err != nil {
		t.Fatal(err)
	}
	ps := rawCall(t, "mud3d.scene_place", `"`+id+`"`, `800`, `600`).([]map[string]any)
	if len(ps) != 1 || math.Abs(ps[0]["x"].(float64)-400) > 1e-6 {
		t.Fatalf("placements %v", ps)
	}
	// a refused patch changes nothing
	if _, err := rawOps["mud3d.scene_set"].fn(nil, rawArgs{[]byte(`"` + id + `"`), []byte(`{"view":{"mark":200}}`)}); err == nil {
		t.Fatal("mark 200 accepted")
	}
	rawCall(t, "mud3d.scene_close", `"`+id+`"`)
	if _, err := rawOps["mud3d.scene_place"].fn(nil, rawArgs{[]byte(`"` + id + `"`), []byte(`800`), []byte(`600`)}); err == nil {
		t.Fatal("a closed scene still places")
	}
	sup := rawCall(t, "mud3d.scene_support").(map[string]any)
	if sup["state"] != true {
		t.Fatalf("support %v", sup)
	}
}
