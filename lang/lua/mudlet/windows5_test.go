// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"testing"
)

// TestLabelAccessibility: Mudlet 5.x's accessibility fields, and what they become on the element
// (label, role, live).
func TestLabelAccessibility(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		createLabel("hp", 0, 0, 10, 10, 1)
		echo("hp", "<b>HP</b> 42")
		n0 = getLabelAccessibleName("hp")
		r0 = getLabelAccessibleRole("hp")
		l0 = getLabelLiveRegion("hp")
		setLabelClickCallback("hp", function() end)
		r1 = getLabelAccessibleRole("hp")
		setLabelAccessibleName("hp", "Health")
		setLabelAccessibleRole("hp", "text")
		setLabelLiveRegion("hp", "polite")
		n2, r2, l2 = getLabelAccessibleName("hp"), getLabelAccessibleRole("hp"), getLabelLiveRegion("hp")
		badOk, badMsg = setLabelLiveRegion("hp", "loud")
		roleOk, roleMsg = setLabelAccessibleRole("hp", "slider")
		nfOk, nfMsg = getLabelAccessibleName("nope")`)
	for expr, want := range map[string]string{
		"n0": "HP 42", "r0": "text", "l0": "off", "r1": "button", "n2": "Health", "r2": "text", "l2": "polite",
		"badMsg":  "'loud' is not a valid live region - use 'polite', 'assertive' or 'off'",
		"roleMsg": "'slider' is not a valid role - use 'button', 'text', or '' to decide by the label's callbacks",
		"nfMsg":   "label name 'nope' not found",
	} {
		if got := eval(t, rt, m, expr).String(); got != want {
			t.Errorf("%s = %q, want %q", expr, got, want)
		}
	}
	n := m.nodeOf(m.win("hp"))
	if n.Props["label"] != "Health" || n.Props["role"] != "text" || n.Props["live"] != "polite" {
		t.Errorf("element props: label %v role %v live %v", n.Props["label"], n.Props["role"], n.Props["live"])
	}
}

// TestSvgTransforms: the SVG transform setters keep their values as label image props.
func TestSvgTransforms(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		createLabel("pic", 0, 0, 10, 10, 1)
		a = setSvgRotation("pic", 45)
		b = setSvgShear("pic", 0.5, 0)
		c = setSvgTint("pic", "red")
		d, dmsg = setSvgRotation("pic", 0/0)
		e, emsg = setSvgTint("pic", "no such colour")
		f, fmsg = setSvgRotation("nope", 1)`)
	n := m.nodeOf(m.win("pic"))
	if n.Props["imgRotate"] != 45.0 || n.Props["imgTint"] == nil || n.Props["imgShear"] == nil {
		t.Errorf("props: %v", n.Props)
	}
	for expr, want := range map[string]string{"a": "true", "b": "true", "c": "true",
		"dmsg": "angle must be a finite number", "fmsg": "label 'nope' not found"} {
		if got := eval(t, rt, m, expr).String(); got != want {
			t.Errorf("%s = %q, want %q", expr, got, want)
		}
	}
	run(t, rt, m, `resetSvgTransform("pic")`)
	n = m.nodeOf(m.win("pic"))
	if n.Props["imgRotate"] != nil || n.Props["imgTint"] != nil || n.Props["imgShear"] != nil {
		t.Errorf("after reset: %v", n.Props)
	}
}

// TestScrollUpDown: scrollUp and scrollDown move by lines from the end (or the scrolled place).
func TestScrollUpDown(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		createMiniConsole("mc", 0, 0, 100, 100)
		for i = 1, 20 do echo("mc", "line " .. i .. "\n") end
		last = getLastLineNumber("mc")
		scrollUp("mc", 5)
		a = getScroll("mc")
		scrollUp("mc")
		b = getScroll("mc")
		scrollDown("mc", 100)
		c = getScroll("mc")
		x, msg = scrollUp("nope")`)
	last := eval(t, rt, m, "last").(interface{ String() string }).String()
	_ = last
	if eval(t, rt, m, "a - last").String() != "-5" || eval(t, rt, m, "b - last").String() != "-6" || eval(t, rt, m, "c - last").String() != "0" {
		t.Errorf("scroll: a %v b %v c %v last %v", eval(t, rt, m, "a"), eval(t, rt, m, "b"), eval(t, rt, m, "c"), last)
	}
	if eval(t, rt, m, "msg").String() != "window does not exist" {
		t.Errorf("missing window: %v", eval(t, rt, m, "msg"))
	}
}

// TestTestMode: waitForEvent, pumpEvents and rearmLazyGlobals work only in Mudlet's test mode;
// waitForEvent returns the event name and its arguments (as Mudlet does), or times out.
func TestTestMode(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `ok, msg = pumpEvents(10)`)
	if eval(t, rt, m, "msg").String() != "pumpEvents: only available in test mode (set the MUDLET_TEST_MODE environment variable)" {
		t.Errorf("outside test mode: %v", eval(t, rt, m, "msg"))
	}
	rt, m, _ = newTestLayerMode(t, true)
	run(t, rt, m, `
		env = os.getenv("MUDLET_TEST_MODE")
		tempTimer(0.1, function() raiseEvent("specDone", 1, "two") end)
		ev, a, b = waitForEvent("specDone", 1000)
		x, tmsg = waitForEvent("neverRaised", 50)
		p = pumpEvents(20)
		r = rearmLazyGlobals()`)
	for expr, want := range map[string]string{"env": "1", "ev": "specDone", "a": "1", "b": "two", "p": "true", "r": "false",
		"tmsg": "waitForEvent: timed out after 50ms waiting for event 'neverRaised'"} {
		if got := eval(t, rt, m, expr).String(); got != want {
			t.Errorf("%s = %q, want %q", expr, got, want)
		}
	}
}
