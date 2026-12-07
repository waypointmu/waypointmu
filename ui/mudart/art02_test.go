// SPDX-License-Identifier: GPL-3.0-or-later

package mudart

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

const art02 = `{"format":1,"viewBox":[0,0,100,50],
 "fonts":[{"family":"Antonio","file":"art/a.woff2"},{"family":"","file":"x"}],
 "layers":[
  {"id":"panel","box":[0,0,20,20],"tags":["zone:hull","bad tag!"],"svg":"<rect fill=\"{{fill}}\" data-c=\"{{second}}\"/>",
   "slots":{"fill":"#000000","second":"#111111"}},
  {"id":"lamp","box":[30,0,10,10],"parent":"panel","visible":false,"svg":"<circle r=\"{{r}}\"/>","slots":{"r":2}},
  {"id":null,"box":[50,0,10,10],"tags":["zone:hull"],"svg":"<rect/>","hit":{"path":"M50 0h10v10z"},"mask":"<rect fill=\"white\"/>","filter":"blur(2px)"}],
 "states":{"alert":{"tag:zone:hull":{"second":"#cc3333"},"lamp":{"visible":true}}},
 "animations":[
  {"id":"blink","target":"lamp","slot":"visible","keys":[[0,true],[500,false]],"repeat":true,"start":"script"},
  {"id":"slide","target":"panel","slot":"x","keys":[[0,0],[100,10]],"ease":"inQuad"},
  {"id":"grow","target":"lamp","slot":"r","keys":[[0,2],[100,4]]},
  {"id":"bad","target":"lamp","slot":"r","keys":[[5,{}]]},
  {"id":"back","target":"lamp","slot":"r","keys":[[100,1],[0,2]]}]}`

func frameOf(t *testing.T, state string) Frame {
	t.Helper()
	d, err := Read([]byte(art02))
	if err != nil {
		t.Fatal(err)
	}
	var s State
	if err := json.Unmarshal([]byte(state), &s); err != nil {
		t.Fatal(err)
	}
	f, err := d.Frame(s)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestPlayedAnimations(t *testing.T) {
	f := frameOf(t, `{"states":["alert"],"animations":[{"id":"blink","play":2},{"id":"slide","play":true},{"id":"nothing","play":true}],
		"hits":{"tag:zone:hull":{}}}`)
	if len(f.Layers) != 3 {
		t.Fatalf("layers: %+v", f.Layers)
	}
	panel, lamp := f.Layers[0], f.Layers[1]
	// at rest: the last keys, and the template for the front end keeps its placeholders
	if !strings.Contains(panel.SVG, `translate(10 0)`) || !strings.Contains(panel.SVG, `data-c="#cc3333"`) {
		t.Error(panel.SVG)
	}
	a := panel.Anim
	if a == nil || !strings.Contains(a.SVG, `{{second}}`) || !strings.Contains(a.SVG, `data-mudart="pos"`) ||
		a.Values["second"] != "#cc3333" || len(a.Tracks) != 1 || a.Tracks[0].Run != "on" {
		t.Fatalf("panel anim: %+v", a)
	}
	// the child moves with its parent's animation and blinks with its own
	if !lamp.Hidden || lamp.Anim == nil || len(lamp.Anim.Tracks) != 2 || lamp.Anim.Tracks[0].At != 0 ||
		lamp.Anim.Tracks[1].Run != "2" || len(lamp.Anim.Chain) != 2 {
		t.Fatalf("lamp: %+v %+v", lamp, lamp.Anim)
	}
	if f.Boxes["lamp"] != nil {
		t.Error("a hidden part has a box")
	}
	if len(f.Hits) != 2 || f.Hits[1].Path != "M50 0h10v10z" || f.Hits[1].Ref != "tag:zone:hull" {
		t.Errorf("hits: %+v", f.Hits)
	}
	third := f.Layers[2].SVG
	if !strings.Contains(third, `<mask id="mudart-mask"><rect fill="white"/></mask>`) ||
		!strings.Contains(third, `<g filter="blur(2px)"><g mask="url(#mudart-mask)">`) {
		t.Error(third)
	}
}

func TestNoneRunsByItself(t *testing.T) {
	f := frameOf(t, `{}`)
	for _, l := range f.Layers {
		if l.Anim != nil || l.Hidden || l.Key == "lamp" {
			t.Errorf("%+v", l)
		}
	}
	// sampled with the easing the caller gives
	d, _ := Read([]byte(art02))
	f, _ = d.Frame(State{Animations: []any{map[string]any{"id": "slide", "at": 50.0}},
		Ease: func(_ string, x float64) float64 { return x * x }})
	if !strings.Contains(f.Layers[0].SVG, "translate(2.5 0)") || f.Layers[0].Anim != nil {
		t.Error(f.Layers[0].SVG)
	}
}

func TestInfo(t *testing.T) {
	d, err := Read([]byte(art02))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(d.Info())
	want := `{"viewBox":[0,0,100,50],"ids":["lamp","panel"],"tags":["zone:hull"],"states":["alert"],"animations":[` +
		`{"id":"blink","target":"lamp","slot":"visible","duration":500,"repeat":true,"start":"script"},` +
		`{"id":"slide","target":"panel","slot":"x","duration":100,"repeat":false,"start":"script"},` +
		`{"id":"grow","target":"lamp","slot":"r","duration":100,"repeat":false,"start":"script"},` +
		`{"id":"back","target":"lamp","slot":"r","duration":100,"repeat":false,"start":"script"}],"define":true,"fonts":[{"family":"Antonio","file":"art/a.woff2"}]}`
	if string(b) != want {
		t.Errorf("%s", b)
	}
}

func TestHostile(t *testing.T) {
	// the wrong shapes are no change, never a failure
	for _, s := range []string{`{"states":{"alert":true},"animations":{"blink":true}}`, `{"states":[1,null,{}],"animations":[1,{"id":2},{"id":"slide","at":-1,"play":"x"}]}`,
		`{"parts":{"tag:zone:hull":[],"panel":{"bad name!":1,"fill":"\"/><script>x</script>"}},"hits":[]}`} {
		for _, l := range frameOf(t, s).Layers {
			if strings.Contains(l.SVG, "<script") {
				t.Error(l.SVG)
			}
		}
	}
	// values written into the document are escaped, in attributes the engine writes too
	f := frameOf(t, `{"parts":{"lamp":{"visible":true,"r":"\"><x"}}}`)
	if strings.Contains(f.Layers[1].SVG, `"><x`) {
		t.Error(f.Layers[1].SVG)
	}
	// bounds
	var anims, tags, fonts []string
	for i := range 500 {
		anims = append(anims, `{"id":"a`+strconv.Itoa(i)+`","target":"a","slot":"x","keys":[[0,0],[1,1]]}`)
		tags = append(tags, `"t`+strconv.Itoa(i)+`"`)
		fonts = append(fonts, `{"family":"f","file":"f"}`)
	}
	d, err := Read([]byte(`{"format":1,"viewBox":[0,0,1,1],"layers":[{"id":"a","box":[0,0,1,1],"svg":"","tags":[` + strings.Join(tags, ",") +
		`],"clip":{"path":"` + strings.Repeat("M", maxPath+1) + `"},"mask":"url(http://evil/)"}],"animations":[` + strings.Join(anims, ",") +
		`],"fonts":[` + strings.Join(fonts, ",") + `],"states":[1]}`))
	if err != nil {
		t.Fatal(err)
	}
	i := d.Info()
	if len(i.Animations) != MaxAnimations || len(i.Tags) != maxTags || len(i.Fonts) != MaxFonts || d.layers[0].clipPath != "" {
		t.Error(len(i.Animations), len(i.Tags), len(i.Fonts))
	}
	out, err := d.Frame(State{})
	if err != nil || strings.Contains(out.Layers[0].SVG, "evil") {
		t.Error(err, out.Layers[0].SVG)
	}
}

// A "load" animation runs for a front end that animates, until it is stopped; a "click" one only
// once listed, and its target is clickable. Skew and one-way scale reach a moving layer's chain.
func TestStartAndSkew(t *testing.T) {
	d, err := Read([]byte(`{"format":1,"viewBox":[0,0,10,10],"layers":[
		{"id":"a","box":[0,0,4,4],"svg":"<rect/>","slots":{"scaleX":0}}],
		"animations":[{"id":"in","target":"a","slot":"skewX","keys":[[0,10],[100,0]],"start":"load"},
		{"id":"hit","target":"a","slot":"scaleY","keys":[[0,1],[100,2]],"start":"click"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	f, err := d.Frame(State{Animates: true})
	if err != nil {
		t.Fatal(err)
	}
	a := f.Layers[0].Anim
	if a == nil || len(a.Tracks) != 1 || a.Tracks[0].ID != "in" || a.Tracks[0].Run != "load" {
		t.Fatalf("%+v", a)
	}
	if l := a.Chain[0]; l.ScaleX != 0 || l.ScaleY != 1 {
		t.Fatalf("%+v", l)
	}
	if len(f.Hits) != 1 || f.Hits[0].Ref != "a" || len(f.Hits[0].Play) != 1 || f.Hits[0].Play[0] != "hit" {
		t.Fatalf("%+v", f.Hits)
	}
	f, _ = d.Frame(State{Animates: true, Animations: []any{map[string]any{"id": "in", "stop": true}}})
	if f.Layers[0].Anim != nil {
		t.Fatalf("stopped: %+v", f.Layers[0].Anim)
	}
}
