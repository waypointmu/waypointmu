// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"reflect"
	"strings"
	"testing"
)

// puebloStarted is a decoder that has answered the Pueblo banner.
func puebloStarted(t *testing.T) *Decoder {
	t.Helper()
	d := NewDecoder(Options{})
	if r := d.Decode("This world is Pueblo 1.10 Enhanced."); len(r.Replies) != 1 {
		t.Fatalf("handshake %+v", r)
	}
	return d
}

// feed decodes raw lines in order and returns every completed line's text.
func feed(d *Decoder, raws ...string) []string {
	var out []string
	for _, raw := range raws {
		out = append(out, texts(d.Decode(raw))...)
	}
	return out
}

// A game in purehtml mode ends each line with "<BR>\n": the newline is not a second break.
func TestPureHTMLNewlineIsNotABreak(t *testing.T) {
	d := puebloStarted(t)
	got := feed(d,
		"</xch_mudtext><img xch_mode=purehtml><xch_page clear=text>",
		"Welcome to the game<BR>",
		"<BR>",
		"Running 1.8.7<BR>",
		"Contact: someone@example.org<BR>",
		"<hr>",
		"Use create &lt;name&gt; &lt;password&gt; to create a character.<BR>",
		"Use QUIT to logout.<BR>",
		"<hr>",
		"")
	want := []string{
		"Welcome to the game", "", "Running 1.8.7", "Contact: someone@example.org", "",
		"Use create <name> <password> to create a character.", "Use QUIT to logout.", "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lines\n got %q\nwant %q", got, want)
	}
	if d.Pending() {
		t.Fatal("nothing should be carried over")
	}
}

// Without a <br> the line carries over to the next raw line, joined with one space, and Flush shows it.
func TestPureHTMLCarriesTextOver(t *testing.T) {
	d := puebloStarted(t)
	d.Decode("<img xch_mode=purehtml>")
	if r := d.Decode("first part"); len(r.Lines) != 0 || !d.Pending() {
		t.Fatalf("a line without a break must be carried over: %+v", r)
	}
	if r := d.Decode("  and the rest<BR>"); !reflect.DeepEqual(texts(r), []string{"first part and the rest"}) {
		t.Fatalf("joined line %q", texts(r))
	}
	d.Decode("no break at all")
	if got := texts(d.Flush()); !reflect.DeepEqual(got, []string{"no break at all"}) || d.Pending() {
		t.Fatalf("flush %q pending=%v", got, d.Pending())
	}
}

// A prompt (text the game did not end with a newline) ends the line whatever the mode.
func TestPureHTMLPrompt(t *testing.T) {
	d := puebloStarted(t)
	d.Decode("<img xch_mode=purehtml>")
	d.Decode("Name:")
	r := d.DecodePrompt(" ")
	if got := texts(r); !reflect.DeepEqual(got, []string{"Name:"}) || d.Pending() {
		t.Fatalf("prompt %q pending=%v", got, d.Pending())
	}
}

// html mode (not pure): a newline from the game still ends the line, but not twice after a <br>,
// and not for a line of nothing but tags.
func TestHTMLModeNewlineBreaks(t *testing.T) {
	d := puebloStarted(t)
	got := feed(d, "<img xch_mode=html>", "one", "two<BR>", "", "three")
	want := []string{"one", "two", "", "three"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("html mode lines %q, want %q", got, want)
	}
}

func TestModeSwitches(t *testing.T) {
	d := puebloStarted(t)
	if got := feed(d, "<b>plain</b>"); got[0] != "<b>plain</b>" {
		t.Fatalf("text mode shows tags: %q", got)
	}
	d.Decode("<img xch_mode=purehtml>")
	d.Decode("<xch_mudtext>")
	if got := feed(d, "<b>plain</b>"); got[0] != "<b>plain</b>" {
		t.Fatalf("<xch_mudtext> returns to text: %q", got)
	}
	d.Decode("</xch_mudtext>")
	d.Decode("held")
	if !d.Pending() {
		t.Fatal("</xch_mudtext> must return to purehtml, the HTML mode the game chose")
	}
	d.Decode("<img xch_mode=text>")
	if d.Pending() {
		t.Fatal("leaving purehtml ends the carried line")
	}
}

func TestXchPageClear(t *testing.T) {
	d := puebloStarted(t)
	r := d.Decode("<img xch_mode=html>old text<xch_page clear=text>new")
	var found *ClearEvent
	for _, e := range r.Events {
		if c, ok := e.(ClearEvent); ok {
			found = &c
		}
	}
	if found == nil || found.What != "text" || found.After != 1 {
		t.Fatalf("clear event %+v", r.Events)
	}
	if got := texts(r); !reflect.DeepEqual(got, []string{"old text", "new"}) {
		t.Fatalf("lines %q", got)
	}
}

func TestPuebloImage(t *testing.T) {
	d := puebloStarted(t)
	d.Decode("<img xch_mode=purehtml>")
	r := d.Decode(`<a href="http://example.org/x"><img src="http://example.org/pics/logo.jpg" alt="The logo" width=120 height="60" align=Left></a><BR>`)
	if len(r.Lines) != 1 || len(r.Lines[0].Spans) != 1 {
		t.Fatalf("lines %+v", r.Lines)
	}
	sp := r.Lines[0].Spans[0]
	want := &Image{Src: "http://example.org/pics/logo.jpg", Alt: "The logo", Width: 120, Height: 60, Align: "left", Source: "pueblo"}
	if !reflect.DeepEqual(sp.Image, want) || sp.Text != "The logo" || sp.Link == nil || sp.Link.URL != "http://example.org/x" {
		t.Fatalf("image span %+v (image %+v)", sp, sp.Image)
	}
	// no alt text: the file name in brackets, for a head that cannot draw the picture
	r = d.Decode(`<img src="http://example.org/mush.jpg"><BR>`)
	if got := texts(r); !reflect.DeepEqual(got, []string{"[mush.jpg]"}) {
		t.Fatalf("fallback text %q", got)
	}
	// an image never merges with the text around it
	r = d.Decode(`a<img src="http://example.org/b.png">c<BR>`)
	if n := len(r.Lines[0].Spans); n != 3 {
		t.Fatalf("spans %+v", r.Lines[0].Spans)
	}
	// a source that is not there is ignored, not drawn
	r = d.Decode(`<img>x<BR>`)
	if got := texts(r); !reflect.DeepEqual(got, []string{"x"}) {
		t.Fatalf("img without src %q", got)
	}
	// limits
	long := strings.Repeat("a", 3000)
	r = d.Decode(`<img src="http://e.org/` + long + `" width=99999><BR>`)
	if im := r.Lines[0].Spans[0].Image; len(im.Src) > maxImageSrc || im.Width != maxImageSide {
		t.Fatalf("limits not applied: %d bytes, width %d", len(im.Src), im.Width)
	}
}

func TestPuebloBlocksAndTables(t *testing.T) {
	d := puebloStarted(t)
	got := feed(d, "<img xch_mode=purehtml>",
		"<h1>Title</h1>body text<BR>",
		"<table><tr><th>Name</th><th>Qty</th></tr><tr><td>apple</td><td>3</td></tr></table>",
		"<ul><li>one<li>two</ul>",
		"")
	want := []string{"Title", "body text", "Name  Qty", "apple  3", "• one", "• two"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lines\n got %q\nwant %q", got, want)
	}
}

// Inside <pre> the spaces are kept; elsewhere a joined line does not start with one.
func TestPureHTMLWhiteSpace(t *testing.T) {
	d := puebloStarted(t)
	got := feed(d, "<img xch_mode=purehtml>", "<pre>Name      Idle<BR>", "Bob        5s<BR></pre>", "   indented<BR>")
	want := []string{"Name      Idle", "Bob        5s", "indented"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lines %q, want %q", got, want)
	}
	if got := feed(d, "a&nbsp;&nbsp;b<BR>"); got[0] != "a\u00a0\u00a0b" {
		t.Fatalf("&nbsp; must survive as a non-breaking space: %q", got)
	}
}

func TestMXPNobrJoinsNextLine(t *testing.T) {
	d := mxpDecoder()
	if r := d.Decode("<nobr>first"); len(r.Lines) != 0 || !d.Pending() {
		t.Fatalf("a line ending after <NOBR> carries over: %+v", r)
	}
	if got := texts(d.Decode("second")); !reflect.DeepEqual(got, []string{"firstsecond"}) {
		t.Fatalf("joined %q", got)
	}
	if got := texts(d.Decode("third")); !reflect.DeepEqual(got, []string{"third"}) {
		t.Fatalf("only the next newline is dropped: %q", got)
	}
}

func TestMXPImage(t *testing.T) {
	d := mxpDecoder()
	r := d.Decode(sec + `<image FName=hp.png URL="http://example.org/art" H=32 W=64 ALIGN=bottom>`)
	if len(r.Lines) != 1 || len(r.Lines[0].Spans) != 1 {
		t.Fatalf("lines %+v", r.Lines)
	}
	got := r.Lines[0].Spans[0]
	want := &Image{Src: "http://example.org/art/hp.png", Width: 64, Height: 32, Align: "bottom", Source: "mxp"}
	if !reflect.DeepEqual(got.Image, want) || got.Text != "[hp.png]" {
		t.Fatalf("image %+v text %q", got.Image, got.Text)
	}
}
