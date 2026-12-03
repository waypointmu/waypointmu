// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"testing"

	"github.com/itsnotyoutoday/waypointmu/ui"
)

func TestParseShortcut(t *testing.T) {
	for in, want := range map[string]string{
		"ctrl+shift+s": "Ctrl+Shift+S", "Shift+Ctrl+S": "Ctrl+Shift+S", "F5": "F5", "Ctrl++": "Ctrl++",
		"Ctrl+,": "Ctrl+,", "Ctrl+K, Ctrl+S": "Ctrl+K, Ctrl+S", ",": ",", "A, B, C, D": "A, B, C, D",
	} {
		got, err := ParseShortcut(in)
		if err != nil || got != want {
			t.Errorf("ParseShortcut(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"Ctrl+", "Hyper+S", "Ctrl+Nope", "A, B, C, D, E", "Ctrl+K, Ctrll+S"} {
		if _, err := ParseShortcut(bad); err == nil {
			t.Errorf("ParseShortcut(%q) accepted", bad)
		}
	}
}

func TestCommandSet(t *testing.T) {
	changes := 0
	var got []ui.Event
	s := NewCommandSet(func() { changes++ }, func(_ ui.Owner, e ui.Event) { got = append(got, e) })
	if _, err := s.Add(Command{Owner: "a"}); err != ErrNoName {
		t.Fatalf("no name: %v", err)
	}
	if _, err := s.Add(Command{Owner: "a", Name: "x", Toolbar: true, MenuPath: "M"}); err != ErrMenuPathToolbar {
		t.Fatalf("menu path on a toolbar-only command: %v", err)
	}
	id, err := s.Add(Command{Owner: "a", Name: "Speech", Shortcut: "ctrl+shift+s"})
	if err != nil || id != 1 {
		t.Fatalf("add: %d %v", id, err)
	}
	if c, _ := s.Get(id); !c.Menu || !c.Toolbar || !c.Enabled || c.Shortcut != "Ctrl+Shift+S" {
		t.Errorf("defaults: %+v", c)
	}
	if _, err := s.Add(Command{Owner: "b", Name: "Other", Shortcut: "Ctrl+Shift+S"}); err == nil {
		t.Error("a second command took the same shortcut")
	}
	hidden, _ := s.Add(Command{Owner: "b", Name: "Waiting", Pending: true})
	if len(s.List()) != 1 || len(s.Find("spee")) != 1 {
		t.Errorf("list %v find %v", s.List(), s.Find("spee"))
	}
	if err := s.Run(hidden, "w"); err == nil {
		t.Error("a pending command ran")
	}
	var to []ui.Owner
	s.callback = func(o ui.Owner, e ui.Event) { to = append(to, o); got = append(got, e) }
	sinkID, _ := s.Add(Command{Owner: "pkg:x", Sink: "mudlet:w", Name: "Routed"})
	_ = s.Run(sinkID, "w")
	if len(to) != 1 || to[0] != "mudlet:w" {
		t.Errorf("activation went to %v, want the sink", to)
	}
	got = nil
	if err := s.Run(id, "w"); err != nil || len(got) != 1 || got[0].Callback != "command:1:click" {
		t.Errorf("run: %v %v", err, got)
	}
	if s.Update("b", id, func(c *Command) { c.Enabled = false }) {
		t.Error("another owner changed the command")
	}
	s.Update("", id, func(c *Command) { c.Enabled = false })
	if err := s.Run(id, "w"); err == nil {
		t.Error("a disabled command ran")
	}
	s.RemoveOwner("a")
	if _, ok := s.Get(id); ok || changes == 0 {
		t.Error("RemoveOwner left the command")
	}
}

func TestWMCommandsEventsAndCloseOwner(t *testing.T) {
	var evs []Event
	w, err := New(Options{Trees: ui.NewTrees(ui.Options{}), Session: "w", Events: func(e Event) { evs = append(evs, e) }})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := w.Commands().Add(Command{Owner: "pkg", Name: "Go"})
	if len(evs) == 0 || evs[len(evs)-1].Kind != "commands" {
		t.Errorf("no commands event: %v", evs)
	}
	w.CloseOwner("pkg")
	if _, ok := w.Commands().Get(id); ok {
		t.Error("CloseOwner kept the package's command")
	}
}
