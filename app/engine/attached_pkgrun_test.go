// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/base64"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
	wsess "github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// fakeLink is the attach Local of one relay: what the world's scripts send goes here.
type fakeLink struct {
	mu    sync.Mutex
	sent  []string
	typed int
}

func (l *fakeLink) add(s string) {
	l.mu.Lock()
	l.sent = append(l.sent, s)
	l.mu.Unlock()
}
func (l *fakeLink) all() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.sent, "|")
}
func (l *fakeLink) Send(w, t string) error      { l.add("auto:" + t); return nil }
func (l *fakeLink) SendTyped(w, t string) error { l.add("typed:" + t); return nil }
func (l *fakeLink) SendGMCP(w, p, d string) error {
	l.add("gmcp:" + p)
	return nil
}
func (l *fakeLink) Typed(w string, fn func()) { fn() }
func (l *fakeLink) Auto(w string) bool        { return true }
func (l *fakeLink) Capture(w string, c []string, o wsess.CaptureOptions, done func([]string, error)) {
	done(nil, nil)
}
func (l *fakeLink) Echoed(w, t string) {}

// installAttachedStd installs a stand-in world package with a script into an attached world.
func installAttachedStd(t *testing.T, e *Engine, r *recorder, name, id, lang, src string, perms ...string) {
	t.Helper()
	author, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	p := stdtest.File(t, author, "p.mudcpk", `{"format":1,"id":"`+id+`","kind":"world","version":"1.0.0","title":"t","scope":"world",
		"targets":[{"platform":"waypointmu-client","versions":">=0.0.0","sandbox":"enforced"}],
		"permissions":[{"name":"send","reason":"answer the test"}`+extraPerms(perms)+`],
		"entries":[{"lang":"`+lang+`","file":"main.`+lang+`","priority":1}]}`, map[string]string{"main." + lang: src})
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.PackageInstallData(name, "p.mudcpk", base64.StdEncoding.EncodeToString(b))
		done <- err
	}()
	eventually(t, r, "the install question", func() bool { return len(e.PendingPackageConsents()) > 0 })
	if err := e.AnswerPackageConsent(e.PendingPackageConsents()[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A world package enabled for a relay-attached world runs in this client and hears the relay's GMCP:
// live messages and the relay's replayed state (what the game sent before this client attached),
// without this client taking control of the session; what it sends goes over the link.
func TestAttachedPackageHearsRelayGMCP(t *testing.T) {
	const src = `export function start(api) {
  api.send("ready " + JSON.stringify(wpmu.gmcp.get("Room.Info")) + " replayed=" + wpmu.gmcp.replayed("Room.Info"));
  wpmu.gmcp.on("Room.Info", (d) => { api.send("room " + JSON.stringify(wpmu.gmcp.get("Room.Info")) + " replayed=" + wpmu.gmcp.replayed("Room.Info")); });
}`
	e, r := newEngine(t)
	link := &fakeLink{}
	run := attachWorld(t, e, "cobramush")
	run.SetLink(link)
	_ = e.Do(func() {
		run.Session(attKeyT, proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected})
	})
	// the game sent Room.Info before this client attached: the relay replays it
	_ = e.Do(func() {
		run.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":7,"name":"Old"}`)}, false)
	})
	installAttachedStd(t, e, r, attTab, "dev/me/room", "js", src)
	eventually(t, r, "the start", func() bool { return strings.Contains(link.all(), "ready") })
	if got := link.all(); !strings.Contains(got, `ready {"name":"Old","num":7`) || !strings.Contains(got, "replayed=true") {
		t.Fatalf("the replayed state at the start: %s", got)
	}
	// the package is reported running whatever name the world is asked by (the remote-control
	// `packages` tool and the Package Manager pass the tab, the key or the saved name), and its
	// trust is the standard's path, not the older library's "user"
	var running, byTab []string
	var recs []mpkg.Record
	_ = e.Do(func() {
		running, byTab = e.pkgManager().Running(attKeyT), e.pkgManager().Running(attTab)
		recs = e.pkgManager().List(attTab)
	})
	if len(running) != 1 || len(byTab) != 1 {
		t.Fatalf("running under the key: %v, under the tab: %v", running, byTab)
	}
	if len(recs) != 1 || recs[0].Info[mpkg.InfoTrustPath] == "" {
		t.Fatalf("records %+v", recs)
	}
	_ = e.Do(func() {
		run.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":8,"name":"New"}`)}, true)
	})
	eventually(t, r, "the live message", func() bool { return strings.Contains(link.all(), `room {"name":"New","num":8} replayed=false`) })
}

// A package started after the relay's replay sees the replayed state in wpmu.gmcp (as a reload of a
// direct world's package does).
func TestAttachedReplayFeedsStore(t *testing.T) {
	const src = `export function start(api) { api.send("start " + JSON.stringify(wpmu.gmcp.get("Room.Info")) + " replayed=" + wpmu.gmcp.replayed("Room.Info")); }`
	e, r := newEngine(t)
	link := &fakeLink{}
	run := attachWorld(t, e, "cobramush")
	run.SetLink(link)
	_ = e.Do(func() {
		run.Session(attKeyT, proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected})
	})
	_ = e.Do(func() {
		run.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":7}`)}, false)
	})
	installAttachedStd(t, e, r, attTab, "dev/me/room", "js", src)
	eventually(t, r, "the start", func() bool { return link.all() != "" })
	t.Logf("sent: %s", link.all())
	if !strings.Contains(link.all(), `"num":7`) {
		t.Fatalf("the replayed Room.Info is not in the store: %s", link.all())
	}
	if !strings.Contains(link.all(), "replayed=true") {
		t.Fatalf("%s", link.all())
	}
}

// extraPerms are more engine permissions for a stand-in package's manifest.
func extraPerms(perms []string) string {
	var sb strings.Builder
	for _, p := range perms {
		sb.WriteString(`,{"name":"waypointmu-engine/` + p + `","reason":"the test"}`)
	}
	return sb.String()
}
