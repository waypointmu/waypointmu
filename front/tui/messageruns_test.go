// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/ui"
)

func msgRun(text string, kv ...any) ui.Value {
	m := map[string]ui.Value{"text": text}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

func drawMessages(w, h int, rows ...ui.Value) *Buffer {
	n := &ui.Node{ID: "m", Widget: "log", Props: map[string]ui.Value{"role": "messages", "rows": rows}}
	c := &composer{b: NewBuffer(w, h), p: palette{}}
	c.b.Clip(Rect{W: w, H: h})
	c.messages(n, Rect{W: w, H: h})
	return c.b
}

func row(text string, runs ...ui.Value) ui.Value {
	m := map[string]ui.Value{"who": "A", "text": text}
	if runs != nil {
		m["runs"] = runs
	}
	return m
}

func lineText(b *Buffer, y int) string {
	var sb strings.Builder
	for x := 0; x < b.W; x++ {
		if c := b.Cells[y*b.W+x]; !c.Cont && c.R != 0 {
			sb.WriteRune(c.R)
		}
	}
	return strings.TrimRight(sb.String(), " ")
}

func TestMessageRunsDrawColour(t *testing.T) {
	b := drawMessages(40, 2, row(" red plain", msgRun(" ", "bold", true), msgRun("red", "fg", 1.0), msgRun(" plain", "fg", "#102030", "bg", 300.0, "underline", true)))
	if got := lineText(b, 0); got != "A red plain" {
		t.Fatalf("text %q", got)
	}
	cells := b.Cells
	if c := cells[3]; !c.HasFG || c.FG != display.Xterm256(1) || c.Attr&Bold != 0 {
		t.Errorf("red cell %+v", c)
	}
	if c := cells[1]; c.Attr&Bold == 0 || c.HasFG {
		t.Errorf("bold space %+v", c)
	}
	if c := cells[8]; c.FG != (display.RGB{R: 0x10, G: 0x20, B: 0x30}) || c.BG != display.Xterm256(255) || !c.HasBG || c.Attr&Underline == 0 {
		t.Errorf("hex cell %+v", c)
	}
}

func TestMessageRunsWrapKeepsStyle(t *testing.T) {
	b := drawMessages(12, 4, row(" aaaa bbbb cccc", msgRun(" aaaa ", "fg", 2.0), msgRun("bbbb cccc", "fg", 4.0, "inverse", true)))
	var blue, green int
	for y := 0; y < 4; y++ {
		for x := 0; x < 12; x++ {
			c := b.Cells[y*12+x]
			switch {
			case c.R == 'b' && c.FG == display.Xterm256(4) && c.Attr&Reverse != 0:
				blue++
			case c.R == 'a' && c.FG == display.Xterm256(2):
				green++
			}
		}
	}
	if blue != 4 || green != 4 {
		t.Fatalf("blue %d green %d", blue, green)
	}
	if lineText(b, 1) == "" {
		t.Errorf("did not wrap: %q", lineText(b, 1))
	}
}

func TestMessageRunsWide(t *testing.T) {
	b := drawMessages(10, 2, row(" 日本語", msgRun(" "), msgRun("日本語", "fg", 3.0)))
	if c := b.Cells[2]; c.R != '日' || c.FG != display.Xterm256(3) {
		t.Fatalf("wide cell %+v", c)
	}
}

func TestMessageRunsFallBack(t *testing.T) {
	plain := row(" hello")
	want := lineText(drawMessages(30, 1, plain), 0)
	for name, runs := range map[string][]ui.Value{
		"mismatch": {msgRun(" hellO", "fg", 1.0)},
		"empty":    {},
		"notobj":   {"x"},
		"notext":   {map[string]ui.Value{"fg": 1.0}},
		"short":    {msgRun(" hel", "fg", 1.0)},
	} {
		b := drawMessages(30, 1, row(" hello", runs...))
		if runs != nil && len(runs) == 0 {
			b = drawMessages(30, 1, map[string]ui.Value{"who": "A", "text": " hello", "runs": runs})
		}
		if got := lineText(b, 0); got != want {
			t.Errorf("%s: %q want %q", name, got, want)
		}
		for _, c := range b.Cells {
			if c.HasFG && c.R == 'h' {
				t.Errorf("%s: coloured fallback", name)
			}
		}
	}
	many := make([]ui.Value, maxMessageRuns+1)
	for i := range many {
		many[i] = msgRun("x", "fg", 1.0)
	}
	if _, ok := (palette{}).messageRuns(many, strings.Repeat("x", len(many))); ok {
		t.Error("too many runs accepted")
	}
	big := strings.Repeat("x", maxMessageText+1)
	if _, ok := (palette{}).messageRuns([]ui.Value{msgRun(big)}, big); ok {
		t.Error("oversized text accepted")
	}
}

func TestMessageRunsIgnoreBadColours(t *testing.T) {
	r, ok := (palette{}).messageRuns([]ui.Value{msgRun("a", "fg", "red", "bg", "#12", "zzz", 1.0), msgRun("b", "fg", -5.0)}, "ab")
	if !ok || r[0].st.HasFG || r[0].st.HasBG || r[1].st.FG != display.Xterm256(0) {
		t.Fatalf("%+v %v", r, ok)
	}
}

// A monochrome terminal gets no colour escapes from runs, only attributes.
func TestMessageRunsMonochrome(t *testing.T) {
	b := drawMessages(20, 1, row("hi", msgRun("hi", "fg", 1.0, "bg", 2.0, "bold", true)))
	var out strings.Builder
	r := NewRenderer(&out, display.Caps{Depth: display.DepthMono, UTF8: true})
	sgr := r.sgr(b.Cells[1])
	if strings.Contains(sgr, "38") || strings.Contains(sgr, "48") {
		t.Errorf("mono sgr %q", sgr)
	}
}
