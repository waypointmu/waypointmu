// SPDX-License-Identifier: GPL-3.0-or-later

package qss

import "testing"

func TestParseDeclarations(t *testing.T) {
	sh := Parse(`background-color: rgba(10,20,30,128); border-width: 2px; border-style: solid; border-color: #ff0000;
		border-radius: 5px; color: white; font-size: 10pt; qproperty-alignment: 'AlignCenter|AlignVCenter';
		border-image: url("/profile/img/bar.png") 0 0 0 0 stretch stretch; position: absolute`)
	st := sh.Normal
	if st.Bg == nil || *st.Bg != (Color{10, 20, 30, 128}) {
		t.Fatalf("bg %+v", st.Bg)
	}
	if st.Fg == nil || st.Fg.Hex() != "#ffffff" {
		t.Fatalf("fg %+v", st.Fg)
	}
	if st.Border == nil || st.Border.Width != 2 || st.Border.Radius != 5 || st.Border.Color.Hex() != "#ff0000" {
		t.Fatalf("border %+v", st.Border)
	}
	if st.Align != "center" || st.VAlign != "middle" || st.FontSize != 10 {
		t.Fatalf("align %q %q size %v", st.Align, st.VAlign, st.FontSize)
	}
	if st.Image != "/profile/img/bar.png" {
		t.Fatalf("image %q", st.Image)
	}
	if _, ok := st.CSS["position"]; ok {
		t.Fatal("position must not pass through")
	}
	if st.CSS["border"] != "2px solid #ff0000" || st.CSS["background-color"] != "rgba(10,20,30,0.502)" {
		t.Fatalf("css %v", st.CSS)
	}
	back := StyleFrom(st.Value())
	if back.Bg == nil || back.Bg.A != 128 || back.Border.Radius != 5 || back.CSS["color"] != "#ffffff" {
		t.Fatalf("round trip %+v", back)
	}
}

func TestParseSelectorsAndGradient(t *testing.T) {
	sh := Parse(`QLabel{ background-color: qlineargradient(x1: 0, y1: 0, x2: 0, y2: 1, stop: 0 #98f041, stop: 0.1 #8cf029, stop: 1 #66cc00); }
		QLabel::hover{ background-color: blue; } QToolTip { color: red } QLabel:hover { color: yellow }`)
	if len(sh.Normal.Gradient) != 3 || sh.Normal.Bg.Hex() != "#98f041" {
		t.Fatalf("gradient %+v", sh.Normal)
	}
	if sh.Normal.Fg != nil {
		t.Fatal("QToolTip rule must not apply")
	}
	if sh.Hover == nil || sh.Hover.Fg == nil || sh.Hover.Fg.Hex() != "#ffff00" {
		t.Fatalf("hover %+v", sh.Hover)
	}
	if got := sh.Normal.CSS["background"]; got != "linear-gradient(to bottom, #98f041 0%, #8cf029 10%, #66cc00 100%)" {
		t.Fatalf("css gradient %q", got)
	}
}

func TestColors(t *testing.T) {
	for in, want := range map[string]Color{
		"#abc": {0xaa, 0xbb, 0xcc, 255}, "#80ff0000": {255, 0, 0, 0x80}, "DarkSlateGray": {47, 79, 79, 255},
		"rgba(1,2,3,0.5)": {1, 2, 3, 128}, "rgb(100%, 0%, 0%)": {255, 0, 0, 255}, "transparent": {},
	} {
		got, ok := ParseColor(in)
		if !ok || got != want {
			t.Errorf("%q: %+v %v want %+v", in, got, ok, want)
		}
	}
	if _, ok := ParseColor("nonsense"); ok {
		t.Error("nonsense parsed")
	}
}

func TestParseHTML(t *testing.T) {
	r := ParseHTML(`<div align="center" style="color: #ff0000; font-size: 50pt; "><b>HP</b>&nbsp;100<br><font color="blue">mana</font></div>`)
	if r.Align != "center" || len(r.Lines) != 2 {
		t.Fatalf("%+v", r)
	}
	l0 := r.Lines[0]
	if l0[0].Text != "HP" || !l0[0].Bold || l0[0].Fg.Hex() != "#ff0000" || l0[0].Size != 50 || l0[1].Text != " 100" {
		t.Fatalf("line 0 %+v", l0)
	}
	if r.Lines[1][0].Fg.Hex() != "#0000ff" || r.Text() != "HP 100\nmana" {
		t.Fatalf("line 1 %+v / %q", r.Lines[1], r.Text())
	}
	plain := ParseHTML("a\nb & c")
	if plain.Text() != "a\nb & c" {
		t.Fatalf("plain %q", plain.Text())
	}
	back := RunsFrom(RunsValue(l0))
	if len(back) != 2 || !back[0].Bold || back[0].Size != 50 {
		t.Fatalf("runs round trip %+v", back)
	}
}
