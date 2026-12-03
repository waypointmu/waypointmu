// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"

	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// format is Mudlet's character format (TChar flags and colours). A nil colour is the console's
// default colour.
type format struct {
	fg, bg                                             *proto.Color
	bold, italic, underline, strike, overline, reverse bool
	link                                               string
}

type cell struct {
	r rune
	f format
}

// mline is one line of a console buffer.
type mline struct {
	cells  []cell
	prompt bool
	gagged bool // deleteLine
	shown  bool // already handed to the display
}

func (l *mline) text() string {
	var b strings.Builder
	for _, c := range l.cells {
		b.WriteRune(c.r)
	}
	return b.String()
}

// point is a buffer position: x is a character (rune) column, y an absolute line number.
type point struct{ x, y int }

// console models a Mudlet TConsole: a buffer of styled lines, the user cursor (mUserCursor), the
// selection (P_begin, P_end) and the current format (mFormatCurrent) that echo and insertText use.
// Line numbers are absolute (Mudlet's): the buffer keeps the last max lines and base is the
// number of the first one kept.
type console struct {
	name   string
	lines  []*mline
	base   int
	max    int
	cursor point
	selB   point
	selE   point
	hasSel bool
	cur    format
	// window settings (setWindowWrap, wrap indents, timestamps, scrollTo: -1 follows the end)
	wrap   int
	indent [2]int
	stamps bool
	scroll int
	gen    int // bumped by every change a front end must see (clearWindow)
}

// Mudlet's default console colours (TConsole: mFgColor 192,192,192; mBgColor 0,0,0).
var (
	defaultFg = [3]uint8{192, 192, 192}
	defaultBg = [3]uint8{0, 0, 0}
)

func newConsole(name string, max int) *console {
	c := &console{name: name, max: max, scroll: -1}
	c.lines = []*mline{{}}
	return c
}

// clear empties the buffer (clearWindow): one empty line, the cursor at its start.
func (c *console) clear() {
	c.base = 0
	c.lines = []*mline{{}}
	c.cursor = point{}
	c.deselect()
	c.gen++
}

// wrapAt is the wrap column (Mudlet's default 100).
func (c *console) wrapAt() int {
	if c.wrap <= 0 {
		return 100
	}
	return c.wrap
}

// textAttributes is TConsoleModel::textAttributes: the format of the selection's first character,
// else of the character under the cursor; code 1 when there is none under the cursor, 2 when the
// selection is not valid.
func (c *console) textAttributes() (format, int) {
	p, missing := c.selB, 2
	if !c.hasSel {
		p, missing = c.cursor, 1
	}
	l := c.line(p.y)
	if l == nil || p.x < 0 || p.x >= len(l.cells) {
		return format{}, missing
	}
	return l.cells[p.x].f, 0
}

// last is the number of the last line.
func (c *console) last() int { return c.base + len(c.lines) - 1 }

func (c *console) line(y int) *mline {
	i := y - c.base
	if i < 0 || i >= len(c.lines) {
		return nil
	}
	return c.lines[i]
}

func (c *console) trim() {
	if over := len(c.lines) - c.max; over > 0 {
		c.lines = append([]*mline(nil), c.lines[over:]...)
		c.base += over
	}
}

// newLine starts a new empty last line and returns it.
func (c *console) newLine() *mline {
	l := &mline{}
	c.lines = append(c.lines, l)
	c.trim()
	return l
}

func cellsOf(s string, f format) []cell {
	out := make([]cell, 0, len(s))
	for _, r := range s {
		out = append(out, cell{r, f})
	}
	return out
}

// appendText is Mudlet's echo/print on a console: text goes at the end of the buffer in the
// current format, "\n" starting a new line. It returns the lines it completed or touched.
func (c *console) appendText(text string) {
	parts := strings.Split(text, "\n")
	for i, p := range parts {
		if i > 0 {
			c.newLine()
		}
		if p == "" {
			continue
		}
		l := c.lines[len(c.lines)-1]
		l.cells = append(l.cells, cellsOf(p, c.cur)...)
	}
}

// insertText inserts text at the user cursor in the current format (Mudlet's insertText); the
// cursor stays. A "\n" splits the line there, the rest moving to a new line after it
// (TBuffer::insertInLine then wrapLine) unless inLine is set (the trigger engine's line, where
// Mudlet keeps the line whole and a newline shows as a space here).
func (c *console) insertText(text string, inLine bool) {
	l := c.line(c.cursor.y)
	if l == nil || (c.cursor.y == c.last() && c.cursor.x >= len(l.cells) && !inLine) {
		c.appendText(text)
		return
	}
	x := min(max(c.cursor.x, 0), len(l.cells))
	if inLine || !strings.Contains(text, "\n") {
		ins := cellsOf(strings.ReplaceAll(text, "\n", " "), c.cur)
		l.cells = append(l.cells[:x], append(ins, l.cells[x:]...)...)
		return
	}
	tail := append([]cell(nil), l.cells[x:]...)
	l.cells = l.cells[:x]
	parts := strings.Split(text, "\n")
	at := c.cursor.y - c.base
	cur := l
	for i, p := range parts {
		if i > 0 {
			nl := &mline{}
			at++
			c.lines = append(c.lines[:at], append([]*mline{nl}, c.lines[at:]...)...)
			cur = nl
		}
		cur.cells = append(cur.cells, cellsOf(p, c.cur)...)
	}
	cur.cells = append(cur.cells, tail...)
	c.trim()
}

func (c *console) deselect() { c.hasSel = false; c.selB, c.selE = point{}, point{} }

// selectString is TConsole::select: the numOfMatch-th occurrence of text on the cursor's line.
func (c *console) selectString(text string, n int) int {
	l := c.line(c.cursor.y)
	if l == nil {
		c.deselect()
		return -1
	}
	li := []rune(l.text())
	t := []rune(text)
	begin := -1
	for i := 0; i < n; i++ {
		if len(li) == 0 {
			continue
		}
		begin = runeIndex(li, t, begin+1)
		if begin == -1 {
			c.deselect()
			return -1
		}
	}
	if begin < 0 {
		c.deselect()
		return -1
	}
	c.selB, c.selE, c.hasSel = point{begin, c.cursor.y}, point{begin + len(t), c.cursor.y}, true
	return begin
}

func runeIndex(s, sub []rune, from int) int {
	if from < 0 {
		from = 0
	}
	for i := from; i+len(sub) <= len(s); i++ {
		match := true
		for j := range sub {
			if s[i+j] != sub[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// selectSection is TConsole::selectSection(from, length).
func (c *console) selectSection(from, length int) bool {
	l := c.line(c.cursor.y)
	if from < 0 || l == nil {
		return false
	}
	s := len(l.cells)
	if from > s || from+length > s {
		return false
	}
	c.selB, c.selE, c.hasSel = point{from, c.cursor.y}, point{from + length, c.cursor.y}, true
	return true
}

func (c *console) selectCurrentLine() {
	if l := c.line(c.cursor.y); l != nil {
		c.selectSection(0, len(l.cells))
	}
}

// selected returns the selection's line and range, clamped.
func (c *console) selected() (*mline, int, int, bool) {
	if !c.hasSel {
		return nil, 0, 0, false
	}
	l := c.line(c.selB.y)
	if l == nil {
		return nil, 0, 0, false
	}
	b, e := c.selB.x, c.selE.x
	if c.selE.y != c.selB.y {
		e = len(l.cells)
	}
	b, e = max(0, min(b, len(l.cells))), max(0, min(e, len(l.cells)))
	if e < b {
		b, e = e, b
	}
	return l, b, e, true
}

func (c *console) selection() (string, int, int, bool) {
	l, b, e, ok := c.selected()
	if !ok {
		return "", 0, 0, false
	}
	var s strings.Builder
	for _, ch := range l.cells[b:e] {
		s.WriteRune(ch.r)
	}
	return s.String(), b, e - b, true
}

// apply changes the format of the selected characters.
func (c *console) apply(fn func(*format)) {
	l, b, e, ok := c.selected()
	if !ok {
		return
	}
	for i := b; i < e; i++ {
		fn(&l.cells[i].f)
	}
}

// replace is TConsole::replace: the selection becomes text, in the current format or, with keep,
// the format of the selection's first character. The selection then covers the new text.
func (c *console) replace(text string, keep bool) bool {
	l, b, e, ok := c.selected()
	if !ok {
		return false
	}
	f := c.cur
	if keep && b < len(l.cells) {
		f = l.cells[b].f
	}
	ins := cellsOf(text, f)
	rest := append([]cell(nil), l.cells[e:]...)
	l.cells = append(append(l.cells[:b], ins...), rest...)
	c.selE.x = b + len(ins)
	return true
}

func (c *console) moveCursor(x, y int) bool {
	l := c.line(y)
	if l == nil || x < 0 || x > len(l.cells) {
		return false
	}
	c.cursor = point{x, y}
	return true
}

func (c *console) moveCursorEnd() {
	l := c.lines[len(c.lines)-1]
	c.cursor = point{len(l.cells), c.last()}
}

// As Mudlet 5.x does (ConsoleEdges_spec): a forward range [from, to) and a reversed one, read
// downward from from to just above to, both clipped to the lines the buffer holds, so any int
// range is cheap and a range outside the buffer is empty.
func (c *console) getLines(from, to int) []string {
	lo, hi := c.base, c.last()
	var out []string
	if from <= to {
		for y := max(from, lo); y < to && y <= hi; y++ {
			out = append(out, c.lineText(y))
		}
		return out
	}
	for y := min(from, hi); y > to && y >= lo; y-- {
		out = append(out, c.lineText(y))
	}
	return out
}

func (c *console) lineText(y int) string {
	if l := c.line(y); l != nil {
		return l.text()
	}
	return ""
}

// spansOf converts cells to wire spans (adjacent cells of one format merge).
func spansOf(cells []cell) []proto.Span {
	var out []proto.Span
	for _, ch := range cells {
		sp := proto.Span{S: string(ch.r), Fg: ch.f.fg, Bg: ch.f.bg, B: ch.f.bold, I: ch.f.italic, U: ch.f.underline,
			St: ch.f.strike, Rev: ch.f.reverse, Link: ch.f.link}
		if n := len(out); n > 0 && out[n-1].SameStyle(sp) {
			out[n-1].S += sp.S
		} else {
			out = append(out, sp)
		}
	}
	return out
}

// cellsFromSpans converts wire spans to cells.
func cellsFromSpans(spans []proto.Span) []cell {
	var out []cell
	for _, sp := range spans {
		f := format{fg: sp.Fg, bg: sp.Bg, bold: sp.B, italic: sp.I, underline: sp.U, strike: sp.St, reverse: sp.Rev, link: sp.Link}
		out = append(out, cellsOf(sp.S, f)...)
	}
	return out
}

// The palette for indices 0-255: Mudlet's default 16 ANSI colours (Host.h: Qt's black,
// dark red, ... white), then the 6x6x6 cube and the grey ramp as updateExtendedAnsiColorsInTable
// builds them.
var ansi16 = [16][3]uint8{
	{0, 0, 0}, {128, 0, 0}, {0, 128, 0}, {128, 128, 0}, {0, 0, 128}, {128, 0, 128}, {0, 128, 128}, {192, 192, 192},
	{128, 128, 128}, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {0, 0, 255}, {255, 0, 255}, {0, 255, 255}, {255, 255, 255},
}

func rgbOf(c *proto.Color, def [3]uint8) [3]uint8 {
	if c == nil {
		return def
	}
	if c.IsTrueColor() {
		r, g, b := c.Components()
		return [3]uint8{r, g, b}
	}
	n := int(c.Index())
	switch {
	case n < 16:
		return ansi16[n]
	case n < 232:
		n -= 16
		lv := func(v int) uint8 {
			if v == 0 {
				return 0
			}
			return uint8(55 + v*40)
		}
		return [3]uint8{lv(n / 36), lv(n / 6 % 6), lv(n % 6)}
	default:
		g := uint8(8 + (n-232)*10)
		return [3]uint8{g, g, g}
	}
}

// ansiNames are the color_table names of the 16 ANSI colours (updateAnsi16ColorsInTable).
var ansiNames = [16][2]string{
	{"ansi_black", "ansiBlack"}, {"ansi_red", "ansiRed"}, {"ansi_green", "ansiGreen"}, {"ansi_yellow", "ansiYellow"},
	{"ansi_blue", "ansiBlue"}, {"ansi_magenta", "ansiMagenta"}, {"ansi_cyan", "ansiCyan"}, {"ansi_white", "ansiWhite"},
	{"ansi_light_black", "ansiLightBlack"}, {"ansi_light_red", "ansiLightRed"}, {"ansi_light_green", "ansiLightGreen"},
	{"ansi_light_yellow", "ansiLightYellow"}, {"ansi_light_blue", "ansiLightBlue"}, {"ansi_light_magenta", "ansiLightMagenta"},
	{"ansi_light_cyan", "ansiLightCyan"}, {"ansi_light_white", "ansiLightWhite"},
}
