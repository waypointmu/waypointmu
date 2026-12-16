// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui/wm"
)

func TestUIFocus(t *testing.T) {
	r, _ := newRT(t, Options{})
	if res := r.Inspect("w1", "wpmu.ui.focus('next')"); res.Error != nil || res.Values[0].Text != "nil" {
		t.Fatalf("without a client: %+v", res)
	}
	var got [3]string
	r.SetFocus(func(world, op, arg string) (any, error) {
		got = [3]string{world, op, arg}
		return "devtools", nil
	})
	res := r.Inspect("w1", "wpmu.ui.focus('goto', 'devtools')")
	if res.Error != nil || res.Values[0].Text != `"devtools"` || got != [3]string{"w1", "goto", "devtools"} {
		t.Fatalf("%+v %v", res, got)
	}
}

// clipKindForTest is the owner kind the fake host reports to the clipboard gate.
var clipKindForTest = perm.User

func (h *fakeHost) ClipboardPrincipal(world, owner string) perm.Principal {
	return perm.Principal{Kind: clipKindForTest, ID: owner, World: world}
}

// wpmu.clipboard: a world or game package is refused before the head is called (set and get); the
// player's own script gets the head's text and writes through to the head.
func TestClipboardGetAndSetRefusals(t *testing.T) {
	defer func() { clipKindForTest = perm.User }()
	r, _ := newRT(t, Options{})
	var written []string
	r.SetClipboard(func(owner, world, text string) error { written = append(written, text); return nil })
	r.SetClipboardRead(func(owner, world string) (string, error) { return "copied", nil })

	res := r.Inspect("w1", "wpmu.clipboard.get()")
	if res.Error != nil || len(res.Values) == 0 || !strings.Contains(res.Values[0].Text, "copied") {
		t.Fatalf("user get: %+v", res)
	}
	if res := r.Inspect("w1", "wpmu.clipboard.set('hi')"); res.Error != nil || len(written) != 1 || written[0] != "hi" {
		t.Fatalf("user set: %+v %v", res, written)
	}

	clipKindForTest = perm.WorldPkg
	res = r.Inspect("w1", "wpmu.clipboard.get()")
	if res.Error != nil || len(res.Values) < 2 || !strings.Contains(res.Values[1].Text, "may not read the clipboard") {
		t.Fatalf("world package get: %+v", res)
	}
	res = r.Inspect("w1", "wpmu.clipboard.set('x')")
	if res.Error != nil || len(res.Values) < 2 || !strings.Contains(res.Values[1].Text, "without your consent") || len(written) != 1 {
		t.Fatalf("world package set: %+v %v", res, written)
	}
}

// wpmu.ui.pointer: nil before any head reports, then the last report as a table.
func TestUIPointerReadsTheLastReport(t *testing.T) {
	r, _ := newRT(t, Options{})
	wm.SetPointer("gui", 0, 0, false)
	wm.SetPointer("gui", 4.5, 2, true)
	res := r.Inspect("w1", "local p = wpmu.ui.pointer(); return p.x, p.y, p.inside")
	if res.Error != nil || len(res.Values) != 3 || res.Values[0].Text != "4.5" || res.Values[1].Text != "2" || res.Values[2].Text != "true" {
		t.Fatalf("%+v", res)
	}
}
