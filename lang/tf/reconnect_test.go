// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/gtfparser"
)

// end closes world's connection the way a client does when the game hangs up: the session stays
// (a zombie) and TF forgets a temporary world.
func end(h *Host, f *fake, world string) {
	f.sessions[world] = false
	h.in.WorldClosed(world)
}

func connects(f *fake) []string {
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, "connect ") {
			out = append(out, c)
		}
	}
	return out
}

func lastText(f *fake) string {
	for i := len(f.calls) - 1; i >= 0; i-- {
		if strings.HasPrefix(f.calls[i], "text ") {
			return f.calls[i]
		}
	}
	return ""
}

func TestReconnectUnnamedWorld(t *testing.T) {
	f := &fake{}
	h := newHost(t, f)
	h.in.Exec("/connect 127.0.0.1 4201")
	if got := connects(f); len(got) != 1 || got[0] != "connect (unnamed1) 127.0.0.1 4201" {
		t.Fatalf("connect: %q", got)
	}
	// still connected: nothing happens
	f.calls = nil
	h.in.Exec("/reconnect")
	if got := lastText(f); got != "text : % (unnamed1) is still connected; /dc first" || len(connects(f)) != 0 {
		t.Fatalf("still connected: %q %q", got, connects(f))
	}
	end(h, f, "(unnamed1)")
	if _, ok := h.in.World("(unnamed1)"); ok {
		t.Fatal("TF kept the temporary world")
	}
	// /connect by name cannot reach it; /reconnect can, at the same address and name
	f.calls = nil
	h.in.Exec("/reconnect")
	if got := connects(f); len(got) != 1 || got[0] != "connect (unnamed1) 127.0.0.1 4201" {
		t.Fatalf("reconnect: %q (calls %q)", got, f.calls)
	}
	if w, ok := h.in.World("(unnamed1)"); !ok || !w.Temp {
		t.Fatalf("the temporary world is not defined again: %+v %v", w, ok)
	}
}

func TestReconnectNamedWorld(t *testing.T) {
	f := &fake{}
	h := newHost(t, f)
	h.in.DefineWorld(gtfparser.WorldInfo{Name: "game", Character: "alice", Password: "secret", Host: "example.org", Port: "4201", SSL: true})
	h.in.DefineWorld(gtfparser.WorldInfo{Name: "other", Host: "example.net", Port: "23"})
	h.in.Exec("/connect game")
	h.in.Exec("/connect other")
	if len(connects(f)) != 2 {
		t.Fatalf("calls %q", f.calls)
	}
	end(h, f, "game")
	// the world was redefined since: the address it last connected to wins
	h.in.DefineWorld(gtfparser.WorldInfo{Name: "game", Host: "moved.example.org", Port: "9999", SSL: true})
	f.calls = nil
	h.in.Exec("/reconnect game")
	if got := connects(f); len(got) != 1 || got[0] != "connect game example.org 4201 ssl" {
		t.Fatalf("reconnect game: %q (calls %q)", got, f.calls)
	}
	f.calls = nil
	h.in.Exec("/reconnect other")
	if got := lastText(f); got != "text : % other is still connected; /dc first" {
		t.Fatalf("other: %q", got)
	}
}

func TestReconnectNothing(t *testing.T) {
	f := &fake{}
	h := newHost(t, f)
	h.in.Exec("/reconnect")
	if got := lastText(f); !strings.Contains(got, "% /reconnect: there is no world to reconnect") {
		t.Fatalf("no world: %q", got)
	}
	h.in.Exec("/reconnect nowhere")
	if got := lastText(f); got != "text : % /reconnect: nowhere: no such world, and it has not been connected; use /connect" {
		t.Fatalf("unknown world: %q", got)
	}
	if len(connects(f)) != 0 {
		t.Fatal("connected anyway")
	}
}

// A defined world that never connected here reconnects at its definition (a session carried over a restart).
func TestReconnectDefinedWorld(t *testing.T) {
	f := &fake{}
	h := newHost(t, f)
	h.in.DefineWorld(gtfparser.WorldInfo{Name: "game", Host: "example.org", Port: "4201"})
	h.in.Exec("/reconnect game")
	if got := connects(f); len(got) != 1 || got[0] != "connect game example.org 4201" {
		t.Fatalf("got %q", got)
	}
}

// A world renamed while connected reconnects under its new name.
func TestReconnectAfterRename(t *testing.T) {
	f := &fake{}
	h := newHost(t, f)
	h.in.Exec("/connect 127.0.0.1 4201")
	h.in.Exec("/renameworld (unnamed1) keeper")
	end(h, f, "keeper")
	f.calls = nil
	h.in.Exec("/reconnect")
	if got := connects(f); len(got) != 1 || got[0] != "connect keeper 127.0.0.1 4201" {
		t.Fatalf("reconnect: %q (calls %q)", got, f.calls)
	}
}
