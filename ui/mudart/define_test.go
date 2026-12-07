// SPDX-License-Identifier: GPL-3.0-or-later

package mudart

import (
	"encoding/json"
	"strings"
	"testing"
)

// A script's own animations run as declared ones do; a key of only a time is the part as it is.
func TestDefine(t *testing.T) {
	d, err := Read([]byte(`{"format":1,"viewBox":[0,0,100,100],"layers":[
	  {"id":"a","tags":["fan"],"box":[0,0,10,10],"svg":"<rect fill=\"{{fill}}\"/>","slots":{"fill":"#000000"}},
	  {"id":"b","tags":["fan"],"box":[20,0,10,10],"svg":"<rect fill=\"{{fill}}\"/>","slots":{"fill":"#ffffff","x":"4"}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if !d.Info().Define {
		t.Fatal("info does not say definitions are taken")
	}
	state := func(s string) State {
		var st State
		if err := json.Unmarshal([]byte(s), &st); err != nil {
			t.Fatal(err)
		}
		st.Animates = true
		return st
	}
	f, err := d.Frame(state(`{"parts":{"a":{"x":2}},"define":[
	  {"id":"move","target":"tag:fan","slot":"x","keys":[[0],[100,50]],"ease":"outCubic"},
	  {"id":"tint","target":"b","slot":"fill","keys":[[0],[100,"#ff0000"]]}],
	  "animations":[{"id":"move","play":1},{"id":"tint","play":2}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Layers) != 2 || f.Layers[0].Anim == nil || f.Layers[1].Anim == nil {
		t.Fatalf("%+v", f.Layers)
	}
	got, _ := json.Marshal([]any{f.Layers[0].Anim.Tracks, f.Layers[1].Anim.Tracks})
	for _, want := range []string{`"keys":[[0,2],[100,50]]`, `"keys":[[0,4],[100,50]]`, `"keys":[[0,"#ffffff"],[100,"#ff0000"]]`, `"ease":"outCubic"`} {
		if !strings.Contains(string(got), want) {
			t.Errorf("tracks lack %s: %s", want, got)
		}
	}
	// bounded: no more than MaxDefined, keys no more than MaxDefinedKeys
	var many []any
	for i := range MaxDefined + 10 {
		var keys []any
		for k := range MaxDefinedKeys + 10 {
			keys = append(keys, []any{float64(k), 1.0})
		}
		many = append(many, map[string]any{"id": strings.Repeat("x", i+1), "target": "a", "slot": "x", "keys": keys})
	}
	l := d.with(many)
	if len(l) != MaxDefined || len(l[0].keys) != MaxDefinedKeys {
		t.Fatalf("%d animations, %d keys", len(l), len(l[0].keys))
	}
}
