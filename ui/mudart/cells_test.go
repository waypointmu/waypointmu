// SPDX-License-Identifier: GPL-3.0-or-later

package mudart

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestCells(t *testing.T) {
	d, err := Read([]byte(`{"format":1,"viewBox":[0,0,100,40],
	  "layers":[
	    {"id":"g","box":[0,0,40,40],"svg":"<g/>"},
	    {"id":"a","tags":["t"],"parent":"g","box":[0,0,10,10],"svg":"<g/>","slots":{"fill":"#000","text":"hi"}},
	    {"id":"b","box":[0,0,10,10],"svg":"<g/>","visible":false}],
	  "states":{"on":{"tag:t":{"fill":"#f00"},"b":{"visible":true}}},
	  "cells":[
	    {"cols":10,"rows":4,"parts":[
	      {"layer":2,"x":0,"y":1,"lines":[[["B",null,"#00FF00"]]]},
	      {"layer":1,"x":1,"y":0,"lines":[[["{{text}}","{{fill}}",null,6],2,["a\u001b[31mb\u009b‮c\r\n"]]]},
	      {"layer":9,"x":0,"y":0,"lines":[]},
	      {"layer":0,"x":-1,"y":0,"lines":[]}]},
	    {"cols":2000,"rows":1,"parts":[]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Info().Cells; fmt.Sprint(got) != "[10x4]" {
		t.Fatal(got)
	}
	frame := func(s string) Frame {
		var st State
		if err := json.Unmarshal([]byte(s), &st); err != nil {
			t.Fatal(err)
		}
		st.Cells = true
		f, err := d.Frame(st)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	cells := func(s string) string {
		b, _ := json.Marshal(frame(s).Cells)
		return string(b)
	}
	want := `[{"cols":10,"rows":4,"parts":[{"x":1,"y":0,"lines":[[["hi","#000000","",6],2,["a[31mbc","","",0]]],"layer":1}]}]`
	if got := cells(`{}`); got != want {
		t.Fatal(got)
	}
	// a state, by tag and by id, in layer order
	got := cells(`{"states":["on"]}`)
	if !strings.Contains(got, `["hi","#ff0000","",6]`) || strings.Index(got, `["B","","#00ff00",0]`) < strings.Index(got, `"hi"`) {
		t.Fatal(got)
	}
	// x and y of the part and of its parent move it by whole cells: 24 and 10 of 100 x 40 units
	if got := cells(`{"parts":{"g":{"x":10},"a":{"x":14,"y":10,"text":"\u001b]0;x\u0007"}}}`); !strings.Contains(got, `{"x":3,"y":1,"lines":[[["]0;x",`) {
		t.Fatal(got)
	}
	if got := cells(`{"parts":{"g":{"visible":false}}}`); strings.Contains(got, `"hi"`) {
		t.Fatal(got)
	}
	// a turned, scaled or skewed part keeps its drawing and says how it is turned
	for _, k := range []string{"rotate", "scale", "scaleY", "skewX"} {
		f := frame(`{"parts":{"g":{"` + k + `":3}}}`)
		if len(f.Cells) != 1 || len(f.Skipped) != 0 || len(f.Cells[0].Parts[0].Matrix) != 6 {
			t.Fatal(k, f.Cells, f.Skipped)
		}
	}
	if f, _ := d.Frame(State{}); f.Cells != nil {
		t.Fatal("cells nobody asked for")
	}
}

func TestCellsAreBounded(t *testing.T) {
	line := `[` + strings.Repeat(`["`+strings.Repeat("x", 3000)+`"],`, 40) + `1]`
	part := `{"layer":0,"x":0,"y":0,"lines":[` + line + `]}`
	grid := `{"cols":1000,"rows":1000,"parts":[` + part + `]}`
	d, err := Read([]byte(`{"format":1,"viewBox":[0,0,1,1],"layers":[{"id":"a","box":[0,0,1,1],"svg":""}],
	  "cells":[` + strings.Repeat(grid+",", 20) + grid + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	f, err := d.Frame(State{Cells: true})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(f.Cells)
	if len(d.cellData()) > MaxCellGrids || len(b) > 2*maxCellText {
		t.Fatal(len(d.cells), len(b))
	}
}

// A part may stand before the grid: a repeated one drawn about its origin is brought in by its row.
func TestCellsBeforeTheGrid(t *testing.T) {
	d, err := Read([]byte(`{"format":1,"viewBox":[0,0,100,40],"layers":[{"id":"a","box":[-5,-5,10,10],"svg":""}],
	  "cells":[{"cols":10,"rows":4,"parts":[{"layer":0,"x":-1,"y":-1,"lines":[[["ab"]]]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	f, err := d.Frame(State{Cells: true, Parts: map[string]any{"a": map[string]any{"x": 50.0, "y": 20.0}}})
	if err != nil || len(f.Cells) != 1 || len(f.Cells[0].Parts) != 1 {
		t.Fatal(err, f.Cells)
	}
	if p := f.Cells[0].Parts[0]; p.X != 4 || p.Y != 1 {
		t.Fatal(p.X, p.Y)
	}
}

// The font scan that spares reading a drawing may never say no to one that declares a font.
func TestMayShipFonts(t *testing.T) {
	for src, want := range map[string]bool{
		`{"format":1,"viewBox":[0,0,1,1],"layers":[],"fonts":[{"family":"A","file":"a.ttf"}]}`:      true,
		`{"format":1,"viewBox":[0,0,1,1],"layers":[],"f\u006fnts":[{"family":"A","file":"a.ttf"}]}`: true,
		`{"format":1,"viewBox":[0,0,1,1],"layers":[],"defs":"\u003cdefs/\u003e"}`:                   false,
	} {
		d, err := Read([]byte(src))
		if err != nil {
			t.Fatal(err)
		}
		if got := MayShipFonts([]byte(src)); got != want || !got && len(d.Fonts()) > 0 {
			t.Errorf("%s: %v, %d fonts", src, got, len(d.Fonts()))
		}
	}
}
