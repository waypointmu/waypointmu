// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"github.com/waypointmu/waypointmu/gplus/window"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
)

// scriptedPackage is a package whose widget shows only what its script publishes.
func scriptedPackage(t *testing.T) (archive []byte, manifest string) {
	t.Helper()
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for n, s := range map[string]string{
		"mudpackage.json": `{"format":1,"id":"mu/game/hud","kind":"world","version":"1.0.0","title":"HUD","scope":"world",
		  "targets":[{"platform":"gnext","versions":"1","features":["gnext-api-1","GNext.Layout"],"sandbox":"enforced"}],
		  "entries":[{"lang":"lua","file":"main.lua","priority":1}],"profiles":{"gmcp-plus":{"file":"gmcp.xml"}}}`,
		"gmcp.xml": `<gmcp format="1"><subscribe pkg="Char.Vitals"/><widgets file="widgets.xml"/></gmcp>`,
		"widgets.xml": `<widgets format="1"><widget id="list" name="List" places="room" default="true">
		  <table id="t" rows="{@View:rows}"><column key="name" title="Name"/></table></widget></widgets>`,
		"main.lua": `local M = {}
function M.start(gnext)
  gnext:on("data", "Char.Vitals", function(doc)
    gnext:publish("View", { rows = { { name = "hp " .. doc.hp } } })
  end)
end
return M`,
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	b, err := gmcpkg.Pack(dir, key, nil, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	p, err := gmcpkg.Open(b)
	if err != nil {
		t.Fatal(err)
	}
	return b, p.SHA
}

// After a reconnect the script is still the one started on the first connection: it has to hear
// the game's data again, or every widget that reads what it publishes stays empty.
func TestGplusScriptFeedsWidgetsAfterReconnect(t *testing.T) {
	archive, sha := scriptedPackage(t)
	g := newGplusGame(t, archive, sha)
	e, r := newEngine(t)
	rows := func() string {
		v, err := e.GplusState("hud")
		if err != nil || v.Model == nil || len(v.Model.Widgets) != 1 || v.Model.Widgets[0].Content == nil {
			return ""
		}
		return window.Plain(strings.TrimSpace(stringOf(v.Model.Widgets[0].Content.Props["rows"])))
	}
	for i, hp := range []int{40, 55} {
		if i > 0 {
			e.Exec("", "/dc hud")
			eventually(t, r, "closed", func() bool { v, _ := e.GplusState("hud"); return v.Model == nil })
			go g.serve()
		}
		asked := len(g.supports())
		told := len(g.messages("GNext.Package.State"))
		if _, err := e.Connect(WorldSpec{Name: "hud", Host: "127.0.0.1", Port: g.port()}); err != nil {
			t.Fatal(err)
		}
		eventually(t, r, "the package", func() bool {
			for _, q := range e.PendingPackageConsents() {
				_ = e.AnswerPackageConsent(q.ID, true)
			}
			return len(g.messages("GNext.Package.State")) > told
		})
		g.send("Player.Place", map[string]any{"places": []any{map[string]any{"kind": "room", "id": "bar"}}})
		eventually(t, r, "subscribe", func() bool {
			// asked for again on each connection, with Core.Supports (ADR 0009)
			return strings.Contains(strings.Join(g.supports()[asked:], " "), `"Char.Vitals 1"`)
		})
		if i == 0 {
			e.Exec("hud", "/widget view widgets")
		}
		g.send("Char.Vitals", map[string]any{"hp": hp})
		want := `[{"name":"hp ` + stringOf(hp) + `"}]`
		eventually(t, r, "the script's rows "+want, func() bool { return rows() == want })
	}
}

func stringOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// The game closes the connection and comes back, and loses the client's first greeting (it takes
// connections before it can read them): the client greets again, and the game's packages are
// offered and reported as on the first connection.
func TestGplusGreetsAgainWhenTheGameComesBackDeaf(t *testing.T) {
	archive, sha := scriptedPackage(t)
	g := newGplusGame(t, archive, sha)
	e, r := newEngine(t)
	for i := range 2 {
		told := len(g.messages("GNext.Package.State"))
		if i > 0 {
			g.mu.Lock()
			g.deaf = 1
			_ = g.conn.Close()
			g.mu.Unlock()
			eventually(t, r, "closed", func() bool { v, _ := e.GplusState("hud"); return v.Model == nil })
			go g.serve()
		}
		if _, err := e.Connect(WorldSpec{Name: "hud", Host: "127.0.0.1", Port: g.port()}); err != nil {
			t.Fatal(err)
		}
		eventually(t, r, "the package", func() bool {
			for _, q := range e.PendingPackageConsents() {
				_ = e.AnswerPackageConsent(q.ID, true)
			}
			return len(g.messages("GNext.Package.State")) > told
		})
	}
	if n := len(g.messages("Core.Supports.Set")); n != 3 {
		t.Fatal("greetings:", n)
	}
}
