// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bytes"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/tfe"
)

// What a script made survives a restart: saved by one engine, loaded into a new one.
func TestScriptStateSurvivesRestart(t *testing.T) {
	a, ra := newEngine(t)
	for _, l := range []string{
		"/set keepme=a value with spaces",
		"/def -i greet = /set greeted=hello %*",
		`/def -t"* waves" waved = /set waver=%1`,
		"/def -b'^X' onkey = /set keyed=1",
		"/addworld -Tdiku saved Bob secret mud.example 4201",
		"/repeat -3600 1 /set never=1",
	} {
		a.ExecTyped("", l)
	}
	var state bytes.Buffer
	var err error
	if e := a.Do(func() { err = a.in.SaveState(&state) }); e != nil || err != nil {
		t.Fatal(e, err, ra.dump())
	}
	b, rb := newEngine(t)
	if e := b.Do(func() { err = b.in.LoadState(bytes.NewReader(state.Bytes())) }); e != nil || err != nil {
		t.Fatal(e, err)
	}
	if got := b.Var("keepme"); got != "a value with spaces" {
		t.Errorf("variable %q", got)
	}
	b.ExecTyped("", "/greet you")
	if got := b.Var("greeted"); got != "hello you" {
		t.Errorf("macro: %q\n%s", got, rb.dump())
	}
	_ = b.Do(func() {
		w, ok := b.in.World("saved")
		if !ok || w.Host != "mud.example" || w.Port != "4201" || w.Character != "Bob" || w.Password != "secret" || w.Type != "diku" {
			t.Errorf("world %v %+v", ok, w)
		}
		if _, ok := b.in.FindKey("\x18"); !ok {
			t.Error("key binding lost")
		}
		b.in.ProcessText(tfe.LineInput{World: "saved", Text: "Ann waves"})
		if _, ok := b.in.NextDue(); !ok {
			t.Error("timer lost")
		}
	})
	if got := b.Var("waver"); got != "Ann" {
		t.Errorf("trigger: %q", got)
	}
	b.ExecTyped("", "/recall -i 20")
	eventually(t, rb, "input history", func() bool { return rb.has("/greet you") })
	// a state that is not one changes nothing
	_ = b.Do(func() { err = b.in.LoadState(strings.NewReader("junk")) })
	if err == nil || b.Var("keepme") == "" {
		t.Errorf("junk: %v", err)
	}
}
