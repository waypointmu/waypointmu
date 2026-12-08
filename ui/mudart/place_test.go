// SPDX-License-Identifier: GPL-3.0-or-later

package mudart

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// put is a placed layer's document as the front end shows it: the placing written on its group.
func put(l Layer) string {
	if l.Place == nil {
		return l.SVG
	}
	a := ""
	if l.Place.Transform != "" {
		a += ` transform="` + l.Place.Transform + `"`
	}
	if l.Place.Opacity < 1 {
		a += ` opacity="` + text(l.Place.Opacity) + `"`
	}
	return strings.Replace(l.SVG, `<g data-mudart="pos"`, "<g"+a, 1)
}

// plain drops the groups that say nothing, so that both forms can be compared.
func plain(svg string) string {
	for {
		i := strings.Index(svg, "<g>")
		if i < 0 {
			return svg
		}
		depth, at := 1, i+3
		for depth > 0 {
			open, end := strings.Index(svg[at:], "<g"), strings.Index(svg[at:], "</g>")
			if open >= 0 && open < end {
				depth, at = depth+1, at+open+2
			} else {
				depth, at = depth-1, at+end+4
			}
		}
		svg = svg[:i] + svg[i+3:at-4] + svg[at:]
	}
}

// Placed frames of the shared vectors show what the whole documents show.
func TestPlacedSameAsWhole(t *testing.T) {
	dir := vectors(t)
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, name := range files {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var c struct {
			Mudart json.RawMessage `json:"mudart"`
			State  State           `json:"state"`
		}
		if err := json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		d, err := Read(c.Mudart)
		if err != nil {
			t.Fatal(name, err)
		}
		d.defList = nil // each layer's choice of definitions is TestMovingKeepsTheMarkup's
		whole, _ := d.Frame(c.State)
		c.State.Place = true
		apart, _ := d.Frame(c.State)
		if len(whole.Layers) != len(apart.Layers) {
			t.Fatal(name, "layers differ")
		}
		for i, l := range whole.Layers {
			if got, want := plain(put(apart.Layers[i])), plain(l.SVG); got != want {
				t.Errorf("%s %s:\n%s\n%s", name, l.Key, got, want)
			}
		}
	}
}

func TestMovingKeepsTheMarkup(t *testing.T) {
	d, err := Read([]byte(`{"format":1,"viewBox":[0,0,100,100],
		"defs":"<style>.a{fill:url(#s)}</style><linearGradient id=\"s\"/><linearGradient id=\"g\" href=\"#h\"/><linearGradient id=\"h\"/><filter id=\"unused\"/>",
		"layers":[{"id":"p","box":[0,0,10,10],"svg":""},
			{"id":"c","parent":"p","box":[0,0,10,10],"svg":"<rect fill=\"url(#g)\"/>","mask":"<rect/>","clip":{"path":"M0 0h9v9z"},"hit":{"path":"M0 0h5v5z"}},
			{"box":[0,0,100,100],"svg":"<rect/>"}],
		"animations":[{"id":"spin","target":"c","slot":"rotate","keys":[[0],[100,90]],"start":"script"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	at := func(x, scale, turn, opacity float64, play bool) Frame {
		s := State{Place: true, Animates: true, Hits: map[string]any{"c": map[string]any{}},
			Parts: map[string]any{"p": map[string]any{"x": x, "scale": scale, "rotate": turn, "opacity": opacity}}}
		if play {
			s.Animations = []any{map[string]any{"id": "spin", "play": true}}
		}
		f, err := d.Frame(s)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	for _, play := range []bool{false, true} {
		a, b := at(0, 1, 0, 1, play), at(7, 2, 30, 0.5, play)
		for i := range a.Layers {
			if a.Layers[i].SVG != b.Layers[i].SVG || play && i == 1 && a.Layers[i].Anim.SVG != b.Layers[i].Anim.SVG {
				t.Error("moved markup", a.Layers[i].SVG, b.Layers[i].SVG)
			}
		}
		c := b.Layers[1]
		if c.Place == nil || c.Place.Opacity != 0.5 || !strings.Contains(c.Place.Transform, "translate(7 0)") || b.Hits[0].Transform != c.Place.Transform {
			t.Errorf("place: %+v %+v", c.Place, b.Hits)
		}
		for _, want := range []string{`id="g"`, `id="h"`, `id="s"`, "<style>"} {
			if !strings.Contains(c.SVG, want) {
				t.Error("no", want, c.SVG)
			}
		}
		if strings.Contains(c.SVG, "unused") || b.Layers[2].Place != nil || strings.Contains(b.Layers[2].SVG, `id="g"`) {
			t.Error("defs or fixed art", c.SVG, b.Layers[2].SVG)
		}
	}
}

func TestReadCached(t *testing.T) {
	src := []byte(`{"format":1,"viewBox":[0,0,1,1],"layers":[]}`)
	a, _ := ReadCached(src)
	b, _ := ReadCached(append([]byte{}, src...))
	if a == nil || a != b {
		t.Fatal("not kept")
	}
	if _, err := ReadCached([]byte("no")); err == nil {
		t.Fatal("accepted")
	}
}
