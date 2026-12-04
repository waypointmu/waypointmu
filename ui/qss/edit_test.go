// SPDX-License-Identifier: GPL-3.0-or-later

package qss

import "testing"

func TestWithoutBackgroundImage(t *testing.T) {
	for in, want := range map[string]string{
		"border: 1px solid red; background-image: url(data:image/png;base64,AAAA); color: blue;": "border: 1px solid red;  color: blue;",
		"/* background-image: url(old.png) */ color: blue; background-image: url(current.png);":  "/* background-image: url(old.png) */ color: blue; ",
		`background-image: url("image (1); copy.png"); color: blue;`:                             " color: blue;",
		"QLabel{color: red;} QLabel::hover{background-image: url(hover.png);}":                   "QLabel{color: red;} QLabel::hover{background-image: url(hover.png);}",
		"BACKGROUND-IMAGE: url(:/icons/mudlet.png);":                                             "",
		"/* { */ background-image: url(current.png);":                                            "/* { */ ",
	} {
		if got := WithoutBackgroundImage(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestWithBackgroundColor(t *testing.T) {
	c := Color{R: 1, G: 2, B: 3, A: 4}
	if got := WithBackgroundColor("border: none;", c); got != "border: none;\nbackground-color: rgba(1, 2, 3, 4);" {
		t.Errorf("added: %q", got)
	}
	if got := WithBackgroundColor("background-color: red; selection-background-color: blue;", c); got != "background-color: rgba(1, 2, 3, 4); selection-background-color: blue;" {
		t.Errorf("replaced: %q", got)
	}
}

func TestLinkStyler(t *testing.T) {
	var s LinkStyler
	s.Style = LinkStyle{Color: "#00ffff"}
	shown := s.Text(`<a href="plain()">go</a>`, "")
	if shown != `<a href="plain()" style="color: #00ffff;">go</a>` {
		t.Fatalf("styled: %q", shown)
	}
	// read back and shown again: the label's own style comes out before it is styled anew
	if again := s.Text(shown, shown); again != shown {
		t.Fatalf("styled again: %q", again)
	}
	s.Style = LinkStyle{}
	if got := s.Restyle(); got != `<a href="plain()">go</a>` {
		t.Fatalf("reset: %q", got)
	}
	s.Style = LinkStyle{Color: "#00ffff"}
	if got := s.Text(`<a href="a()" style="x" style="color:red" title="t">go</a>`, ""); got != `<a href="a()" style="color: #00ffff;" title="t">go</a>` {
		t.Fatalf("own styles: %q", got)
	}
	if !ContainsAnchor("<a\nhref='x'>") || ContainsAnchor("<abbr>") {
		t.Fatal("ContainsAnchor")
	}
}
