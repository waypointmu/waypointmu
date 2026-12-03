// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"slices"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

// consoleLines is what a console node shows: its logical lines (wrapped lines joined back, for
// each front end to wrap at its own width), the last maxShownLines of them up to the line it is
// scrolled to, and each one's arrival time in ms (0 for none) for the "times" prop. The empty line
// a final newline leaves is not shown.
func consoleLines(c *console) (lines, times []ui.Value) {
	to := c.last()
	if c.scroll >= 0 {
		to = min(max(c.scroll, 0), c.last())
	}
	var starts []int
	for y := to; y >= 0 && len(starts) < maxShownLines; {
		s := y
		for s > 0 && c.lines[s].wrapped() {
			s--
		}
		starts = append(starts, s)
		y = s - 1
	}
	slices.Reverse(starts)
	lines = make([]ui.Value, 0, len(starts))
	times = make([]ui.Value, 0, len(starts))
	for _, y := range starts {
		cells, end := c.logicalLine(y)
		if end == c.last() && len(cells) == 0 {
			continue
		}
		lines = append(lines, runsOfCells(cells))
		t := c.lines[y].time
		if t < 0 {
			t = 0
		}
		times = append(times, float64(t))
	}
	return lines, times
}
