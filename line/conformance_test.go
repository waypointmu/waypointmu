// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"reflect"
	"strings"
	"testing"
)

// docs/design/10b-mxp-pueblo-conformance.md: each test below is a behaviour that review found wrong.

func firstLink(t *testing.T, r Result) *Link {
	t.Helper()
	for _, l := range r.Lines {
		for _, s := range l.Spans {
			if s.Link != nil {
				return s.Link
			}
		}
	}
	t.Fatalf("no link in %q", texts(r))
	return nil
}

func TestEntitiesInAttributes(t *testing.T) {
	d := mxpDecoder()
	if l := firstLink(t, d.Decode(sec+`<send "get &amp; go">x</send>`)); l.Action != "get & go" {
		t.Fatalf("command %q", l.Action)
	}
	// &text; is filled in when the element ends, after the other entities
	if l := firstLink(t, d.Decode(sec+`<send href="GET &quot;&text;&quot;">sword</send>`)); l.Action != `GET "sword"` {
		t.Fatalf("command %q", l.Action)
	}
	// a game's own entity, in an attribute
	d.Decode(sec + `<!ENTITY who "Bob">`)
	if l := firstLink(t, d.Decode(sec+`<send href="tell &who; hi">x</send>`)); l.Action != "tell Bob hi" {
		t.Fatalf("command %q", l.Action)
	}
	// the result is never split or expanded again
	if l := firstLink(t, d.Decode(sec+`<send href="a &amp;lt; b">x</send>`)); l.Action != "a &lt; b" {
		t.Fatalf("command %q", l.Action)
	}
	// Pueblo's links too
	p := puebloStarted(t)
	p.Decode("<img xch_mode=purehtml>")
	if l := firstLink(t, p.Decode(`<a xch_cmd="say &quot;hi&quot;">x</a><BR>`)); l.Action != `say "hi"` {
		t.Fatalf("pueblo command %q", l.Action)
	}
}

func TestElementEmptyKeyword(t *testing.T) {
	d := mxpDecoder()
	d.Decode(sec + `<!ELEMENT RDesc EMPTY FLAG='RoomDesc'>`)
	r := d.Decode(sec + `<RDesc>`)
	if got := strings.Join(texts(r), "|"); strings.Contains(got, "EMPTY") {
		t.Fatalf("EMPTY is a keyword, not the definition: %q", got)
	}
	d.Decode(sec + `<!ELEMENT Hp '<b>' FLAG='Set hp'>`)
	r = d.Decode(sec + `<Hp>12</Hp>`)
	if got := texts(r); !reflect.DeepEqual(got, []string{"12"}) {
		t.Fatalf("a real definition still works: %q", got)
	}
}

func TestNamedEntities(t *testing.T) {
	m := mxpDecoder()
	if got := texts(m.Decode("caf&eacute; &copy; &hellip; &#8364; &Eacute; &bogus;")); got[0] != "café © … € É &bogus;" {
		t.Fatalf("mxp %q", got)
	}
	p := puebloStarted(t)
	p.Decode("<img xch_mode=purehtml>")
	if got := texts(p.Decode("a&nbsp;b &mdash; &pound;5<BR>")); got[0] != "a\u00a0b — £5" {
		t.Fatalf("pueblo %q", got)
	}
	// a surrogate or a C1 control is not a character
	if got := texts(m.Decode("&#xD800;&#150;")); got[0] != "\uFFFD\uFFFD" {
		t.Fatalf("numeric %q", got)
	}
}

func TestExpireWithoutName(t *testing.T) {
	d := mxpDecoder()
	r := d.Decode(sec + `<send href=a expire=one>A</send> <send href=b>B</send> <send href=c expire=two>C</send>`)
	if n := countLinks(r.Lines[0]); n != 3 {
		t.Fatalf("links %d", n)
	}
	r = d.Decode(sec + `<send href=a expire=one>A</send><send href=b>B</send><send href=c expire=two>C</send><expire one>`)
	if n := countLinks(r.Lines[0]); n != 2 {
		t.Fatalf("a named expire strips that group only: %d links", n)
	}
	r = d.Decode(sec + `<send href=a expire=one>A</send><send href=b>B</send><send href=c expire=two>C</send><expire>`)
	if n := countLinks(r.Lines[0]); n != 1 || r.Lines[0].Spans[len(r.Lines[0].Spans)-1].Link != nil {
		t.Fatalf("an unnamed <EXPIRE> strips every named link and no other: %d links", n)
	}
}

func countLinks(l Line) int {
	n := 0
	for _, s := range l.Spans {
		if s.Link != nil {
			n++
		}
	}
	return n
}

func TestLinkSchemes(t *testing.T) {
	p := puebloStarted(t)
	p.Decode("<img xch_mode=purehtml>")
	r := p.Decode(`<a href="javascript:alert(1)">bad</a> <a href="https://example.org/">good</a> <a href="file:///etc/passwd">file</a><BR>`)
	if n := countLinks(r.Lines[0]); n != 1 {
		t.Fatalf("only the https link may open: %d links in %+v", n, r.Lines[0].Spans)
	}
	if got := texts(r)[0]; got != "bad good file" {
		t.Fatalf("the text of a refused link stays: %q", got)
	}
	warned := 0
	for _, e := range r.Events {
		if _, ok := e.(WarningEvent); ok {
			warned++
		}
	}
	if warned == 0 {
		t.Fatal("a refused link is reported")
	}
	m := mxpDecoder()
	if n := countLinks(only(t, m.Decode(sec+`<a href="javascript:x">t</a>`))); n != 0 {
		t.Fatal("MXP's <A> follows the same rule")
	}
}

func TestUnknownSecureTagIsShown(t *testing.T) {
	d := mxpDecoder()
	r := d.Decode(sec + `<frobnicate>x</frobnicate>`)
	if got := texts(r)[0]; got != "<frobnicate>x</frobnicate>" {
		t.Fatalf("an unknown tag is shown as the text it is: %q", got)
	}
	warned := 0
	for i := 0; i < 3; i++ {
		for _, e := range d.Decode(sec + `<frobnicate>`).Events {
			if _, ok := e.(WarningEvent); ok {
				warned++
			}
		}
	}
	for _, e := range r.Events {
		if _, ok := e.(WarningEvent); ok {
			warned++
		}
	}
	if warned != 1 {
		t.Fatalf("one warning per tag name, got %d", warned)
	}
}

func TestVersionWithStyle(t *testing.T) {
	d := mxpDecoder()
	if r := d.Decode(sec + `<version 7>`); len(r.Replies) != 0 {
		t.Fatalf("<VERSION n> sets the style and is not answered: %q", r.Replies)
	}
	r := d.Decode(sec + `<version>`)
	if len(r.Replies) != 1 || !strings.HasSuffix(r.Replies[0], " STYLE=7>") {
		t.Fatalf("reply %q", r.Replies)
	}
}

func TestSupportAttributes(t *testing.T) {
	d := mxpDecoder()
	r := d.Decode(sec + `<support send.href send.nonsense image.t bogus.x>`)
	want := "\x1b[1z<SUPPORTS +send.href -send.nonsense +image.t -bogus.x>"
	if len(r.Replies) != 1 || r.Replies[0] != want {
		t.Fatalf("support reply %q, want %q", r.Replies, want)
	}
}

func TestHeadingsAndRuleOnOpenLines(t *testing.T) {
	d := mxpDecoder()
	r := d.Decode("<h1>Head</h1> text")
	if got := texts(r)[0]; got != "Head text" {
		t.Fatalf("headings are open tags: %q", got)
	}
}

// In purehtml a newline inside <pre> still ends the line, unless a tag just did.
func TestPureHTMLPreNewline(t *testing.T) {
	d := puebloStarted(t)
	got := feed(d, "<img xch_mode=purehtml>", "<pre>one", "two<BR>", "three</pre>")
	want := []string{"one", "two", "three"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("lines %q, want %q", got, want)
	}
}

func TestClearNamesSeveralThings(t *testing.T) {
	d := puebloStarted(t)
	r := d.Decode(`<img xch_mode=purehtml><XCH_PAGE CLEAR="LINKS PLUGINS">`)
	var what []string
	for _, e := range r.Events {
		if c, ok := e.(ClearEvent); ok {
			what = append(what, c.What)
		}
	}
	if !reflect.DeepEqual(what, []string{"links", "plugins"}) {
		t.Fatalf("clear events %q", what)
	}
}

func TestTagLengthCap(t *testing.T) {
	d := mxpDecoder()
	long := "<b " + strings.Repeat("x", maxTag) + ">y"
	if got := texts(d.Decode(long))[0]; got != long {
		t.Fatalf("an over-long tag is text: %d bytes shown of %d", len(got), len(long))
	}
}
