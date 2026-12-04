// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

// Capture positions after an earlier trigger edited the line (TBuffer::triggerPassSpanNow).
// Every text pattern of a pass matches the line as it arrived, so its captures are in the columns
// the line arrived with; a trigger earlier in the pass may have replaced or inserted text since.
// While a pass runs over a line, the line keeps its edits in order, and a capture's span is moved
// through them before it is selected (selectCaptureGroup) or highlighted. Colour captures are
// read from the line as it is, so they need no moving.

// lineEdit is one edit of a line: at column at, del characters became ins characters.
type lineEdit struct{ at, del, ins int }

// noteEdit records an edit while a trigger pass tracks the line.
func (l *mline) noteEdit(at, del, ins int) {
	if l.edits != nil {
		*l.edits = append(*l.edits, lineEdit{at, del, ins})
	}
}

// trackEdits starts keeping the line's edits for a pass, and returns what stops it (a nested pass
// over the same line keeps adding to the outer pass's list).
func (l *mline) trackEdits() func() {
	if l.edits != nil {
		return func() {}
	}
	l.edits = &[]lineEdit{}
	return func() { l.edits = nil }
}

// spanNow moves a span of the columns the line arrived with to where that text is now.
func (l *mline) spanNow(from, n int) (int, int) {
	if l == nil || l.edits == nil {
		return from, n
	}
	for _, e := range *l.edits {
		end := from + n
		switch {
		case e.at >= end && !(n == 0 && e.at == from):
			// after the span
		case e.at+e.del <= from:
			from += e.ins - e.del // before it
		case e.at >= from && e.at+e.del <= end:
			n += e.ins - e.del // inside it
		case e.at < from:
			// over its start: the span starts after what replaced it
			cut := e.at + e.del - from
			from = e.at + e.ins
			n = max(n-cut, 0)
		default:
			// over its end: the span ends where the edit begins
			n = e.at - from
		}
	}
	return from, max(n, 0)
}

// capsNow is a fire's captures with their spans moved to where that text is when the fire
// begins (earlier triggers' edits of the pass); edits the fire's own script makes afterwards do
// not move them, so a capture they cut short no longer fits the line (as in Mudlet).
func (m *Layer) capsNow(c *capture) *capture {
	l := m.ts.passLine
	if c == nil || c.runs || l == nil || l.edits == nil {
		return c
	}
	n := *c

	if len(*l.edits) == 0 {
		return &n
	}
	n.pos = make([][2]int, len(c.pos))
	for i, p := range c.pos {
		n.pos[i][0], n.pos[i][1] = l.spanNow(p[0], p[1])
	}
	if c.npos != nil {
		n.npos = make(map[string][2]int, len(c.npos))
		for k, p := range c.npos {
			var q [2]int
			q[0], q[1] = l.spanNow(p[0], p[1])
			n.npos[k] = q
		}
	}
	return &n
}

// selectSpan is the span to select for capture text at span p: a trailing newline the matchers
// saw is not on the line. (Edits the fire's own script makes move m.caps as they happen:
// shiftCaptures, replaceCaptures.)
func (m *Layer) selectSpan(_ *capture, p [2]int, text string) [2]int {
	if len(text) > 0 && text[len(text)-1] == '\n' {
		p[1]--
	}
	return p
}
