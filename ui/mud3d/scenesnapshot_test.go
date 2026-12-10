// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"math"
	"testing"
)

func TestSnapshotViewSide(t *testing.T) {
	st := &SceneStore{m: map[string]*Scene{}}
	id := st.Open(90)
	// ahead of us: one heading away (we see its stern), one coming at us (nose), one crossing to our left (its port side, -y)
	err := st.Set(id, map[string]any{"contacts": map[string]any{
		"away":  map[string]any{"bearing": 0.0, "mark": 0.0, "distance_m": 1000.0, "size_m": 300.0, "heading": 0.0},
		"at":    map[string]any{"bearing": 0.0, "mark": 0.0, "distance_m": 1000.0, "size_m": 300.0, "heading": 180.0},
		"cross": map[string]any{"bearing": 0.0, "mark": 0.0, "distance_m": 1000.0, "size_m": 300.0, "heading": 90.0},
	}})
	if err != nil {
		t.Fatal(err)
	}
	items, _, err := st.Snapshot(id, 800, 600)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"away": 180, "at": 0, "cross": -90}
	for _, it := range items {
		if d := math.Abs(math.Remainder(it.ViewAz-want[it.Key], 360)); d > 1e-6 || math.Abs(it.ViewEl) > 1e-6 || math.Abs(it.Roll) > 1e-6 {
			t.Errorf("%s: az %v el %v roll %v, want az %v", it.Key, it.ViewAz, it.ViewEl, it.Roll, want[it.Key])
		}
	}
}
