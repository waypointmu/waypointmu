// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import "testing"

// TestChangedReturns: return shapes Mudlet 5.x changed (16-standard-library.md, Appendix B).
func TestChangedReturns(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		createMiniConsole("mc", 0, 0, 100, 100)
		nScroll = select("#", scrollTo("mc", 0))
		clearWindow("mc")
		nFg = select("#", getFgColor("mc"))
		echo("mc", "abcdef")
		moveCursor("mc", 0, getLastLineNumber("mc"))
		selectString("mc", "cd", 1)
		cutOk = cut("mc")
		left = getCurrentLine("mc")
		isOk, isMsg = isAnsiFgColor(99)
		pathOk, pathMsg = getModulePath("nope")`)
	for expr, want := range map[string]string{"nScroll": "0", "nFg": "0", "cutOk": "true", "left": "abef",
		"pathMsg": "module doesn't exist"} {
		if got := eval(t, rt, m, expr).String(); got != want {
			t.Errorf("%s = %q, want %q", expr, got, want)
		}
	}
}
