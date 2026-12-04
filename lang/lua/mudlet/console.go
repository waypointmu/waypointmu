// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// format is Mudlet's character format (TChar flags and colours). A nil colour is the console's
// default colour.
type format struct {
	fg, bg                                             *proto.Color
	bold, italic, underline, strike, overline, reverse bool
	link                                               string
	blink                                              string // "", "slow" or "fast"
}

type cell struct {
	r rune
	f format
	// pre: the colours (fg, bg) the character had before a script first recoloured it, which
	// colour triggers match (trigcolor.go); nil when it was never recoloured.
	pre *[2]*proto.Color
}

// Mudlet's line time stamps (TBuffer::timeBuffer): a line that starts no logical line of its own
// but continues the one above it, broken there by wrapping, carries stampWrapped; one that never
// got text carries stampNone.
const (
	stampNone    int64 = -1
	stampWrapped int64 = -2
)

// maxEcho is TBuffer::MAX_CHARACTERS_PER_ECHO: the most one write puts in a line.
const maxEcho = 1000000

// mline is one line of a console buffer (TBuffer's buffer, lineBuffer, timeBuffer, promptBuffer
// and wrapGapBuffer at one index).
type mline struct {
	cells  []cell
	prompt bool
	shown  bool        // the main console: already handed to the host
	time   int64       // arrival time in ms, stampNone or stampWrapped
	gap    int         // spaces wrapping dropped before this line (or the wrap indent a first segment got)
	edits  *[]lineEdit // while a trigger pass runs over the line: its edits, in order (trigpos.go)
}

// wrapped reports whether the line continues the one above (a wrap broke them).
func (l *mline) wrapped() bool { return l.time == stampWrapped }

func (l *mline) text() string {
	var b strings.Builder
	for _, c := range l.cells {
		b.WriteRune(c.r)
	}
	return b.String()
}

func (l *mline) runes() []rune {
	out := make([]rune, len(l.cells))
	for i, c := range l.cells {
		out[i] = c.r
	}
	return out
}

// point is a buffer position: x is a character (rune) column, y a line number.
type point struct{ x, y int }

// console models a Mudlet TConsoleModel and its TBuffer: a buffer of styled lines wrapped at the
// console's wrap width (wrapped lines are lines of their own, as Mudlet's Lua API counts them), the
// user cursor (mUserCursor), the selection (P_begin, P_end) and the current format
// (mFormatCurrent) that echo and insertText use. Line numbers are indexes into the buffer, as in
// Mudlet: when the buffer passes its limit the first batch of lines goes and every number moves up.
//
// The wrapping is the Lua API's view only: front ends are given logical lines (logicalLine joins a
// wrapped line back together), which each wraps at its own width.
type console struct {
	name   string
	lines  []*mline
	max    int // mLinesLimit
	batch  int // mBatchDeleteSize
	cursor point
	selB   point
	selE   point
	cur    format
	// window settings (setWindowWrap, wrap indents, timestamps, scrollTo: -1 follows the end)
	wrap   int
	indent [2]int
	stamps bool
	scroll int
	bar    bool // the main console's scroll bar (a window's is its mwin's)
	gen    int  // bumped by every change a front end must see (clearWindow)
	// passLine is the line a trigger pass runs on (the main console's game line), -1 when none:
	// wrapping leaves it and what follows whole until the pass ends.
	passLine int
	// passGone: the pass line was deleted (deleteLine in a trigger); passLine is then where it was
	passGone bool
	// onShrink is told how many lines a trim took from the top (sysBufferShrinkEvent).
	onShrink func(n int)
	// onAppend is told the line count after every append (TBuffer's linesAppended).
	onAppend func(lines int)
	// now is the clock line arrival times come from.
	now func() int64
}

// Mudlet's default console colours (TConsole: mFgColor 192,192,192; mBgColor 0,0,0).
var (
	defaultFg = [3]uint8{192, 192, 192}
	defaultBg = [3]uint8{0, 0, 0}
)

// defaultBufferLines and defaultBatch are TBuffer's mLinesLimit and mBatchDeleteSize.
const (
	defaultBufferLines = 10000
	defaultBatch       = 1000
)

// maxBufferLines stands in for TBuffer::getMaxBufferSize (a memory estimate): the most lines a
// buffer may be set to keep.
const maxBufferLines = 10000000

func newConsole(name string, max int) *console {
	c := &console{name: name, scroll: -1, wrap: 100, passLine: -1}
	if max <= 0 {
		max = defaultBufferLines
	}
	c.setBufferSize(max, defaultBatch)
	c.lines = []*mline{{time: stampNone}}
	return c
}

func (c *console) nowMs() int64 {
	if c.now != nil {
		return c.now()
	}
	return 0 // a console made outside a layer (unit tests) has no clock
}

// setBufferSize is TBuffer::setBufferSize: at least 100 lines; a batch as big as the limit
// becomes a tenth of it, and one below 1 is 1.
func (c *console) setBufferSize(limit, batch int) {
	c.max = min(max(limit, 100), maxBufferLines)
	if batch >= c.max {
		batch = c.max / 10
	}
	c.batch = max(batch, 1)
}

// clear empties the buffer (clearWindow): one empty line, the cursor at its start. The selection
// is kept, no longer valid (TConsoleModel::clear).
func (c *console) clear() {
	c.lines = []*mline{{time: stampNone}}
	c.cursor = point{}
	c.scroll = -1
	if c.passLine >= 0 {
		c.passLine = len(c.lines)
	}
	c.gen++
}

// wrapAt is the wrap column.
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
	if c.selB == c.selE {
		p, missing = c.cursor, 1
	}
	l := c.line(p.y)
	if l == nil || p.x < 0 || p.x >= len(l.cells) {
		return format{}, missing
	}
	return l.cells[p.x].f, 0
}

// last is the number of the last line (TBuffer::getLastLineNumber: 0 for an empty buffer).
func (c *console) last() int { return max(len(c.lines)-1, 0) }

func (c *console) line(y int) *mline {
	if y < 0 || y >= len(c.lines) {
		return nil
	}
	return c.lines[y]
}

// tail is the buffer's last line, made when the buffer is empty.
func (c *console) tail() *mline {
	if len(c.lines) == 0 {
		c.appendEmptyLine()
	}
	return c.lines[len(c.lines)-1]
}

func (c *console) appendEmptyLine() *mline {
	l := &mline{time: c.nowMs()}
	c.lines = append(c.lines, l)
	return l
}

// newLine starts a new empty last line and returns it.
func (c *console) newLine() *mline {
	l := c.appendEmptyLine()
	c.trim()
	return l
}

// trim is TBuffer::shrinkBuffer, run when the buffer has passed its limit: the first batch of lines
// goes, and the cursor, the selection and the scroll position move up with the lines left.
func (c *console) trim() {
	if len(c.lines) <= c.max {
		return
	}
	n := min(c.batch, len(c.lines))
	c.lines = append([]*mline(nil), c.lines[n:]...)
	if c.cursor.y < n {
		c.cursor = point{}
	} else {
		c.cursor.y -= n
	}
	if c.selB.y < n {
		c.deselect()
	} else {
		c.selB.y -= n
		c.selE.y -= n
	}
	if c.scroll >= 0 {
		c.scroll = max(0, c.scroll-n)
	}
	if c.passLine >= 0 {
		c.passLine = max(0, c.passLine-n)
	}
	if c.onShrink != nil {
		c.onShrink(n)
	}
}

func cellsOf(s string, f format) []cell {
	out := make([]cell, 0, len(s))
	for _, r := range s {
		out = append(out, cell{r: r, f: f})
	}
	return out
}

// dropSpaceAtWrap is TBuffer::dropSpaceAtWrap: the spaces text echoed onto an empty wrapped line
// starts with are dropped, as wrapping drops them, and counted.
func (c *console) dropSpaceAtWrap(r rune) bool {
	l := c.tail()
	if r != ' ' || len(l.cells) > 0 || !l.wrapped() {
		return false
	}
	l.gap++
	return true
}

// appendLine is TBuffer::appendLine: cells go at the end of the buffer, "\n" starting a new line;
// no wrapping.
func (c *console) appendLine(cells []cell) {
	if len(cells) > maxEcho {
		cells = cells[:maxEcho]
	}
	first := len(c.tail().cells) == 0
	start := 0
	for {
		end := start
		for end < len(cells) && cells[end].r != '\n' {
			end++
		}
		for first && start < end && c.dropSpaceAtWrap(cells[start].r) {
			start++
		}
		if start < end {
			l := c.tail()
			l.cells = append(l.cells, cells[start:end]...)
			if first {
				if !l.wrapped() {
					l.time = c.nowMs()
				}
				first = false
			}
		}
		if end >= len(cells) {
			break
		}
		first = true
		c.appendEmptyLine()
		start = end + 1
	}
}

// appendCells is TBuffer::append: appendLine, then the lines it touched wrapped and the buffer
// trimmed.
func (c *console) appendCells(cells []cell) {
	if len(cells) == 0 {
		return
	}
	if len(c.lines) == 0 {
		c.appendEmptyLine()
	}
	lastBefore := len(c.lines) - 1
	lenBefore := len(c.lines[lastBefore].cells)
	c.appendLine(cells)
	c.wrapAfterAppend(lastBefore, lenBefore)
	c.trim()
	if c.onAppend != nil {
		c.onAppend(len(c.lines))
	}
}

func (c *console) wrapAfterAppend(lastBefore, lenBefore int) {
	if lenBefore == len(c.lines[lastBefore].cells) {
		c.wrapLine(lastBefore+1, c.wrapAt(), c.indent[0], c.indent[1])
	} else {
		c.wrapLine(lastBefore, c.wrapAt(), c.indent[0], c.indent[1])
	}
}

// appendText is Mudlet's echo on a console (Host::echoWindow): text at the end of the buffer in
// the current format.
func (c *console) appendText(text string) {
	c.appendCells(cellsOf(text, c.cur))
}

// appendFormatted is TBuffer::appendFormatted (appendBuffer): styled cells at the end of the
// buffer, the line ended after them.
func (c *console) appendFormatted(cells []cell) {
	if len(cells) == 0 {
		return
	}
	if len(c.lines) == 0 {
		c.appendEmptyLine()
	}
	lastBefore := len(c.lines) - 1
	lenBefore := len(c.lines[lastBefore].cells)
	c.appendLine(cells)
	c.appendEmptyLine()
	c.wrapAfterAppend(lastBefore, lenBefore)
	c.trim()
	if c.onAppend != nil {
		c.onAppend(len(c.lines))
	}
}

// endPos is TBuffer::getEndPos: the last line and its last character.
func (c *console) endPos() point {
	if len(c.lines) == 0 {
		return point{}
	}
	y := len(c.lines) - 1
	return point{max(len(c.lines[y].cells)-1, 0), y}
}

// insertInLine is TBuffer::insertInLine: cells go in at p, the line padded with spaces when p is
// past its end; a p off the buffer appends them.
func (c *console) insertInLine(p point, cells []cell) bool {
	if len(cells) == 0 {
		return false
	}
	if len(cells) > maxEcho {
		cells = cells[:maxEcho]
	}
	l := c.line(p.y)
	if l == nil {
		c.appendLine(cells)
		return true
	}
	if p.x < 0 {
		return false
	}
	for len(l.cells) < p.x {
		l.cells = append(l.cells, cell{r: ' ', f: c.cur})
	}
	l.cells = append(l.cells[:p.x], append(append([]cell(nil), cells...), l.cells[p.x:]...)...)
	l.noteEdit(p.x, 0, len(cells))
	return true
}

// insertText is TConsoleModel::insertText: text goes in at the user cursor in the current format
// and the cursor stays. At the end of the buffer it is appended (and wrapped) as echo is. A "\n"
// in it splits the line, which is then rewrapped. In the trigger engine's line (inLine) the text
// stays in the line, newlines and all, until the pass ends and the line is wrapped.
func (c *console) insertText(text string, inLine bool) {
	c.insertCells(cellsOf(text, c.cur), inLine)
}

func (c *console) insertCells(cells []cell, inLine bool) {
	if inLine {
		c.insertInLine(c.cursor, cells)
		return
	}
	if len(c.lines) == 0 || c.cursor == c.endPos() {
		c.appendCells(cells)
		return
	}
	c.insertInLine(c.cursor, cells)
	for _, ch := range cells {
		if ch.r == '\n' {
			c.wrapLine(c.cursor.y, c.wrapAt(), c.indent[0], c.indent[1])
			break
		}
	}
}

// deleteLine is TBuffer::deleteLines(y, y) with TConsoleModel::deleteLineAtCursor's selection
// rule.
func (c *console) deleteLine(y int) bool {
	if y < 0 || y >= len(c.lines) {
		return false
	}
	// a line continuing the deleted one takes its stamp, starting a logical line
	if next := c.line(y + 1); next != nil && next.wrapped() && !c.lines[y].wrapped() {
		next.time = c.lines[y].time
	}
	c.lines = append(c.lines[:y], c.lines[y+1:]...)
	if c.selB.y == y {
		c.deselect()
	} else if c.selB.y > y {
		c.selB.y--
		c.selE.y--
	}
	if c.passLine > y {
		c.passLine--
	} else if c.passLine == y {
		c.passGone = true
	}
	return true
}

func (c *console) deselect() { c.selB, c.selE = point{}, point{} }

// selectString is TConsoleModel::selectString: the numOfMatch-th occurrence of text on the
// cursor's line.
func (c *console) selectString(text string, n int) int {
	l := c.line(c.cursor.y)
	if l == nil || len(l.cells) == 0 {
		c.deselect()
		return -1
	}
	li := l.runes()
	t := []rune(text)
	begin := -1
	for i := 0; i < n; i++ {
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
	c.selB, c.selE = point{begin, c.cursor.y}, point{begin + len(t), c.cursor.y}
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

// selectSection is TConsoleModel::selectSection(from, length) on the cursor's line.
func (c *console) selectSection(from, length int) bool {
	return c.selectSectionOn(c.cursor.y, from, length)
}

func (c *console) selectSectionOn(y, from, length int) bool {
	if from < 0 || length < 0 {
		return false
	}
	l := c.line(y)
	if l == nil {
		return false
	}
	s := len(l.cells)
	if from > s || length > s-from {
		return false
	}
	c.selB, c.selE = point{from, y}, point{from + length, y}
	return true
}

func (c *console) selectCurrentLine() {
	n := 0
	if l := c.line(c.cursor.y); l != nil {
		n = len(l.cells)
	}
	c.selectSection(0, n)
}

// selected returns the selection's first line and its range there, clamped to the line.
func (c *console) selected() (*mline, int, int, bool) {
	l := c.line(c.selB.y)
	if l == nil || c.selE.y < c.selB.y {
		return nil, 0, 0, false
	}
	b, e := c.selB.x, c.selE.x
	if c.selE.y != c.selB.y {
		e = len(l.cells)
	}
	b, e = max(0, min(b, len(l.cells))), max(0, min(e, len(l.cells)))
	if e < b {
		return nil, 0, 0, false
	}
	return l, b, e, true
}

// selection is TConsoleModel::selection: the selected text, its start and length; ok false (the
// selection is no longer valid) when its line or start is gone.
func (c *console) selection() (string, int, int, bool) {
	if c.selB.y >= len(c.lines) || c.selB.y < 0 {
		return "", 0, 0, false
	}
	l := c.lines[c.selB.y]
	start, n := c.selB.x, c.selE.x-c.selB.x
	if len(l.cells) < start || start < 0 {
		return "", 0, 0, false
	}
	end := len(l.cells)
	if n >= 0 && start+n < end {
		end = start + n
	}
	var s strings.Builder
	for _, ch := range l.cells[start:end] {
		s.WriteRune(ch.r)
	}
	return s.String(), start, n, true
}

// apply changes the format of the selected characters (TBuffer::applyAttribute over P_begin to
// P_end: every line of the range, the first from its start column, the last to its end column).
func (c *console) apply(fn func(*format)) bool {
	b, e := c.selB, c.selE
	if b.y < 0 || e.y >= len(c.lines) || b.y > e.y || (b.y == e.y && b.x > e.x) || b.x < 0 || e.x < 0 {
		return false
	}
	for y := b.y; y <= e.y; y++ {
		l := c.lines[y]
		x1, x2 := 0, len(l.cells)
		if y == b.y {
			x1 = b.x
		}
		if y == e.y {
			x2 = min(e.x, len(l.cells))
		}
		for x := x1; x < x2; x++ {
			ce := &l.cells[x]
			if ce.pre == nil {
				pre := [2]*proto.Color{ce.f.fg, ce.f.bg}
				ce.pre = &pre
			}
			fn(&ce.f)
		}
	}
	return true
}

// replaceInLine is TBuffer::replaceInLine: the range goes and text goes in at its start.
func (c *console) replaceInLine(b, e point, text string, f format) bool {
	if b.y >= len(c.lines) || e.y >= len(c.lines) || b.y < 0 || e.y < 0 {
		return false
	}
	if e.x > len(c.lines[e.y].cells) || b.x > len(c.lines[b.y].cells) || b.x < 0 || e.x < 0 {
		return false
	}
	if b.y > e.y || (b.y == e.y && b.x > e.x) {
		return false
	}
	for y := b.y; y <= e.y; y++ {
		l := c.lines[y]
		x, xe := 0, len(l.cells)-1
		if y == b.y {
			x = b.x
		}
		if y == e.y {
			xe = e.x
		}
		if x > xe {
			continue
		}
		l.cells = append(l.cells[:x], l.cells[xe:]...)
	}
	ins := cellsOf(text, f)
	// one replacement on one line is one edit for the trigger pass (trigpos.go)
	l := c.lines[b.y]
	ed := l.edits
	l.edits = nil
	c.insertInLine(b, ins)
	l.edits = ed
	if b.y == e.y {
		l.noteEdit(b.x, e.x-b.x, min(len(ins), maxEcho))
	}
	return true
}

// replace is TConsoleModel::replace: the selection becomes text, in the current format or, with
// keep, the current format in the colours of the selection's first character.
func (c *console) replace(text string, keep bool) bool {
	f := c.cur
	if keep {
		if ch := c.selectionStartChar(); ch != nil {
			f.fg, f.bg = ch.f.fg, ch.f.bg
		}
	}
	return c.replaceInLine(c.selB, c.selE, text, f)
}

// selectionStartChar is TConsoleModel::selectionStartChar.
func (c *console) selectionStartChar() *cell {
	l := c.line(c.selB.y)
	if l == nil || c.selB.x < 0 || c.selB.x >= len(l.cells) {
		return nil
	}
	return &l.cells[c.selB.x]
}

// moveCursor is TBuffer::moveCursor: any line of the buffer, a column up to one write past its end.
func (c *console) moveCursor(x, y int) bool {
	l := c.line(y)
	if l == nil || x > len(l.cells)+maxEcho {
		return false
	}
	c.cursor = point{x, y}
	return true
}

// moveCursorEnd is TConsoleModel::moveCursorEnd: the last character of the last line.
func (c *console) moveCursorEnd() {
	y := c.last()
	x := 0
	if l := c.line(y); l != nil {
		x = max(len(l.cells)-1, 0)
	}
	c.moveCursor(x, y)
}

// getLines is TConsoleModel::lines: a forward range [from, to) and a reversed one, read downward
// from from to just above to, both clipped to the lines the buffer holds.
func (c *console) getLines(from, to int) []string {
	var out []string
	n := len(c.lines)
	if from <= to {
		for y := max(from, 0); y < min(to, n); y++ {
			out = append(out, c.lines[y].text())
		}
		return out
	}
	for y := min(from, n-1); y > max(to, -1); y-- {
		out = append(out, c.lines[y].text())
	}
	return out
}

func (c *console) lineText(y int) string {
	if l := c.line(y); l != nil {
		return l.text()
	}
	return ""
}

// timeStampText is TBuffer::timeStampText: "hh:mm:ss.zzz " for a line that starts a logical
// line, a row of dashes as wide for one that continues another, "" for none.
func (c *console) timeStampText(y int) string {
	l := c.line(y)
	if l == nil {
		return ""
	}
	switch l.time {
	case stampNone:
		return ""
	case stampWrapped:
		return "------------ "
	}
	return time.UnixMilli(l.time).Format("15:04:05.000 ")
}

// copyInto is TBuffer::copyInto: the selection's first line from its start (or the line's start
// when that is off the line) to its end, as a one-line clipboard.
func (c *console) copyInto(b, e point) []cell {
	l := c.line(b.y)
	if l == nil {
		return nil
	}
	x := b.x
	if x < 0 || x >= len(l.cells) {
		x = 0
	}
	end := min(e.x, len(l.cells))
	if x >= end {
		return nil
	}
	return append([]cell(nil), l.cells[x:end]...)
}

// paste is TBuffer::paste: the clipboard goes in at p, on the last line when p is off the buffer.
func (c *console) paste(p point, clip []cell) {
	if len(clip) == 0 || p.x < 0 {
		return
	}
	y := p.y
	if y < 0 || y > c.last() {
		y = c.last()
	}
	for i, ch := range clip {
		c.insertInLine(point{p.x + i, y}, []cell{ch})
	}
}

// appendBuffer is TBuffer::appendBuffer: the clipboard at the end, the line ended; an empty
// clipboard ends the line.
func (c *console) appendBuffer(clip []cell) {
	if len(clip) == 0 {
		c.appendCells([]cell{{r: '\n', f: format{}}})
		return
	}
	c.appendFormatted(clip)
}

// logicalLine joins the line at y with the lines that continue it (a wrapped line put back
// together: the indents wrapping added come off, the spaces it dropped go back). It returns the
// cells and the number of the last line it took in.
func (c *console) logicalLine(y int) ([]cell, int) {
	l := c.line(y)
	if l == nil {
		return nil, y
	}
	out := append([]cell(nil), l.cells...)
	if l.gap > 0 && !l.wrapped() && leadingSpaces(l.cells) >= l.gap {
		out = out[l.gap:]
	}
	end := y
	for next := c.line(end + 1); next != nil && next.wrapped(); next = c.line(end + 1) {
		end++
		cells := next.cells[leadingSpaces(next.cells):]
		f := format{}
		if len(out) > 0 {
			f = out[len(out)-1].f
		} else if len(cells) > 0 {
			f = cells[0].f
		}
		for range next.gap {
			out = append(out, cell{r: ' ', f: f})
		}
		out = append(out, cells...)
	}
	return out, end
}

func leadingSpaces(cells []cell) int {
	n := 0
	for n < len(cells) && cells[n].r == ' ' {
		n++
	}
	return n
}

// spansOf converts cells to wire spans (adjacent cells of one format merge).
func spansOf(cells []cell) []proto.Span {
	var out []proto.Span
	var text []rune // the current span's text, set once the span is complete (linear in the line)
	for _, ch := range cells {
		sp := proto.Span{Fg: ch.f.fg, Bg: ch.f.bg, B: ch.f.bold, I: ch.f.italic, U: ch.f.underline,
			St: ch.f.strike, Rev: ch.f.reverse, Link: ch.f.link}
		if n := len(out); n > 0 && out[n-1].SameStyle(sp) {
			text = append(text, ch.r)
			continue
		}
		if n := len(out); n > 0 {
			out[n-1].S = string(text)
		}
		text = append(text[:0], ch.r)
		out = append(out, sp)
	}
	if n := len(out); n > 0 {
		out[n-1].S = string(text)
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
