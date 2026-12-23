// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"strings"
	"testing"
)

func TestNormalizeFormRangePreviewSection(t *testing.T) {
	spec, vals, err := NormalizeForm(map[string]any{"title": "T", "package": "me/pkg", "fields": []any{
		map[string]any{"kind": "section", "label": "Look"},
		map[string]any{"id": "h", "kind": "range", "min": 22.0, "max": 60.0, "step": 2.0, "unit": "px", "value": 99.0,
			"marks": []any{map[string]any{"value": 30.0, "label": "Normal"}, map[string]any{"value": 44.0, "label": "Touch"}}},
		map[string]any{"id": "pv", "kind": "preview", "height": 30.0, "variant": "pills", "fill": true,
			"items": []any{map[string]any{"id": "a", "label": "Look"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if spec["package"] != "me/pkg" {
		t.Errorf("package %v", spec["package"])
	}
	if vals["h"] != 60.0 { // clamped to max
		t.Errorf("range value %v", vals["h"])
	}
	if _, has := vals["pv"]; has {
		t.Error("a preview has no value")
	}
	fs := spec["fields"].([]any)
	r := fs[1].(map[string]any)
	if r["step"] != 2.0 || r["unit"] != "px" || r["showValue"] != true || len(r["marks"].([]any)) != 2 {
		t.Errorf("range %v", r)
	}
	p := fs[2].(map[string]any)
	if p["variant"] != "pills" || p["fill"] != true || len(p["items"].([]any)) != 1 {
		t.Errorf("preview %v", p)
	}
	for _, c := range []struct {
		f    map[string]any
		want string
	}{
		{map[string]any{"id": "a", "kind": "range", "min": 5.0, "max": 5.0}, "min below max"},
		{map[string]any{"id": "a", "kind": "range", "min": 1.0, "max": 9.0, "step": 0.0}, "step"},
		{map[string]any{"id": "a", "kind": "range", "min": 1.0, "max": 9.0, "marks": []any{map[string]any{"value": 50.0}}}, "mark"},
	} {
		if _, _, err := NormalizeForm(map[string]any{"fields": []any{c.f}}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v", c.f, err)
		}
	}
}
