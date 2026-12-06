// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// gnxTx records what the GNext client sends to the session.
type gnxTx struct{ sent []string }

func (t *gnxTx) SendGMCP(_ string, p []byte) error {
	t.sent = append(t.sent, string(p))
	return nil
}

// A package calls gnext:data, gnext:on for a data package, gnext:send and gnext:timer (40 ms is
// refused, 60 ms is accepted) from its start(gnext), against a real GNext client on world "w".
func TestGNextScript(t *testing.T) {
	clk := core.NewFakeClock(time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	tx := &gnxTx{}
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: tx})
	gc := gnext.New(gm, gnext.Options{Clock: clk})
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

	r, h := newRT(t, Options{GNext: &GNextBinding{
		Client: gc,
		Declared: func(owner string) ([]string, bool) {
			return []string{"Char.Vitals"}, owner == "gn"
		},
	}})
	src := `function start(gnext)
  gnext:log("info", "boot " .. tostring(gnext:data("Char.Vitals") == nil))
  gnext:on("data", "Char.Vitals", function(doc) gnext:log("info", "data " .. tostring(doc.hp)) end)
  gnext:subscribe("Char.Vitals")
  local ok, err = pcall(function() gnext:subscribe("Other.Pkg") end)
  gnext:log("info", "undeclared " .. tostring(ok) .. " " .. tostring(err))
  local id = gnext:send("item.get", {item = "7"}, function(reply) gnext:log("info", "reply " .. tostring(reply.ok)) end)
  gnext:log("info", "sent " .. type(id))
  ok, err = pcall(function() gnext:timer(40, function() end) end)
  gnext:log("info", "t40 " .. tostring(ok) .. " " .. tostring(err))
  gnext:timer(60, function() gnext:log("info", "t60") end)
end`
	if err := r.LoadString("gn", src); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := r.StartPackage("gn", "w"); err != nil {
		t.Fatalf("start: %v; logs\n%s", err, h.logText())
	}
	logs := h.logText()
	for _, want := range []string{"boot true", "not_subscribable", "t40 false", "below the 50 ms minimum", "sent number"} {
		if !strings.Contains(logs, want) {
			t.Fatalf("missing %q in logs:\n%s", want, logs)
		}
	}
	if strings.Contains(logs, "undeclared true") {
		t.Fatalf("an undeclared package was subscribed:\n%s", logs)
	}

	// The subscription is confirmed, then the data arrives.
	feed(`GNext.Subscribed {"subs":[{"pkg":"Char.Vitals","source":"client","ok":true}]}`)
	feed(`Char.Vitals {"f":{"hp":40}}`)
	if !strings.Contains(h.logText(), "data 40") {
		t.Fatalf("data listener did not run:\n%s", h.logText())
	}

	// The command reply is matched by id.
	var id string
	for _, s := range tx.sent {
		if rest, ok := strings.CutPrefix(s, "GNext.Cmd "); ok {
			var c struct {
				ID uint32 `json:"id"`
			}
			if json.Unmarshal([]byte(rest), &c) == nil && c.ID != 0 {
				id = strconv.FormatUint(uint64(c.ID), 10)
			}
		}
	}
	if id == "" {
		t.Fatalf("no GNext.Cmd sent: %v", tx.sent)
	}
	feed(`GNext.Cmd.Reply {"id":` + id + `,"ok":true}`)
	if !strings.Contains(h.logText(), "reply true") {
		t.Fatalf("reply did not reach the callback:\n%s", h.logText())
	}

	// The 60 ms timer fires after 60 ms, not before.
	h.advance(50 * time.Millisecond)
	if strings.Contains(h.logText(), "t60") {
		t.Fatal("60 ms timer fired early")
	}
	h.advance(10 * time.Millisecond)
	if !strings.Contains(h.logText(), "t60") {
		t.Fatalf("60 ms timer did not fire:\n%s", h.logText())
	}
}
