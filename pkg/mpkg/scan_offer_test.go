// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
)

// Only a plan the scan answers for in every change goes ahead unasked.
func TestScanAnswers(t *testing.T) {
	ok := gmcpkg.Change{ID: "dev/a/hud", ScanAnswers: true}
	with := func(f func(*gmcpkg.Change)) gmcpkg.Plan {
		c := ok
		f(&c)
		return gmcpkg.Plan{Changes: []gmcpkg.Change{ok, c}}
	}
	if !scanAnswers(gmcpkg.Plan{Changes: []gmcpkg.Change{ok}}) || scanAnswers(gmcpkg.Plan{}) {
		t.Fatal("one, or none")
	}
	for name, f := range map[string]func(*gmcpkg.Change){
		"not scan-answered": func(c *gmcpkg.Change) { c.ScanAnswers = false },
		"needs a yes":       func(c *gmcpkg.Change) { c.NeedsRun = true },
		"asks more":         func(c *gmcpkg.Change) { c.Permissions = []gmcpkg.PermissionAsk{{Name: "media"}} },
		"takes over":        func(c *gmcpkg.Change) { c.Takeover = &gmcpkg.Takeover{} },
		"uses other code":   func(c *gmcpkg.Change) { c.UsesCodeOf = []string{"x"} },
	} {
		if scanAnswers(with(f)) {
			t.Error(name)
		}
	}
}

func TestConvertedLines(t *testing.T) {
	lines := strings.Join(convertedLines(gmcpkg.Change{ID: "cv/mudlet/x-01234567", Converted: &gmcpkg.ConvertedInfo{Source: "mudlet",
		SourceSHA: "abc", Author: "Someone", Unconverted: []gmcpkg.Unconverted{{What: "a timer"}}, Found: []string{"send"}}}), "\n")
	for _, want := range []string{"CONVERTED from a mudlet", "Nobody vouches", "Someone", "a timer", "abc", "scan found"} {
		if !strings.Contains(lines, want) {
			t.Error(want, lines)
		}
	}
}

func TestInputFlowLine(t *testing.T) {
	flow := func(certainty string, by ...string) string {
		return inputFlowLine(&gmcpkg.InputFlow{UsedFor: []string{"alias"}, LeavesBy: by, Certainty: certainty})
	}
	if inputFlowLine(nil) != "" || inputFlowLine(&gmcpkg.InputFlow{Certainty: "traced"}) != "" {
		t.Error("says something with nothing to say")
	}
	if s := flow("traced"); !strings.Contains(s, "nothing found leaving") {
		t.Error(s)
	}
	if s := flow("traced", "net:x.example"); !strings.Contains(s, "sends it to x.example") {
		t.Error(s)
	}
	for _, s := range []string{flow("unknown"), flow("unknown", "file"), flow("", "file")} {
		if !strings.Contains(s, "can't tell") {
			t.Error(s)
		}
	}
}
