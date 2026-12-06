//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// gnTx records what the GNext client sends to the session.
type gnTx struct{ sent []string }

func (t *gnTx) SendGMCP(_ string, p []byte) error {
	t.sent = append(t.sent, string(p))
	return nil
}

// A package calls gnext.data, gnext.on for a data package, gnext.send and gnext.timer (40 ms is
// refused, 60 ms is accepted) from its start(gnext), against a real GNext client on session "w".
func TestGNextScript(t *testing.T) {
	g := newRig(t, nil)
	tx := &gnTx{}
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: tx})
	gc := gnext.New(gm, gnext.Options{Clock: g.clk})
	g.rs.o.GNext = gc
	if err := gc.Attach("w"); err != nil {
		t.Fatal(err)
	}
	if err := gm.Enable("w"); err != nil {
		t.Fatal(err)
	}
	feed := func(s string) {
		t.Helper()
		if _, err := gm.Feed("w", []byte(s)); err != nil {
			t.Fatalf("feed %q: %v", s, err)
		}
	}
	feed(`GNext.Core.Welcome {"edition":1,"features":{"GNext.Core":1,"GNext.Cmd":1,"GNext.Subscribe":1},"limits":{"max_body":16384,"max_subs":3}}`)

	src := `export function start(gnext) {
  wpmu.events.raise("boot", typeof gnext.data, gnext.data("Char.Vitals") === null);
  gnext.on("data", "Char.Vitals", (doc) => wpmu.events.raise("data", doc.hp));
  gnext.subscribe("Char.Vitals");
  try { gnext.subscribe("Other.Pkg"); } catch (e) { wpmu.events.raise("undeclared", e.message); }
  const id = gnext.send("item.get", { item: "7" }, (reply) => wpmu.events.raise("reply", reply.ok));
  wpmu.events.raise("sent", typeof id);
  try { gnext.timer(40, () => {}); wpmu.events.raise("t40", "accepted"); }
  catch (e) { wpmu.events.raise("t40", e.message); }
  gnext.timer(60, () => wpmu.events.raise("t60"));
}`
	var loadErr error
	done := false
	g.rs.World("w").Load(pkgOf("gn"), Package{
		Files: map[string]string{"main.js": src}, Entry: "main.js",
		Subscribe: []string{"Char.Vitals"}, SubscribeKnown: true,
	}, func(_ *Realm, err error) { loadErr, done = err, true })
	g.loop.RunUntilIdle()
	if !done || loadErr != nil {
		t.Fatalf("load: done=%v err=%v logs %v", done, loadErr, g.logs)
	}

	if r, ok := g.bus.find("boot"); !ok || r.args[0] != "function" || r.args[1] != true {
		t.Fatalf("boot = %v; logs %v", r, g.logs)
	}
	if r, ok := g.bus.find("undeclared"); !ok || !strings.Contains(r.args[0].(string), "not_subscribable") {
		t.Fatalf("undeclared package was not refused: %v", r)
	}
	if r, ok := g.bus.find("t40"); !ok || !strings.Contains(r.args[0].(string), "below the 50 ms minimum") {
		t.Fatalf("40 ms timer: %v; logs %v", r, g.logs)
	}

	// The subscription is confirmed, then the data arrives.
	feed(`GNext.Subscribed {"subs":[{"pkg":"Char.Vitals","source":"client","ok":true}]}`)
	feed(`Char.Vitals {"f":{"hp":40}}`)
	if r, ok := g.bus.find("data"); !ok || r.args[0] != 40.0 {
		t.Fatalf("data = %v; logs %v", r, g.logs)
	}

	// The command reply is matched by id.
	var id string
	for _, s := range tx.sent {
		if rest, ok := strings.CutPrefix(s, "GNext.Cmd "); ok {
			var c struct {
				ID uint32 `json:"id"`
			}
			if json.Unmarshal([]byte(rest), &c) == nil {
				id = strconv.FormatUint(uint64(c.ID), 10)
			}
		}
	}
	if id == "" {
		t.Fatalf("no GNext.Cmd sent: %v", tx.sent)
	}
	feed(`GNext.Cmd.Reply {"id":` + id + `,"ok":true}`)
	if r, ok := g.bus.find("reply"); !ok || r.args[0] != true {
		t.Fatalf("reply = %v; logs %v", r, g.logs)
	}

	// The 60 ms timer fires after 60 ms, not before.
	g.clk.Advance(50 * time.Millisecond)
	g.loop.RunUntilIdle()
	if _, ok := g.bus.find("t60"); ok {
		t.Fatal("60 ms timer fired early")
	}
	g.clk.Advance(10 * time.Millisecond)
	g.loop.RunUntilIdle()
	if _, ok := g.bus.find("t60"); !ok {
		t.Fatalf("60 ms timer did not fire; logs %v", g.logs)
	}
}
