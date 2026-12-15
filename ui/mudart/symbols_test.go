// SPDX-License-Identifier: GPL-3.0-or-later

package mudart

import (
	"strings"
	"testing"
)

func TestSymbols(t *testing.T) {
	d, err := Read([]byte(`{"format":1,"viewBox":[0,0,100,100],"layers":[
	  {"id":"forest","box":[0,0,40,40],"clip":[0,0,40,40],"svg":"<rect fill=\"{{fill}}\" stroke=\"{{edge}}\"/><text>{{letter}}</text>","slots":{"fill":"#2d5a3d","edge":"#ffffff","letter":"F"}},
	  {"id":"you","box":[0,0,100,100],"svg":"<circle fill=\"#f00\"/>","slots":{"visible":false}},
	  {"box":[0,0,10,10],"svg":"<rect/>"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.Symbols()
	if err != nil || len(s) != 2 {
		t.Fatalf("%v %v", s, err)
	}
	f := s["forest"]
	if f.W != 40 || f.Colors["fill"].Default != "#2d5a3d" || f.Colors["edge"].Default != "#ffffff" || len(f.Colors) != 2 {
		t.Fatalf("%+v", f)
	}
	for _, c := range f.Colors {
		if !strings.Contains(f.SVG, c.Key) {
			t.Errorf("no placeholder %s in %s", c.Key, f.SVG)
		}
	}
	if !strings.Contains(f.SVG, ">F<") || strings.Contains(f.SVG, "#2d5a3d") {
		t.Fatal(f.SVG)
	}
	if !strings.Contains(s["you"].SVG, "circle") {
		t.Fatal("a part hidden at rest is still a symbol")
	}
}

func TestSymbolsOfASheetAreCroppedToTheirBox(t *testing.T) {
	d, err := Read([]byte(`{"format":1,"viewBox":[0,0,80,40],"layers":[
		{"id":"left","box":[0,0,40,40],"svg":"<rect width=\"40\" height=\"40\"/>"},
		{"id":"right","box":[40,0,40,40],"svg":"<rect x=\"40\" width=\"40\" height=\"40\"/>"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.Symbols()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"left": `viewBox="0 0 40 40"`, "right": `viewBox="40 0 40 40"`} {
		if s[id].W != 40 || s[id].H != 40 || !strings.Contains(s[id].SVG, want) {
			t.Errorf("%s: %+v", id, s[id])
		}
	}
}
