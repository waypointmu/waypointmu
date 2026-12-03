// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"testing"
)

// TestMMCPStubs: the seven mmcp fields Mudlet 4.22 already had but the inventory missed answer
// with our clear "not supported" error instead of Lua's "attempt to call a nil value".
func TestMMCPStubs(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	for _, f := range []string{"accept", "deny", "peek", "request", "setDoNotDisturb", "startServer", "stopServer"} {
		run(t, rt, m, `ok, msg = pcall(mmcp.`+f+`, "x")`)
		msg := eval(t, rt, m, "msg").String()
		if eval(t, rt, m, "ok").String() != "false" || !strings.Contains(msg, "mmcp."+f) || !strings.Contains(msg, "WaypointMU") {
			t.Errorf("mmcp.%s: want the not-supported stub, got %q", f, msg)
		}
	}
}

// TestWindowTypeAndNameClashes: windowType names every kind, and a name is held by one window:
// a label cannot share a name with any other window nor another window with a label's (Mudlet
// 5.x, mudlet.nameTakenByOtherKind), and a creator never silently replaces a window of another
// kind.
func TestWindowTypeAndNameClashes(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		createLabel("lab", 0, 0, 10, 10, 1)
		createMiniConsole("mini", 0, 0, 10, 10)
		createScrollBox("box", 0, 0, 10, 10)
		createCommandLine("cmd", 0, 0, 10, 10)
		createTextEdit("ed", 0, 0, 10, 10)
		createBuffer("buf")
		openUserWindow("uw")`)
	for name, want := range map[string]string{"main": "main", "lab": "label", "mini": "miniconsole", "box": "scrollbox",
		"cmd": "commandline", "ed": "textedit", "buf": "buffer", "uw": "userwindow"} {
		if got := eval(t, rt, m, `windowType("`+name+`")`).String(); got != want {
			t.Errorf("windowType(%q) = %q, want %q", name, got, want)
		}
	}
	cases := []struct{ code, want string }{
		{`createMiniConsole("lab", 0, 0, 5, 5)`, "label with the name 'lab' already exists"},
		{`createScrollBox("lab", 0, 0, 5, 5)`, "label with the name 'lab' already exists"},
		{`createCommandLine("lab", 0, 0, 5, 5)`, "label with the name 'lab' already exists"},
		{`createBuffer("lab")`, "label with the name 'lab' already exists"},
		{`openUserWindow("lab")`, "label with the name 'lab' already exists"},
		{`createLabel("mini", 0, 0, 5, 5, 1)`, "a miniconsole/userwindow with the name 'mini' already exists"},
		{`createLabel("box", 0, 0, 5, 5, 1)`, "a scroll box, command line or text edit with the name 'box' already exists"},
		{`createMiniConsole("box", 0, 0, 5, 5)`, "a scroll box, command line or text edit with the name 'box' already exists"},
		{`createBuffer("ed")`, "a scroll box, command line or text edit with the name 'ed' already exists"},
		{`createBuffer("buf")`, "a miniconsole/userwindow with the name 'buf' already exists"},
		{`createTextEdit("mini", 0, 0, 5, 5)`, "a miniconsole/userwindow with the name 'mini' already exists"},
		{`openUserWindow("mini")`, "userwindow 'mini' already exists"},
	}
	for _, c := range cases {
		run(t, rt, m, `r1, r2 = `+c.code)
		if got := eval(t, rt, m, "r2").String(); eval(t, rt, m, "r1").String() == "true" || got != c.want {
			t.Errorf("%s: got %v, %q; want a refusal %q", c.code, eval(t, rt, m, "r1"), got, c.want)
		}
	}
	// nothing was replaced
	for name, want := range map[string]string{"lab": "label", "box": "scrollbox", "ed": "textedit", "mini": "miniconsole"} {
		if got := eval(t, rt, m, `windowType("`+name+`")`).String(); got != want {
			t.Errorf("after the refusals windowType(%q) = %q, want %q", name, got, want)
		}
	}
	// and the Lua side agrees (GUIUtils' mudlet.nameTakenByOtherKind, Mudlet 5.x only)
	if eval(t, rt, m, `mudlet.nameTakenByOtherKind ~= nil`).String() == "true" {
		if got := eval(t, rt, m, `mudlet.nameTakenByOtherKind("mini", "label")`).String(); !strings.Contains(got, "already exists") {
			t.Errorf("nameTakenByOtherKind: %q", got)
		}
	}
}
