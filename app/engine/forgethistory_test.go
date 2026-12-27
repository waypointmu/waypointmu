// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// histSrc is a stand-in for the chat window: it keeps every game line in its store, reports what
// the store holds when the world connects, and drops it on "forget".
const histSrc = `export function start(api) {
  api.send("started");
  wpmu.gmcp.on("Room.Info", () => { wpmu.store.set("hist", wpmu.gmcp.get("Room.Info").name); });
  const report = () => wpmu.store.get("hist").then((v) => api.send("hist=" + (v === undefined || v === null ? "none" : v))).catch((e) => api.send("err " + e));
  report();
  api.on("connect", () => { api.send("connected"); report(); });
  api.on("forget", () => { wpmu.store.delete("hist").then(() => api.send("forgotten")); });
}`

// A package that keeps history in its store: a reconnect (the relay session ended, a new one
// began) finds it, closing the tab (ForgetWorldHistory) empties it, and the world opened again
// starts empty.
func TestForgetWorldHistoryEmptiesPackageStore(t *testing.T) {
	e, r := newEngine(t)
	link := &fakeLink{}
	run := attachWorld(t, e, "cobramush")
	run.SetLink(link)
	_ = e.Do(func() {
		run.Session(attKeyT, proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected})
	})
	installAttachedStd(t, e, r, attTab, "dev/me/chatlike", "js", histSrc, "store")
	clear := func() {
		link.mu.Lock()
		link.sent = nil
		link.mu.Unlock()
	}
	cur := "s1"
	reopen := func(next string) { // the session ends and a new one begins (a /dc and a reconnect)
		_ = e.Do(func() {
			run.Session(attKeyT, proto.SessionInfo{ID: cur, Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateEnded})
			run.Session(attKeyT, proto.SessionInfo{ID: next, Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected})
		})
		cur = next
	}
	eventually(t, r, "the package runs", func() bool { return strings.Contains(link.all(), "started") })
	_ = e.Do(func() {
		run.Data(attKeyT, proto.GmcpMsg{T: "gmcp", Package: "Room.Info", Data: []byte(`{"num":1,"name":"Jello"}`)}, true)
	})
	// /dc then reconnect: the history is kept
	time.Sleep(200 * time.Millisecond) // the store write lands
	clear()
	reopen("s2")
	eventually(t, r, "kept over a reconnect", func() bool { return strings.Contains(link.all(), "hist=Jello") })
	// closing the tab: forgotten, and a world opened again has none
	e.ForgetWorldHistory(attTab)
	eventually(t, r, "forgotten", func() bool { return strings.Contains(link.all(), "forgotten") })
	clear()
	reopen("s3")
	eventually(t, r, "empty after close", func() bool { return strings.Contains(link.all(), "hist=none") })
	if strings.Contains(link.all(), "Jello") {
		t.Fatalf("old history came back: %s", link.all())
	}
}
