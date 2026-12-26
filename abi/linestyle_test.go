// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"testing"

	"github.com/waypointmu/waypointmu/swp/proto"
)

func TestRestyleSplitsAndClips(t *testing.T) {
	red := proto.Palette(1)
	change, err := styleChange(map[string]any{"fg": float64(2), "b": false})
	if err != nil {
		t.Fatal(err)
	}
	in := []proto.Span{{S: "ab", Fg: &red, B: true}, {S: "cd"}}
	out := restyle(in, change, 1, 2)
	var text string
	for _, s := range out {
		text += s.S
	}
	if text != "abcd" || len(out) != 3 || out[0].S != "a" || !out[0].B || out[1].S != "bc" || out[1].B || out[2].S != "d" || out[2].Fg != nil {
		t.Fatalf("%+v", out)
	}
	if got := restyle(in, change, 9, 3); len(got) != 2 {
		t.Fatalf("past the end changed the line: %+v", got)
	}
	for _, bad := range []map[string]any{{}, {"colour": true}, {"fg": "red"}, {"fg": float64(256)}, {"b": float64(1)}} {
		if _, err := styleChange(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
