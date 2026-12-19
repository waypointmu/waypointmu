// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"strings"
	"testing"
)

const sec = "\x1b[1z" // MXP secure line

func mxpDecoder() *Decoder {
	d := NewDecoder(Options{Client: "wpmu", Version: "0.1"})
	d.EnableMXP(true)
	return d
}

func texts(r Result) []string {
	var out []string
	for _, l := range r.Lines {
		out = append(out, l.Text())
	}
	return out
}

func only(t *testing.T, r Result) Line {
	t.Helper()
	if len(r.Lines) != 1 {
		t.Fatalf("lines = %q, want one", texts(r))
	}
	return r.Lines[0]
}

func spanWith(l Line, text string) *Span {
	for i := range l.Spans {
		if strings.Contains(l.Spans[i].Text, text) {
			return &l.Spans[i]
		}
	}
	return nil
}

func TestPlainAndSGR(t *testing.T) {
	d := NewDecoder(Options{})
	l := only(t, d.Decode("a\x1b[1;31mred\x1b[0m \x1b[38;2;1;2;3mrgb\x1b[48;5;200mx"))
	if l.Text() != "ared rgbx" {
		t.Fatalf("text %q", l.Text())
	}
	if s := spanWith(l, "red"); s.Attr&Bold == 0 || s.Fg != IndexColor(1) {
		t.Fatalf("red span %+v", s)
	}
	if s := spanWith(l, "rgb"); s.Fg != RGBColor(0x010203) {
		t.Fatalf("rgb span %+v", s)
	}
	if s := spanWith(l, "x"); s.Bg != IndexColor(200) {
		t.Fatalf("bg span %+v", s)
	}
	// without MXP, tags are text
	if got := only(t, d.Decode("<b>x</b>")).Text(); got != "<b>x</b>" {
		t.Fatalf("no-MXP text %q", got)
	}
}

func TestOpenTags(t *testing.T) {
	cases := []struct {
		in   string
		text string
		attr Attr
		fg   Color
	}{
		{"<b>t</b>", "t", Bold, Color{}},
		{"<bold>t</bold>", "t", Bold, Color{}},
		{"<strong>t</strong>", "t", Bold, Color{}},
		{"<h>t</h>", "t", Bold, Color{}},
		{"<high>t</high>", "t", Bold, Color{}},
		{"<i>t</i>", "t", Italic, Color{}},
		{"<em>t</em>", "t", Italic, Color{}},
		{"<u>t</u>", "t", Underline, Color{}},
		{"<s>t</s>", "t", Strike, Color{}},
		{"<color fore=red>t</color>", "t", 0, RGBColor(0xFF0000)},
		{"<c #00ff00>t</c>", "t", 0, RGBColor(0x00FF00)},
		{"<font face=Arial size=20 color=blue>t</font>", "t", 0, RGBColor(0x0000FF)},
	}
	for _, c := range cases {
		d := mxpDecoder()
		l := only(t, d.Decode("x"+c.in+"y"))
		if l.Text() != "x"+c.text+"y" {
			t.Errorf("%s: text %q", c.in, l.Text())
			continue
		}
		s := spanWith(l, c.text)
		if s.Attr != c.attr || s.Fg != c.fg {
			t.Errorf("%s: span %+v", c.in, s)
		}
		if last := l.Spans[len(l.Spans)-1]; last.Attr != 0 || last.Fg != (Color{}) {
			t.Errorf("%s: style leaked past the closing tag: %+v", c.in, last)
		}
	}
}

func TestBreaks(t *testing.T) {
	d := mxpDecoder()
	r := d.Decode("one<br>two<sbr>three")
	if got := texts(r); len(got) != 2 || got[0] != "one" || got[1] != "two three" {
		t.Fatalf("br/sbr: %q", got)
	}
	r = d.Decode(sec + "a<hr>b")
	if got := texts(r); len(got) != 3 || r.Lines[1].Spans[0].Tags[0] != "hr" {
		t.Fatalf("hr: %q", got)
	}
	r = d.Decode("<p>para</p>after")
	if got := texts(r); len(got) != 2 || got[0] != "para" || got[1] != "after" {
		t.Fatalf("p: %q", got)
	}
}

func TestSendSecureOnly(t *testing.T) {
	d := mxpDecoder()
	l := only(t, d.Decode(`<send href="kill orc">orc</send>`))
	if l.Text() != `<send href="kill orc">orc</send>` || spanWith(l, "orc").Link != nil {
		t.Fatalf("SEND on an open line must stay text: %q", l.Text())
	}
	r := d.Decode(sec + `look <send href="kill orc|look orc" hint="Orc menu|Kill|Look">orc</send> here`)
	l = only(t, r)
	if l.Text() != "look orc here" {
		t.Fatalf("text %q", l.Text())
	}
	lk := spanWith(l, "orc").Link
	if lk == nil || lk.Kind != LinkSend || lk.Action != "kill orc" || len(lk.Hrefs) != 2 || lk.Hint != "Orc menu" || lk.Hints[1] != "Look" {
		t.Fatalf("link %+v", lk)
	}
	if spanWith(l, "here").Link != nil {
		t.Fatal("link leaked past </send>")
	}
	var tag TagEvent
	for _, e := range r.Events {
		if te, ok := e.(TagEvent); ok {
			tag = te
		}
	}
	if tag.Tag != "send" || tag.Text != "orc" || len(tag.Actions) != 2 {
		t.Fatalf("mudlet tag event %+v", tag)
	}
}

func TestSendDefaultsAndPrompt(t *testing.T) {
	d := mxpDecoder()
	l := only(t, d.Decode(sec+`<send>north</send> <send href="say &text;" prompt>hi</send>`))
	if lk := spanWith(l, "north").Link; lk.Action != "north" {
		t.Fatalf("href from text: %+v", lk)
	}
	if lk := spanWith(l, "hi").Link; lk.Kind != LinkPrompt || lk.Action != "say hi" {
		t.Fatalf("prompt link: %+v", lk)
	}
}

func TestLinkIsLiteralInput(t *testing.T) {
	d := mxpDecoder()
	l := only(t, d.Decode(sec+`<send href="say a%;/quit">x</send>`))
	lk := spanWith(l, "x").Link
	if len(lk.Hrefs) != 1 || lk.Action != "say a%;/quit" || lk.Kind != LinkSend {
		t.Fatalf("a link command must stay one literal line for the send boundary: %+v", lk)
	}
}

func TestSecureTagsOnOpenLineAreText(t *testing.T) {
	d := mxpDecoder()
	for _, in := range []string{`<!ENTITY hp 10>`, `<a href="http://x">x</a>`, `<!ELEMENT boom '<send>'>`, `<expire x>`, `<version>`} {
		r := d.Decode(in)
		if got := only(t, r).Text(); got != in {
			t.Errorf("%s: open line acted on a secure tag: %q", in, got)
		}
		if len(r.Replies) != 0 {
			t.Errorf("%s: replied on an open line", in)
		}
	}
	if _, ok := d.Entity("hp"); ok {
		t.Fatal("entity defined from an open line")
	}
}

func TestTempSecureOneTagOnly(t *testing.T) {
	d := mxpDecoder()
	l := only(t, d.Decode("\x1b[4z<send>a</send><send>b</send>"))
	if spanWith(l, "a").Link == nil {
		t.Fatal("temp secure did not allow the first tag")
	}
	if !strings.Contains(l.Text(), "<send>b</send>") {
		t.Fatalf("temp secure leaked to the next tag: %q", l.Text())
	}
}

func TestLockedAndModes(t *testing.T) {
	d := mxpDecoder()
	if got := only(t, d.Decode("\x1b[2z<b>x</b> &lt;")).Text(); got != "<b>x</b> &lt;" {
		t.Fatalf("locked line parsed: %q", got)
	}
	if got := only(t, d.Decode("<b>y</b>")).Text(); got != "y" {
		t.Fatalf("mode did not revert to open after the locked line: %q", got)
	}
	d.Decode("\x1b[6z")
	l := only(t, d.Decode("<send>go</send>"))
	if spanWith(l, "go").Link == nil {
		t.Fatal("lock secure (6) did not persist")
	}
	d.Decode("\x1b[3z")
	if !strings.Contains(only(t, d.Decode("<send>go</send>")).Text(), "<send>") {
		t.Fatal("reset (3) did not return to open")
	}
	r := d.Decode("\x1b[20z")
	if me, ok := r.Events[0].(ModeEvent); !ok || me.Mode != 20 {
		t.Fatalf("user mode event %+v", r.Events)
	}
}

func TestForcedWithoutNegotiationIsOpenOnly(t *testing.T) {
	d := NewDecoder(Options{MXP: On})
	l := only(t, d.Decode(sec+"<b>x</b> <send>y</send>"))
	if spanWith(l, "x").Attr&Bold == 0 {
		t.Fatal("forced MXP should still parse open tags")
	}
	if !strings.Contains(l.Text(), "<send>y</send>") {
		t.Fatalf("forced MXP must never go secure: %q", l.Text())
	}
}

func TestOffNeverParses(t *testing.T) {
	d := NewDecoder(Options{MXP: Off})
	d.EnableMXP(true)
	if got := only(t, d.Decode("<b>x</b>")).Text(); got != "<b>x</b>" {
		t.Fatalf("mxp=off parsed: %q", got)
	}
}

func TestEntities(t *testing.T) {
	d := mxpDecoder()
	r := d.Decode(sec + `<!ENTITY hp 40 PUBLISH><!ENTITY Name "Bob"> &lt;&hp;&gt; &name; &#65;&#x42; &nope;`)
	if got := only(t, r).Text(); got != " <40> Bob AB &nope;" {
		t.Fatalf("text %q", got)
	}
	ev := r.Events[0].(EntityEvent)
	if ev.Name != "hp" || ev.Value != "40" || !ev.Publish {
		t.Fatalf("entity event %+v", ev)
	}
	d.Decode(sec + `<!ENTITY items sword ADD><!ENTITY items shield ADD><!ENTITY items sword REMOVE>`)
	if v, _ := d.Entity("items"); v != "shield" {
		t.Fatalf("ADD/REMOVE gave %q", v)
	}
	d.Decode(sec + `<!ENTITY hp DELETE>`)
	if _, ok := d.Entity("hp"); ok {
		t.Fatal("DELETE kept the entity")
	}
	d.Decode(sec + `<var gold PUBLISH>120</var> gold`)
	if v, _ := d.Entity("gold"); v != "120" {
		t.Fatalf("VAR set %q", v)
	}
}

func TestElements(t *testing.T) {
	d := mxpDecoder()
	d.Decode(sec + `<!ELEMENT ex "<send href='go &dir;'>" ATT='dir' FLAG='set lastexit'>`)
	r := d.Decode(sec + `Exits: <ex north>N</ex>`)
	l := only(t, r)
	if l.Text() != "Exits: N" {
		t.Fatalf("text %q", l.Text())
	}
	if lk := spanWith(l, "N").Link; lk == nil || lk.Action != "go north" {
		t.Fatalf("element link %+v", lk)
	}
	if v, _ := d.Entity("lastexit"); v != "N" {
		t.Fatalf("FLAG entity %q", v)
	}
	var got []string
	for _, e := range r.Events {
		switch v := e.(type) {
		case ElementEvent:
			got = append(got, "element:"+v.Name+":"+v.Attrs["dir"]+":"+v.Text)
		case TagEvent:
			got = append(got, "tag:"+v.Tag)
		}
	}
	if strings.Join(got, ",") != "tag:send,element:ex:north:N,tag:ex" {
		t.Fatalf("events %q", got)
	}
	// OPEN elements work on open lines; secure ones don't
	d.Decode(sec + `<!ELEMENT warn '<color red>' OPEN>`)
	if s := spanWith(only(t, d.Decode("<warn>!</warn>")), "!"); s.Fg != RGBColor(0xFF0000) {
		t.Fatalf("open element %+v", s)
	}
	if !strings.Contains(only(t, d.Decode("<ex south>S</ex>")).Text(), "<ex south>") {
		t.Fatal("secure element acted on an open line")
	}
}

func TestExpire(t *testing.T) {
	d := mxpDecoder()
	r := d.Decode(sec + `<send expire=menu>a</send><br><expire menu>`)
	for _, l := range r.Lines {
		for _, s := range l.Spans {
			if s.Link != nil {
				t.Fatalf("expired link kept: %+v", s)
			}
		}
	}
	if _, ok := r.Events[len(r.Events)-1].(ExpireEvent); !ok {
		t.Fatalf("no expire event: %+v", r.Events)
	}
}

func TestVersionAndSupport(t *testing.T) {
	d := mxpDecoder()
	r := d.Decode(sec + "<version><support send sound color.fore>")
	if len(r.Replies) != 2 || r.Replies[0] != "\x1b[1z<VERSION MXP=1.0 CLIENT=wpmu VERSION=0.1>" {
		t.Fatalf("version reply %q", r.Replies)
	}
	if r.Replies[1] != "\x1b[1z<SUPPORTS +send -sound +color.fore>" {
		t.Fatalf("support reply %q", r.Replies[1])
	}
}

func TestWave2Ignored(t *testing.T) {
	d := mxpDecoder()
	r := d.Decode(sec + `<gauge hp><sound boom.wav>text`)
	if only(t, r).Text() != "text" || len(r.Events) != 2 {
		t.Fatalf("wave-2 tags: %q %+v", texts(r), r.Events)
	}
}

func TestLimits(t *testing.T) {
	d := NewDecoder(Options{Limits: Limits{Entities: 2, EntityBytes: 4, Elements: 1, Depth: 2, Stack: 3}})
	d.EnableMXP(true)
	d.Decode(sec + `<!ENTITY a 1><!ENTITY b 2><!ENTITY c 123456>`)
	if _, ok := d.Entity("a"); ok {
		t.Fatal("oldest entity not dropped")
	}
	if v, _ := d.Entity("c"); v != "1234" {
		t.Fatalf("entity not truncated: %q", v)
	}
	d = NewDecoder(Options{Limits: Limits{Entities: 2, EntityBytes: 64, Elements: 1, Depth: 2, Stack: 3}})
	d.EnableMXP(true)
	d.Decode(sec + `<!ELEMENT loop '<loop>'>`)
	r := d.Decode(sec + `<loop>`)
	found := false
	for _, e := range r.Events {
		if _, ok := e.(WarningEvent); ok {
			found = true
		}
	}
	if !found {
		t.Fatal("recursive element not stopped")
	}
	r = d.Decode("<b><b><b><b><b>deep")
	if got := only(t, r).Text(); got != "deep" {
		t.Fatalf("stack cap: %q", got)
	}
}

// A tag opened on a secure line stays open across newlines until the game closes it; a tag opened
// in open mode closes at the end of its line.
func TestTagsAtLineEnd(t *testing.T) {
	d := mxpDecoder()
	d.Decode(sec + `<send>open`)
	l := only(t, d.Decode("next"))
	if l.Spans[0].Link == nil {
		t.Fatal("a SEND from a secure line must go on across the newline")
	}
	d.Decode(sec + `</send>`)
	if l := only(t, d.Decode("after")); l.Spans[0].Link != nil {
		t.Fatal("the SEND was closed")
	}
	d.Decode("<b>bold")
	l = only(t, d.Decode("plain"))
	if l.Spans[0].Attr&Bold != 0 {
		t.Fatal("a tag opened in open mode must close at the end of its line")
	}
}

func TestPuebloHandshakeAndHTML(t *testing.T) {
	d := NewDecoder(Options{})
	r := d.Decode("This world is Pueblo 1.10 Enhanced.")
	if len(r.Replies) != 1 || r.Replies[0] != "PUEBLOCLIENT 1.10" || !d.Pueblo() {
		t.Fatalf("handshake %+v", r)
	}
	if only(t, r).Text() != "This world is Pueblo 1.10 Enhanced." {
		t.Fatal("banner must still be shown")
	}
	if got := only(t, d.Decode("<b>plain</b>")).Text(); got != "<b>plain</b>" {
		t.Fatalf("before the HTML switch tags are text: %q", got)
	}
	d.Decode("</xch_mudtext>")
	l := only(t, d.Decode(`<b>bold</b> <a xch_cmd="look" xch_hint="Look">here</a> &amp; <font color=red>crimson</font><weird>w</weird>`))
	if l.Text() != "bold here & crimsonw" {
		t.Fatalf("html text %q", l.Text())
	}
	if lk := spanWith(l, "here").Link; lk == nil || lk.Kind != LinkSend || lk.Action != "look" || lk.Hint != "Look" || lk.Source != "pueblo" {
		t.Fatalf("pueblo link %+v", lk)
	}
	if spanWith(l, "bold").Attr&Bold == 0 || spanWith(l, "crimson").Fg != RGBColor(0xFF0000) {
		t.Fatal("pueblo styles")
	}
	r = d.Decode("<ul><li>a<li>b</ul><ol><li>c</ol>")
	if got := strings.Join(texts(r), "|"); got != "|• a|• b|1. c" && got != "• a|• b|1. c" {
		t.Fatalf("lists %q", got)
	}
	d.Decode("<xch_mudtext>")
	if got := only(t, d.Decode("<b>x</b>")).Text(); got != "<b>x</b>" {
		t.Fatalf("xch_mudtext switch back: %q", got)
	}
}

func TestPuebloVariantsAndNeverBoth(t *testing.T) {
	for _, banner := range []string{"this world is pueblo 2.50 enhanced", "This world is Pueblo 1.0 Enhanced"} {
		d := NewDecoder(Options{})
		if r := d.Decode(banner); len(r.Replies) != 1 {
			t.Errorf("%q not detected", banner)
		}
	}
	d := mxpDecoder()
	if r := d.Decode("This world is Pueblo 1.10 Enhanced."); len(r.Replies) != 0 {
		t.Fatal("Pueblo answered while MXP is on")
	}
	d = NewDecoder(Options{Pueblo: Off})
	if r := d.Decode("This world is Pueblo 1.10 Enhanced."); len(r.Replies) != 0 {
		t.Fatal("pueblo=off answered")
	}
	d = NewDecoder(Options{})
	for range 50 {
		d.Decode("hello")
	}
	if r := d.Decode("This world is Pueblo 1.10 Enhanced."); len(r.Replies) != 0 {
		t.Fatal("banner detected after the first 50 lines")
	}
}

func TestDisconnectResets(t *testing.T) {
	d := mxpDecoder()
	d.Decode(sec + `<!ENTITY hp 9><b>x`)
	d.Disconnect()
	if _, ok := d.Entity("hp"); ok || d.MXP() {
		t.Fatal("disconnect kept state")
	}
}
