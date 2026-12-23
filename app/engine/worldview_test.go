// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strconv"
	"strings"
	"testing"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// holderLink is an AttachedLink that also says whose relay it is (the holder id and pinned
// fingerprint of remote.Info).
type holderLink struct {
	fakeLink
	holder, fp string
}

func (l *holderLink) HolderID() string    { return l.holder }
func (l *holderLink) Fingerprint() string { return l.fp }

func wvAttach(t *testing.T, e *Engine, relay, rid, name, host string, port int, link AttachedLink) *AttachedRunner {
	t.Helper()
	r := e.AttachedRunner(relay, func(id string) string { return "@" + relay + "/" + id })
	if link != nil {
		r.SetLink(link)
	}
	_ = e.Do(func() {
		r.Session(host+":"+strconv.Itoa(port)+" @"+relay, proto.SessionInfo{ID: rid, Name: name, Host: host, Port: port, State: proto.StateConnected})
	})
	return r
}

func wvWorld(e *Engine, ref string) (v WorldView, ok bool) {
	_ = e.Do(func() { v, ok = e.world(ref) })
	return
}

// Every form a relay world goes by resolves to one view, answering the canonical forms.
func TestWorldResolverAcceptsEveryRefForm(t *testing.T) {
	e, _ := newEngine(t)
	wvAttach(t, e, "Tailscale", "s1", "CobraTrekTest", "trek.example", 4201, nil)
	base, ok := wvWorld(e, "Tailscale/CobraTrekTest")
	if !ok {
		t.Fatal("the label does not resolve")
	}
	if base.Label != "Tailscale/CobraTrekTest" || base.Name != "CobraTrekTest" || base.Relay != "Tailscale" || base.Kind != "attached" ||
		base.Transport != "@Tailscale/s1" || !strings.HasPrefix(base.WorldID, "r_") || base.Key != "trek.example:4201 @Tailscale" || base.Game != "trek.example:4201" {
		t.Fatalf("%+v", base)
	}
	for _, ref := range []string{base.WorldID, "tailscale/cobratrektest", "CobraTrekTest", "trek.example:4201 @Tailscale", "@Tailscale/s1", "trek.example:4201", "TREK.example:4201"} {
		v, ok := wvWorld(e, ref)
		if !ok || v.WorldID != base.WorldID || v.Transport != base.Transport {
			t.Errorf("ref %q: ok=%v %+v", ref, ok, v)
		}
	}
	if _, ok := wvWorld(e, "nothing"); ok {
		t.Error("an unknown ref resolved")
	}
	if got := e.activationKey(base.WorldID); got != base.Key {
		t.Errorf("activationKey(id) = %q", got)
	}
	if got := e.activationKey("Tailscale/CobraTrekTest"); got != base.Key {
		t.Errorf("activationKey(label) = %q", got)
	}
}

// A direct quick connect gets an address-derived id and is listed; two direct and relay worlds of one
// label get a suffix; the plain name is ambiguous then.
func TestWorldResolverQuickConnectAndCollisions(t *testing.T) {
	g := newScriptGame(t, "hello\r\n", nil)
	e, _ := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "quick", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	v, ok := wvWorld(e, "quick")
	if !ok || v.Kind != "direct" || !strings.HasPrefix(v.WorldID, "a_") || v.Label != "quick" || v.Saved {
		t.Fatalf("%+v %v", v, ok)
	}
	if again, _ := wvWorld(e, v.WorldID); again.direct != v.direct {
		t.Error("the id does not resolve")
	}
	var rows []string
	_ = e.Do(func() {
		for _, r := range (jsWorlds{e}).Worlds() {
			rows = append(rows, r.ID+"|"+r.Name+"|"+r.Kind)
		}
	})
	if len(rows) != 1 || rows[0] != v.WorldID+"|quick|direct" {
		t.Fatalf("quick connect not listed once: %v", rows)
	}
	// two relay worlds with the same relay and name (two games)
	wvAttach(t, e, "home", "s1", "Trek", "a.example", 4201, nil)
	wvAttach(t, e, "home", "s2", "Trek", "b.example", 4202, nil)
	var labels []string
	_ = e.Do(func() {
		for _, w := range e.worlds() {
			if w.Relay == "home" {
				labels = append(labels, w.Label)
			}
		}
	})
	if len(labels) != 2 || labels[0] == labels[1] || !strings.HasPrefix(labels[0], "home/Trek (") || !strings.HasPrefix(labels[1], "home/Trek (") {
		t.Fatalf("labels %v", labels)
	}
	if _, ok := wvWorld(e, "home/Trek"); ok {
		t.Error("the bare ambiguous label resolved")
	}
	if _, ok := wvWorld(e, "Trek"); ok {
		t.Error("the ambiguous plain name resolved")
	}
	if w, ok := wvWorld(e, labels[1]); !ok || w.Label != labels[1] {
		t.Errorf("the suffixed label does not resolve: %+v", w)
	}
}

// The id of a relay world with no saved record comes from the holder id, else the fingerprint, else
// the relay's name; it is the same after the tab is replaced, and differs between two holders.
func TestWorldIDOfARelayWorld(t *testing.T) {
	id := func(link AttachedLink, relay string) (string, string) {
		e, _ := newEngine(t)
		wvAttach(t, e, relay, "s1", "Trek", "a.example", 4201, link)
		v, _ := wvWorld(e, "a.example:4201")
		return v.WorldID, v.IDSource
	}
	byHolder, src := id(&holderLink{holder: "H1", fp: "F1"}, "home")
	if src != "holder" {
		t.Fatalf("source %s", src)
	}
	if again, _ := id(&holderLink{holder: "H1", fp: "other"}, "renamed"); again != byHolder {
		t.Error("the holder id should win over the fingerprint and the relay's name")
	}
	if other, _ := id(&holderLink{holder: "H2"}, "home"); other == byHolder {
		t.Error("two holders share an id")
	}
	byFP, src := id(&holderLink{fp: "F1"}, "home")
	if src != "fingerprint" || byFP == byHolder {
		t.Errorf("%s %s", src, byFP)
	}
	byName, src := id(nil, "home")
	if src != "relay-name" || byName == byFP {
		t.Errorf("%s %s", src, byName)
	}
	// the tab is replaced: the id and every answer but the transport stay
	e, _ := newEngine(t)
	r := wvAttach(t, e, "home", "s1", "Trek", "a.example", 4201, &holderLink{holder: "H1"})
	before, _ := wvWorld(e, "home/Trek")
	_ = e.Do(func() {
		r.Session("a.example:4201 @home", proto.SessionInfo{ID: "s1", Name: "Trek", Host: "a.example", Port: 4201, State: proto.StateEnded})
		r.Session("a.example:4201 @home", proto.SessionInfo{ID: "s9", Name: "Trek", Host: "a.example", Port: 4201, State: proto.StateConnected})
	})
	after, ok := wvWorld(e, "home/Trek")
	if !ok || after.WorldID != before.WorldID || after.Label != before.Label || after.Transport == before.Transport {
		t.Fatalf("before %+v after %+v", before, after)
	}
	if old, ok := wvWorld(e, "@home/s1"); !ok || old.WorldID != before.WorldID {
		t.Error("the old tab no longer resolves (compat)")
	}
}

// A saved world a relay holds is one entry in wpmu.worlds, with the saved name and id; the relay's
// own record id is only a transport attribute.
func TestWorldsMergesASavedWorldHeldByARelay(t *testing.T) {
	e, _ := newEngine(t)
	e.o.Worlds = func() []gtfparser.WorldInfo {
		return []gtfparser.WorldInfo{{Name: "MyTrek", Host: "a.example", Port: "4201", ID: "w_mine"}}
	}
	e.SetWorldRecords(pfRecords{refs: []js.WorldRef{{Name: "MyTrek", ID: "w_mine", Host: "a.example", Port: 4201}}})
	r := e.AttachedRunner("home", func(id string) string { return "@home/" + id })
	_ = e.Do(func() {
		r.Session("a.example:4201 @home", proto.SessionInfo{ID: "s1", Name: "relayname", Host: "a.example", Port: 4201, State: proto.StateConnected, WorldID: "w_theirs"})
	})
	v, ok := wvWorld(e, "w_mine")
	if !ok || v.Name != "MyTrek" || v.Label != "home/MyTrek" || !v.Saved || v.WorldID != "w_mine" {
		t.Fatalf("%+v %v", v, ok)
	}
	var rows []string
	_ = e.Do(func() {
		for _, w := range (jsWorlds{e}).Worlds() {
			rows = append(rows, w.ID+"|"+w.Name+"|"+w.Label+"|"+w.Kind+"|"+w.Transport)
		}
	})
	if len(rows) != 1 || rows[0] != "w_mine|MyTrek|home/MyTrek|attached|@home/s1" {
		t.Fatalf("rows %v", rows)
	}
}
