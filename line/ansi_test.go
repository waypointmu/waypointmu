// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"regexp"
	"testing"
)

var escRE = regexp.MustCompile("\x1b\\[[0-9;]*m|\x1b\\]8;;[^\x1b]*\x1b\\\\")

func TestANSIRoundTripsTextAndMarksLinks(t *testing.T) {
	l := Line{Spans: []Span{
		{Text: "You see "},
		{Text: "a door", Fg: IndexColor(3), Attr: Bold | Underline, Link: &Link{Kind: LinkSend, Action: "open door"}},
		{Text: " and ", Fg: RGBColor(0x112233)},
		{Text: "a key", Fg: IndexColor(200)},
	}}
	got := l.ANSI(func(k *Link) string { return "wpmu-link:" + k.Action })
	if plain := escRE.ReplaceAllString(got, ""); plain != l.Text() {
		t.Fatalf("plain %q != %q", plain, l.Text())
	}
	for _, want := range []string{"\x1b]8;;wpmu-link:open door\x1b\\a door\x1b]8;;\x1b\\", "\x1b[0;1;4;33m", "38;2;17;34;51", "38;5;200", "\x1b[0m"} {
		if !regexp.MustCompile(regexp.QuoteMeta(want)).MatchString(got) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if n := (Line{Spans: []Span{{Text: "plain"}}}).ANSI(nil); n != "\x1b[0mplain" {
		t.Errorf("plain line: %q", n)
	}
}
