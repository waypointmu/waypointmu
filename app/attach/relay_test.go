// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"errors"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
)

// relayRig is a relay holding the ended session "old" (a /connect host port world) and a service
// paired with it as "Nexus-tailscale". reconnects makes it serve ext.head's session feature.
func relayRig(t *testing.T, reconnects bool) (*rig, *Service, *window, string) {
	t.Helper()
	r := newRig(t)
	r.e.addSession("old")
	r.e.mu.Lock()
	r.e.sessions["old"].info = proto.SessionInfo{ID: "old", Name: "(unnamed1)", Host: "localhost", Port: 4101, State: proto.StateEnded,
		EndReason: proto.EndConnectFailed}
	r.e.mu.Unlock()
	if reconnects {
		r.e.srv.Reconnect = func(_ wire.Peer, session string) (proto.SessionInfo, error) {
			if session != "old" {
				return proto.SessionInfo{}, wire.Errf(proto.ErrNoSuchSession, "no such session")
			}
			r.e.addSession("new")
			r.e.mu.Lock()
			defer r.e.mu.Unlock()
			r.e.sessions["new"].info = proto.SessionInfo{ID: "new", Name: "(unnamed2)", Host: "localhost", Port: 4101, State: proto.StateConnecting}
			return r.e.sessions["new"].info, nil
		}
	}
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	_, err := s.Pair(r.host, r.port, "Nexus-tailscale", r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	id := Join(cfg.Squatters()[0].ID, "old")
	eventually(t, "attached", func() bool { _, ok := w.session(id); return ok })
	return r, s, w, id
}

func TestReconnectAWorldOnTheRelay(t *testing.T) {
	_, s, w, id := relayRig(t, true)
	in, err := s.ReconnectWorld(id)
	if err != nil {
		t.Fatal(err)
	}
	q, _, _ := Split(id)
	if in.ID != Join(q, "new") || in.Name != "localhost:4101 @Nexus-tailscale" || in.ViaName != "Nexus-tailscale" {
		t.Fatalf("reconnected %+v", in)
	}
	if _, ok := w.session(Join(q, "new")); !ok {
		t.Fatal("the window did not hear of the new session")
	}
}

func TestReconnectOnARelayTooOld(t *testing.T) {
	_, s, _, id := relayRig(t, false)
	_, err := s.ReconnectWorld(id)
	if !errors.Is(err, ErrRelayTooOld) || !strings.Contains(err.Error(), "Nexus-tailscale runs a wpmu too old") {
		t.Fatalf("err %v", err)
	}
}

func TestRelayWorldLabels(t *testing.T) {
	_, _, w, id := relayRig(t, false)
	if in, _ := w.session(id); in.Name != "localhost:4101 @Nexus-tailscale" {
		t.Fatalf("the window shows %q", in.Name)
	}
	for _, c := range []struct {
		name, host string
		port       int
		want       string
	}{
		{"(unnamed1)", "localhost", 4101, "localhost:4101 @Nexus"},
		{"(unnamed12)", "mud.example", 23, "mud.example:23 @Nexus"},
		{"", "mud.example", 23, "mud.example:23 @Nexus"},
		{"Cave", "cave.example", 4201, "Cave"},
		{"(unnamed)x", "h", 1, "(unnamed)x"},
	} {
		if got := RelayLabel(c.name, c.host, c.port, "Nexus"); got != c.want {
			t.Errorf("%q: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestOpenOnARelayByName(t *testing.T) {
	_, s, _, _ := relayRig(t, false)
	// the fake relay refuses every connect, which proves the request reached it
	if _, err := s.OpenOn("nexus-TAILSCALE", proto.World{Host: "mud", Port: 23}); err == nil || !strings.Contains(err.Error(), "no") {
		t.Fatalf("by name: %v", err)
	}
	if _, err := s.OpenOn("elsewhere", proto.World{Host: "mud", Port: 23}); err == nil || !strings.Contains(err.Error(), "no relay elsewhere") {
		t.Fatalf("unknown relay: %v", err)
	}
}
