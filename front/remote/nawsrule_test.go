// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"slices"
	"sync"
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
)

// fakeRule is a display's %wrap rule: fixed 0 is "the window's columns".
type fakeRule struct {
	mu    sync.Mutex
	fixed int
	subs  []func()
}

func (r *fakeRule) NAWSWidth(cols int) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fixed > 0 {
		return r.fixed
	}
	return cols
}
func (r *fakeRule) OnNAWSChange(f func()) { r.mu.Lock(); r.subs = append(r.subs, f); r.mu.Unlock() }
func (r *fakeRule) set(n int) {
	r.mu.Lock()
	r.fixed = n
	subs := append([]func(){}, r.subs...)
	r.mu.Unlock()
	for _, f := range subs {
		f()
	}
}

// A display with a width rule sends the width to tell the game with every size: after an attach, when
// the window resizes, and again for EVERY attached session when /wrap N, /wrap off (back to the columns)
// change the rule.
func TestLinkSendsTheWidthTheRuleGives(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("a")
	r.e.addSession("b")
	var l *Link
	gh := gui.NewHead(gui.Options{Emit: gui.EmitFunc(func(string, any) {}), Input: func(in head.Input) { l.Input(in) }})
	l = r.link(t, gh, "operator", nil)
	rule := &fakeRule{}
	l.SetNAWSRule(rule)
	gh.Resize("a", 120, 40, false)
	gh.Resize("b", 100, 30, false)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	has := func(s string) func() bool { return func() bool { return slices.Contains(r.e.resizesCopy(), s) } }
	eventually(t, "plain width after attach", has("a 120x40 naws=120"))
	eventually(t, "plain width after attach b", has("b 100x30 naws=100"))

	rule.set(70) // /wrap 70
	eventually(t, "wrap 70 on a", has("a 120x40 naws=70"))
	eventually(t, "wrap 70 on b, not only the one in front", has("b 100x30 naws=70"))

	gh.Resize("a", 90, 40, false) // the window moves while wrapped: the wrap width still rules
	eventually(t, "resize under wrap", has("a 90x40 naws=70"))

	rule.set(0) // /wrap off
	eventually(t, "wrap off on a", has("a 90x40 naws=90"))
	eventually(t, "wrap off on b", has("b 100x30 naws=100"))
}

// A display without a rule (an older engine, a terminal client) sends the plain resize, which an older
// relay understands.
func TestLinkWithoutRuleSendsPlainResize(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("a")
	var l *Link
	gh := gui.NewHead(gui.Options{Emit: gui.EmitFunc(func(string, any) {}), Input: func(in head.Input) { l.Input(in) }})
	l = r.link(t, gh, "operator", nil)
	gh.Resize("a", 120, 40, false)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "plain resize", func() bool { return slices.Contains(r.e.resizesCopy(), "a 120x40") })
	for _, s := range r.e.resizesCopy() {
		if len(s) > 5 && s[len(s)-6:len(s)-1] == "naws=" {
			t.Fatalf("a naws message from a display with no rule: %q", s)
		}
	}
}
