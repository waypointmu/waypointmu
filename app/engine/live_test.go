// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestLiveGame plays a real game: WPMU_LIVE=host:port[:character:password], e.g.
// WPMU_LIVE=127.0.0.1:4101:alice:test for the Evennia test game. With TFLIBDIR (or tf-lib in
// ~/.wpmu/libs through Home) TF's default login hook logs in.
func TestLiveGame(t *testing.T) {
	spec := os.Getenv("WPMU_LIVE")
	if spec == "" {
		t.Skip("WPMU_LIVE not set")
	}
	f := strings.Split(spec, ":")
	if len(f) < 2 {
		t.Fatalf("WPMU_LIVE=%q: want host:port[:character:password]", spec)
	}
	port, _ := strconv.Atoi(f[1])
	w := WorldSpec{Name: "live", Host: f[0], Port: port, DevHTTP: true}
	if len(f) >= 4 {
		w.Character, w.Password = f[2], f[3]
	}
	e, r := newEngine(t)
	if _, err := e.Connect(w); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "connected", func() bool { return r.has("live|system|% Connected to live.") })
	time.Sleep(2 * time.Second) // the banner and, with a character, the login
	e.Head().SendLine("live", `/def -t"*" live_any = /set live_seen=1`)
	e.Head().SendLine("live", `/lua wpmu.trigger{match = "*", fn = function() wpmu.tf("/set lua_seen=1") end}`)
	e.Head().SendLine("live", "look")
	eventually(t, r, "TF and Lua triggers on game output", func() bool { return e.Var("live_seen") == "1" && e.Var("lua_seen") == "1" })
	e.Head().SendLine("live", `/js wpmu.log.info("js in " + "live")`)
	eventually(t, r, "js", func() bool { return r.has("js in live") })
	t.Logf("transcript:\n%s", r.dump())
	t.Logf("model: %d snapshots, %d updates, %d layouts", len(r.named("model.snapshot")), len(r.named("model.update")), len(r.named("model.layout")))
	if err := e.Disconnect("live"); err != nil {
		t.Fatal(err)
	}
}
