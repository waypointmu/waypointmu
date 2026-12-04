// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import "github.com/itsnotyoutoday/waypointmu/emoji"

// Word wrapping in a console buffer, as Mudlet's TBuffer::wrapLine and getWrapInfo do it: a line
// wider than the wrap width breaks at the last place UAX #14 lets it (a space, after a hyphen, around
// an East Asian wide character), the first part of a logical line indented by the wrap indent and
// the rest by the hanging indent. The parts are lines of the buffer, so the line numbers the Lua
// API reports count them; front ends are given the logical lines (console.logicalLine).

// wrapInfo is one segment of a line: the characters [first, last) of it, whether it starts a
// logical line (after a line feed or at the start) and whether it gets an indent.
type wrapInfo struct {
	isNewline, needsIndent bool
	first, last            int
}

// clampIndent is clampedWrapIndent: an indent held to half the width, and none when it is negative
// or not narrower than the width.
func clampIndent(n, width int) int {
	if n > 0 && n < width {
		return min(n, width/2)
	}
	return 0
}

// grapheme is the character at text[i] with the zero-width ones after it (combining marks,
// joiners, variation selectors): where the next starts and how many columns it takes.
func grapheme(text []rune, i int) (next, width int) {
	width = emoji.RuneWidth(text[i])
	next = i + 1
	for next < len(text) && text[next] != '\n' && emoji.RuneWidth(text[next]) == 0 {
		next++
	}
	if next > i+1 && width == 1 {
		// an emoji presentation sequence (VS16) draws two columns
		for _, r := range text[i+1 : next] {
			if r == 0xFE0F {
				width = 2
			}
		}
	}
	return next, width
}

func textWidth(text []rune) int {
	w := 0
	for i := 0; i < len(text); {
		n, cw := grapheme(text, i)
		w += cw
		i = n
	}
	return w
}

func printableASCII(text []rune) bool {
	for _, r := range text {
		if r < ' ' || r > '~' {
			return false
		}
	}
	return true
}

// fitsUnwrapped is Mudlet's fitsUnwrapped: no line feed and no wider than width.
func fitsUnwrapped(text []rune, width int) bool {
	if width < 0 {
		return false
	}
	for _, r := range text {
		if r == '\n' {
			return false
		}
	}
	return textWidth(text) <= width
}

// wrapInfo is TBuffer::getWrapInfo: where a line breaks (nothing when it needs no breaking).
// startsIndented says the line already carries the wrap indent from an earlier wrap.
func (c *console) wrapInfo(text []rune, isNewline, startsIndented bool, maxWidth, indent, hanging int) []wrapInfo {
	if len(text) == 0 {
		return nil
	}
	indentToCome := isNewline && !startsIndented
	avail := maxWidth
	if indentToCome {
		avail = maxWidth - indent
	}
	avail = min(avail, c.wrapAt())
	if fitsUnwrapped(text, avail) {
		return nil
	}
	breaks := lineBreaks(text)
	breakAtOrBefore := func(p int) int {
		if p == 0 || breaks[p] {
			return p
		}
		q := p - 1
		for q > 0 && !breaks[q] {
			q--
		}
		return q
	}
	var out []wrapInfo
	xPos, firstChar := 0, 0
	needsIndent := indentToCome
	hasNewline := false
	for i := 0; i < len(text) && i >= 0; {
		ch := text[i]
		// leading spaces of a wrapped line are skipped
		if xPos == 0 && !isNewline && len(out) > 0 && ch == ' ' {
			i++
			firstChar = i
			continue
		}
		if ch == '\n' {
			hasNewline = true
			out = append(out, wrapInfo{isNewline, needsIndent, firstChar, i})
			i++
			firstChar = i
			isNewline, startsIndented, needsIndent, xPos = true, false, false, 0
			continue
		}
		next, w := grapheme(text, i)
		here := hanging
		if isNewline {
			here = indent
		}
		taken := 0
		if needsIndent {
			taken = here
		}
		if xPos+w > maxWidth-taken {
			if isNewline && !startsIndented {
				needsIndent = true
			}
			firstNonIndent := firstChar
			if !needsIndent {
				firstNonIndent += here
			}
			if ch != ' ' {
				if wp := breakAtOrBefore(i); wp > firstNonIndent {
					i = wp
				}
			}
			if i <= firstChar {
				// no room for one character: keep one on the line so the scan moves on
				if next > firstChar {
					i = next
				} else {
					i = firstChar + 1
				}
			}
			out = append(out, wrapInfo{isNewline, needsIndent, firstChar, i})
			isNewline, needsIndent, xPos = false, true, 0
			firstChar = i
			continue
		}
		xPos += w
		i = next
	}
	// a line that fits is not broken to make room for the indent (trailing spaces don't count)
	if !hasNewline && len(out) > 0 {
		end := len(text)
		for end > 0 && text[end-1] == ' ' {
			end--
		}
		if textWidth(text[:end]) <= c.wrapAt() {
			return nil
		}
	}
	if len(out) > 0 {
		out = append(out, wrapInfo{isNewline, !isNewline, firstChar, len(text)})
	}
	return out
}

// wrapLine is TBuffer::wrapLine: the lines from start on are rewrapped at maxWidth with the
// indents. It returns how many lines below start the last of them now is.
func (c *console) wrapLine(start, maxWidth, indentSize, hangingSize int) int {
	total := len(c.lines)
	if total < start || start < 0 {
		return 0
	}
	indent, hanging := clampIndent(indentSize, maxWidth), clampIndent(hangingSize, maxWidth)
	// a line a trigger pass runs on is wrapped once its pass ends
	wrapUpTo := total
	if c.passLine > start {
		wrapUpTo = c.passLine
	}
	carriesIndent := func(y int) bool {
		return indent > 0 && c.lines[y].gap >= indent && leadingSpaces(c.lines[y].cells) >= indent
	}
	info := func(y int) []wrapInfo {
		l := c.lines[y]
		isNew := !l.wrapped()
		return c.wrapInfo(l.runes(), isNew, isNew && carriesIndent(y), maxWidth, indent, hanging)
	}
	first := start
	var breaks []wrapInfo
	for first < wrapUpTo {
		if len(c.lines[first].cells) == 0 {
			break
		}
		if breaks = info(first); len(breaks) > 0 {
			break
		}
		first++
	}
	kept := first - start
	if first >= total {
		return max(kept-1, 0)
	}
	now := c.nowMs()
	out := make([]*mline, 0, total-first+2)
	newPass := c.passLine
	for i := first; i < total; i++ {
		if i == c.passLine {
			newPass = first + len(out)
		}
		l := c.lines[i]
		if len(l.cells) == 0 {
			out = append(out, l)
			continue
		}
		if i >= wrapUpTo {
			breaks = nil
		} else if i != first {
			breaks = info(i)
		}
		if len(breaks) == 0 {
			out = append(out, l)
			continue
		}
		src := l.cells
		pos, prevEnd := 0, -1
		for _, w := range breaks {
			if pos < w.first {
				pos = min(w.first, len(src))
			}
			adds := w.needsIndent && pos < len(src)
			var cells []cell
			if adds {
				n := hanging
				if w.isNewline {
					n = indent
				}
				for range n {
					cells = append(cells, cell{r: ' ', f: src[pos].f})
				}
			}
			if end := min(w.last, len(src)); pos < end {
				cells = append(cells, src[pos:end]...)
				pos = end
			}
			t := stampWrapped
			if w.isNewline && prevEnd >= 0 && l.time == stampWrapped {
				t = now // a line feed in a wrapped line starts a logical line of its own
			} else if w.isNewline {
				t = l.time
			}
			gap := 0
			switch {
			case !w.isNewline && prevEnd < 0:
				gap = l.gap
			case !w.isNewline:
				gap = w.first - prevEnd
			case adds:
				gap = indent
			case prevEnd < 0:
				gap = l.gap
			}
			out = append(out, &mline{cells: cells, time: t, gap: gap, prompt: l.prompt, shown: l.shown})
			prevEnd = w.last
		}
	}
	for _, l := range out {
		if len(l.cells) == 0 {
			// what appendEmptyLine makes; a break that left only dropped spaces stays wrapped
			if l.time != stampWrapped {
				l.time, l.gap = now, 0
			}
			l.prompt = false
		}
	}
	c.lines = append(c.lines[:first], out...)
	c.passLine = newPass
	return max(kept+len(out)-1, 0)
}

// The UAX #14 classes of printable ASCII Mudlet's lineBreakInfo uses, plus WSHY (a hyphen at
// the start or after a space), QU19 (a quotation mark not after a space) and SOT (the start).
const (
	lbOP = iota
	lbCL
	lbCP
	lbQU
	lbQU19
	lbEX
	lbSY
	lbIS
	lbPR
	lbPO
	lbNU
	lbAL
	lbHY
	lbWSHY
	lbBA
	lbSP
	lbSOT
)

func lbClassOf(r rune) int {
	switch r {
	case ' ':
		return lbSP
	case '!', '?':
		return lbEX
	case '"', '\'':
		return lbQU
	case '$', '+', '\\':
		return lbPR
	case '%':
		return lbPO
	case '(', '[', '{':
		return lbOP
	case ')', ']':
		return lbCP
	case '}':
		return lbCL
	case ',', '.', ':', ';':
		return lbIS
	case '-':
		return lbHY
	case '/':
		return lbSY
	case '|':
		return lbBA
	}
	if r >= '0' && r <= '9' {
		return lbNU
	}
	return lbAL
}

const (
	lbDB = iota // direct break
	lbIB        // indirect break (only after a space)
	lbPB        // prohibited
	lbDN        // direct unless inside a number
)

var lbPairs = [lbBA + 1][lbBA + 1]int{
	//      OP    CL    CP    QU    Q19   EX    SY    IS    PR    PO    NU    AL    HY    WSH   BA
	{lbPB, lbPB, lbPB, lbPB, lbPB, lbPB, lbPB, lbPB, lbPB, lbPB, lbPB, lbPB, lbPB, lbPB, lbPB}, // OP
	{lbDB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbDB, lbDB, lbDB, lbDB, lbIB, lbIB, lbIB}, // CL
	{lbDB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbDB, lbDB, lbIB, lbIB, lbIB, lbIB, lbIB}, // CP
	{lbIB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbIB, lbIB, lbIB, lbIB, lbIB, lbIB, lbIB}, // QU
	{lbIB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbIB, lbIB, lbIB, lbIB, lbIB, lbIB, lbIB}, // Q19
	{lbDB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbDB, lbDB, lbDB, lbDB, lbIB, lbIB, lbIB}, // EX
	{lbDB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbDB, lbDB, lbDB, lbDB, lbIB, lbIB, lbIB}, // SY
	{lbDB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbDN, lbDB, lbIB, lbIB, lbIB, lbIB, lbIB}, // IS
	{lbDB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbDB, lbDB, lbIB, lbIB, lbIB, lbIB, lbIB}, // PR
	{lbDB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbDB, lbDB, lbIB, lbIB, lbIB, lbIB, lbIB}, // PO
	{lbIB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbIB, lbIB, lbIB, lbIB, lbIB, lbIB, lbIB}, // NU
	{lbIB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbIB, lbIB, lbIB, lbIB, lbIB, lbIB, lbIB}, // AL
	{lbDB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbDB, lbDB, lbIB, lbDB, lbIB, lbIB, lbIB}, // HY
	{lbDB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbDB, lbDB, lbIB, lbIB, lbIB, lbIB, lbIB}, // WSHY
	{lbDB, lbPB, lbPB, lbIB, lbIB, lbPB, lbPB, lbPB, lbDB, lbDB, lbDB, lbDB, lbIB, lbIB, lbIB}, // BA
}

// LB25's number-sequence state machine (lineBreakInfo::lb25).
const (
	neNone = iota
	neStart
	neContinue
	neBreak
	neNeedOPNU
	neCNeedNU
	neCNeedISNU
)

const (
	nxXX = iota
	nxPRPO
	nxOP
	nxHY
	nxNU
	nxSY
	nxIS
	nxCLCP
)

var neActions = [nxCLCP + 1][nxCLCP + 1]int{
	{neNone, neNeedOPNU, neStart, neNone, neStart, neNone, neNone, neNone},
	{neNone, neNeedOPNU, neContinue, neBreak, neStart, neNone, neNone, neNone},
	{neNone, neStart, neStart, neBreak, neContinue, neNone, neContinue, neNone},
	{neNone, neNone, neNone, neStart, neContinue, neNone, neNone, neNone},
	{neBreak, neBreak, neBreak, neBreak, neContinue, neContinue, neContinue, neContinue},
	{neBreak, neBreak, neBreak, neBreak, neContinue, neContinue, neContinue, neContinue},
	{neBreak, neBreak, neBreak, neBreak, neContinue, neContinue, neContinue, neContinue},
	{neBreak, neContinue, neBreak, neBreak, neBreak, neBreak, neBreak, neBreak},
}

func neClass(c int) int {
	switch c {
	case lbPR, lbPO:
		return nxPRPO
	case lbOP:
		return nxOP
	case lbHY:
		return nxHY
	case lbNU:
		return nxNU
	case lbSY:
		return nxSY
	case lbIS:
		return nxIS
	case lbCL, lbCP:
		return nxCLCP
	}
	return nxXX
}

// lineBreaks is lineBreakInfo::asciiLineBreaks: breaks[p] is true when the line may break before
// its p-th character. Characters outside ASCII count as letters, except that an East Asian wide
// character may be broken before and after (UAX #14's ID class).
func lineBreaks(text []rune) []bool {
	n := len(text)
	breaks := make([]bool, n+1)
	clearInside := func(from, to int) {
		for j := from + 1; j < to; j++ {
			breaks[j] = false
		}
	}
	nestart, nelast, neactlast := 0, nxXX, neNone
	lcls, cls := lbSOT, lbSOT
	for i := 0; i < n; i++ {
		ncls := lbClassOf(text[i])
		if ncls == lbHY && (lcls == lbSP || lcls == lbSOT) {
			ncls = lbWSHY
		}
		if ncls == lbIS && lcls == lbSP && i+1 < n && lbClassOf(text[i+1]) == lbNU {
			breaks[i] = true
			cls, lcls = ncls, ncls
			continue
		}
		necur := neClass(ncls)
		neact := neActions[nelast][necur]
		switch {
		case neactlast == neCNeedNU && necur != nxNU:
			neact = neNone
		case neactlast == neNeedOPNU:
			switch necur {
			case nxOP:
				neact = neCNeedISNU
			case nxNU:
				neact = neContinue
			default:
				neact = neNone
			}
		case neactlast == neCNeedISNU:
			switch necur {
			case nxIS:
				neact = neCNeedNU
			case nxNU:
				neact = neContinue
			default:
				neact = neNone
			}
		}
		switch neact {
		case neBreak:
			clearInside(nestart, i)
			nelast = nxXX
		case neNone:
			nelast = nxXX
		case neNeedOPNU, neStart:
			if neactlast == neStart || neactlast == neContinue {
				clearInside(nestart, i)
			}
			nestart = i
			nelast = necur
		default:
			nelast = necur
		}
		neactlast = neact
		if ncls == lbQU && lcls != lbSP {
			ncls = lbQU19
		}
		if lcls == lbSOT {
			cls = ncls
			if ncls == lbSP {
				cls = lbAL
			}
			lcls = ncls
			continue
		}
		if ncls == lbSP {
			lcls = lbSP
			continue
		}
		if (ncls == lbQU || ncls == lbQU19 || cls == lbQU) && lcls != lbSP {
			cls, lcls = ncls, ncls
			continue
		}
		switch lbPairs[cls][ncls] {
		case lbDB:
			breaks[i] = true
		case lbIB:
			if lcls == lbSP {
				breaks[i] = true
			}
		case lbDN:
			if neactlast == neNone || neactlast > neBreak {
				breaks[i] = true
			}
		}
		cls, lcls = ncls, ncls
	}
	if neActions[nelast][nxXX] == neBreak {
		clearInside(nestart, n)
	}
	// ideographs and other wide characters break on either side (never before a space or a
	// closing mark)
	for i, r := range text {
		if r < 0x80 || emoji.RuneWidth(r) != 2 {
			continue
		}
		if i > 0 && text[i-1] != ' ' && lbClassOf(text[i-1]) != lbOP {
			breaks[i] = true
		}
		if i+1 < n {
			if nc := lbClassOf(text[i+1]); nc != lbSP && nc != lbCL && nc != lbCP && nc != lbEX && nc != lbIS {
				breaks[i+1] = true
			}
		}
	}
	breaks[0] = false
	breaks[n] = true
	return breaks
}
