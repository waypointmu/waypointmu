// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/gmcp/gnext/mux"
	"github.com/waypointmu/waypointmu/swp/wire"
)

var testCaps = mux.Caps{Classes: []string{"cell"}, Features: []string{"GNext 1"}}

func gplusOf(r *recorder) []string {
	var out []string
	for _, m := range r.all() {
		switch p := m.Payload.(type) {
		case GPlusOpen:
			out = append(out, "open")
		case GPlusData:
			out = append(out, p.Pkg)
		case GPlusClose:
			out = append(out, "close")
		}
	}
	return out
}

// gplusRig is a relay with session "live" whose game is at gameHost, passing GMCP+ on.
func gplusRig(t *testing.T) (*rig, *mux.Mux, func() []string) {
	t.Helper()
	r := newRig(t, false, nil)
	r.e.addSession("live")
	var mu sync.Mutex
	var game []string
	var m *mux.Mux
	m = mux.New(mux.Options{
		Send: func(_, pkg string, _ json.RawMessage) error {
			mu.Lock()
			defer mu.Unlock()
			game = append(game, pkg)
			return nil
		},
		Supports: func(string, []string) bool { return true },
	})
	r.e.on(func() { m.Up("w", "127.0.0.1", 4000) })
	r.e.srv.GPlus = &GPlusHost{Mux: m, Session: func(_ wire.Peer, id string) (string, bool) { return "w", id == "live" }}
	return r, m, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(game)
	}
}

func TestGPlusPassThroughAndRelayFetch(t *testing.T) {
	body := []byte(strings.Repeat("a package ", 60000)) // more than one chunk
	files := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer files.Close()
	r, m, game := gplusRig(t)
	rec := &recorder{}
	l := r.link(t, rec, "operator", nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if !l.Has(FeatGPlus) {
		t.Fatal("not agreed")
	}
	l.GPlusJoin("live", testCaps)
	l.GPlusJoin("live", testCaps) // the same again restarts nothing
	eventually(t, "open", func() bool { return len(gplusOf(rec)) > 0 })
	offer := gmcpkg.Offer{ID: "dev/g/p", Version: "1", Manifest: "m", SHA256: gmcpkg.Hash(body), Size: len(body), URL: files.URL + "/p"}
	r.e.on(func() {
		w, _ := json.Marshal(map[string]any{"edition": 1, "limits": map[string]any{}, "packages": []any{
			map[string]any{"id": offer.ID, "version": "1", "manifest_sha256": "m", "sha256": offer.SHA256, "size": offer.Size, "url": offer.URL}}})
		m.FromGame("w", "GNext.Core.Welcome", w)
	})
	eventually(t, "the welcome", func() bool { return slices.Contains(gplusOf(rec), "GNext.Core.Welcome") })
	if n := len(slices.DeleteFunc(gplusOf(rec), func(s string) bool { return s != "open" })); n != 1 {
		t.Fatalf("opened %d times", n)
	}
	if err := l.GPlusSend("live", "GNext.Cmd", []byte(`{"id":1,"cmd":"a.b"}`)); err != nil {
		t.Fatal(err)
	}
	if err := l.GPlusSend("live", "Char.Login.Credentials", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the command at the game", func() bool { return slices.Contains(game(), "GNext.Cmd") })
	got, plain, err := l.GPlusFetch(ctx5(t), "live", offer)
	if err != nil || !plain || string(got) != string(body) {
		t.Fatal(len(got), plain, err)
	}
	if slices.Contains(game(), "Char.Login.Credentials") {
		t.Fatal("a display sent what it may not")
	}
	// only what the game offers, and only bytes that match it
	other := offer
	other.ID = "g/other"
	if _, _, err := l.GPlusFetch(ctx5(t), "live", other); err == nil {
		t.Fatal("fetched what was not offered")
	}
	r.e.on(func() {
		m.FromGame("w", "GNext.Package.Offer", []byte(`{"id":"dev/g/p","version":"1","manifest_sha256":"m","sha256":"`+
			gmcpkg.Hash([]byte("x"))+`","url":"`+offer.URL+`"}`))
		m.FromGame("w", "GNext.Package.Offer", []byte(`{"id":"dev/g/far","version":"1","manifest_sha256":"m","url":"https://elsewhere.example/p"}`))
	})
	if _, _, err := l.GPlusFetch(ctx5(t), "live", offer); err == nil {
		t.Fatal("bytes that do not match the offer were passed on")
	}
	if _, _, err := l.GPlusFetch(ctx5(t), "live", gmcpkg.Offer{ID: "dev/g/far", Version: "1", Manifest: "m"}); err == nil {
		t.Fatal("fetched from another host than the game's")
	}
	// suspended, the display holds nothing; resumed, it is opened again
	l.Suspend(ctx5(t))
	eventually(t, "closed", func() bool { return slices.Contains(gplusOf(rec), "close") })
	eventually(t, "left the mux", func() bool { var in bool; r.e.on(func() { in = m.Remote("w") }); return !in })
	if err := l.Resume(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "joined again", func() bool { var in bool; r.e.on(func() { in = m.Remote("w") }); return in })
	l.Close()
	eventually(t, "gone with the link", func() bool { var in bool; r.e.on(func() { in = m.Remote("w") }); return !in })
}

func TestGPlusNeedsOperatorAndANewRelay(t *testing.T) {
	r, m, game := gplusRig(t)
	rec := &recorder{}
	v := r.link(t, rec, "viewer", nil)
	if err := v.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	v.GPlusJoin("live", testCaps)
	if err := v.GPlusSend("live", "GNext.Cmd", []byte(`{"id":1}`)); err == nil {
		t.Fatal("a viewer sent")
	}
	// a relay from before this: the display stays a text display, with no errors
	old, _, oldGame := gplusRig(t)
	old.e.srv.GPlus = nil
	rec2 := &recorder{}
	l := old.link(t, rec2, "operator", nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if l.Has(FeatGPlus) {
		t.Fatal("agreed with a relay that has none")
	}
	x := NewLocal(LocalConfig{Relay: "Old", Sink: rec2, Runner: nil})
	x.SetLink(l)
	if handled, err := x.GPlusSend("w", "GNext.Cmd", "{}"); handled || err != nil || x.GPlus() {
		t.Fatal(handled, err)
	}
	l.GPlusJoin("live", testCaps)
	if s := l.Info(); s.State != StateAttached {
		t.Fatal(s)
	}
	var joined bool
	r.e.on(func() { joined = m.Remote("w") })
	if joined || len(game()) != 0 || len(oldGame()) != 0 || len(gplusOf(rec2)) != 0 {
		t.Fatal(joined, game(), oldGame())
	}
}

// A world renamed while a display is attached: the mux session is renamed, and what the display
// sends afterwards (a GNext.Cmd from its screens) must reach the game under the new name.
func TestGPlusDisplayKeepsWorkingAfterTheWorldIsRenamed(t *testing.T) {
	r, m, game := gplusRig(t)
	var cur atomic.Value
	cur.Store("w")
	r.e.srv.GPlus = &GPlusHost{Mux: m, Session: func(_ wire.Peer, id string) (string, bool) { return cur.Load().(string), id == "live" }}
	rec := &recorder{}
	l := r.link(t, rec, "operator", nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	l.GPlusJoin("live", testCaps)
	eventually(t, "open", func() bool { return len(gplusOf(rec)) > 0 })
	r.e.on(func() {
		m.FromGame("w", "GNext.Core.Welcome", []byte(`{"edition":1,"limits":{}}`))
	})
	eventually(t, "the welcome", func() bool { return slices.Contains(gplusOf(rec), "GNext.Core.Welcome") })
	if err := l.GPlusSend("live", "GNext.Cmd", []byte(`{"id":1,"cmd":"a.b"}`)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the command before the rename", func() bool { return slices.Contains(game(), "GNext.Cmd") })

	// the engine renames the world: its mux session and what the SWP session resolves to
	r.e.on(func() {
		m.Rename("w", "w2")
		cur.Store("w2")
	})
	before := len(slices.DeleteFunc(game(), func(s string) bool { return s != "GNext.Cmd" }))
	if err := l.GPlusSend("live", "GNext.Cmd", []byte(`{"id":2,"cmd":"a.b"}`)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the command after the rename", func() bool {
		return len(slices.DeleteFunc(game(), func(s string) bool { return s != "GNext.Cmd" })) == before+1
	})
	// and leaving still ends the port on the renamed session
	l.GPlusLeave("live")
	eventually(t, "the leave", func() bool {
		var left bool
		r.e.on(func() { left = !m.Remote("w2") })
		return left
	})
}
