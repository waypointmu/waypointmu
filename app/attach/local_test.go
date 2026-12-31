// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/ui"

	"github.com/waypointmu/waypointmu/app/engine"
)

// mudletLua is the mudlet-lua library waypointmu's own tests use (the module cache); the test is
// skipped without one.
func mudletLua(t *testing.T) string {
	t.Helper()
	if d := os.Getenv("WPMU_MUDLET_LUA"); d != "" {
		return d
	}
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/waypointmu/waypointmu").Output()
	if err == nil {
		d := filepath.Join(strings.TrimSpace(string(out)), "lang", "lua", "mudlet", "testdata", "mudlet-lua")
		if _, err := os.Stat(filepath.Join(d, "lua", "LuaGlobal.lua")); err == nil {
			return d
		}
	}
	t.Skip("no mudlet-lua library (set WPMU_MUDLET_LUA)")
	return ""
}

// gmcp sends a GMCP message of a session to the displays attached to it.
func (e *fakeEngine) gmcp(id, pkg, data string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.sessions[id]
	s.oob++
	m := proto.GmcpMsg{V: 1, T: proto.TGmcp, Session: id, Seq: uint64(len(s.entries)) + s.oob, Ts: time.Now().UnixMilli(),
		Package: pkg, Data: json.RawMessage(data)}
	for _, p := range s.attached {
		p.Send(m)
	}
}

func (e *fakeEngine) sentLines() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.sent)
}

func (e *fakeEngine) sentGMCP() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.gmcpSent)
}

// localRig is a relay with session "live" (game:4000), a local engine in Mudlet mode, and an
// attach service whose worlds' scripts run in that engine.
func localRig(t *testing.T) (*rig, *engine.Engine, *Service, *window, string) {
	t.Helper()
	t.Setenv("WPMU_MUDLET_LUA", mudletLua(t))
	r := newRig(t)
	r.e.addSession("live")
	r.e.srv.Sessions = func() []string { return []string{"live"} } // feature scripts (head.scripts)
	r.e.line("live", "You see a klingon.", proto.KindGame)         // before the attach: replayed

	e, err := engine.New(engine.Options{Emit: gui.EmitFunc(func(string, any) {}), Version: "test", Home: t.TempDir(),
		DataDir: t.TempDir(), NoRC: true})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	e.Exec("", "/set lua_mode=mudlet")

	cfg := &memConfig{}
	w := &window{}
	s := New(Options{Config: cfg, Secrets: newMemory(), Emit: w.emit, AwayQuiet: 100 * time.Millisecond,
		AwayMax: 2 * time.Second, Scripts: e})
	t.Cleanup(s.Close)
	e.SetAttachedShow(s.Show)
	_, err = s.Pair(r.host, r.port, "Nexus", r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	id := Join(cfg.Squatters()[0].ID, "live")
	eventually(t, "attached", func() bool { _, ok := w.session(id); return ok })
	eventually(t, "the world's scripts run here", func() bool { _, ok := e.AttachedWorld(id); return ok })
	return r, e, s, w, id
}

const geyserScript = `/lua local box = Geyser.Container:new({name = "box", x = 0, y = 0, width = "100%", height = "100%"}) ` +
	`hp = Geyser.Gauge:new({name = "hp", x = "60%", y = 0, width = "40%", height = 16}, box) hp:setValue(100, 100) ` +
	`registerAnonymousEventHandler("gmcp.Char.Vitals", function() hp:setValue(tonumber(gmcp.Char.Vitals.hp), 100) end) ` +
	`tempRegexTrigger("^You see an? ([a-z]+)[.]$", function() send("kill " .. matches[2]) end) ` +
	`tempRegexTrigger("^You feel weak[.]$", function() sendGMCP("Char.Rest", "{}") end) ` +
	`tempTrigger("password", function() deleteLine() end) ` +
	`tempAlias("^k ([a-z]+)$", function() send("kill " .. matches[2]) end)`

// hpFront is the Geyser gauge's front node in the engine's model, and whether its tab's layout
// shows the tree it is in.
func hpFront(e *engine.Engine, tab string) (*ui.Node, bool) {
	snap, layouts := e.Model()
	var front *ui.Node
	tree := ""
	for _, ts := range snap.Trees {
		walkNodes(ts.Root, func(n *ui.Node) {
			if strings.HasSuffix(string(n.ID), ":hp_front") {
				front, tree = n, ts.ID
			}
		})
	}
	for _, l := range layouts {
		if l.Session == tab {
			for _, t := range l.Trees {
				if t == tree {
					return front, true
				}
			}
		}
	}
	return front, false
}

// gaugeW is the gauge front's width in px (0 when there is none).
func gaugeW(e *engine.Engine, tab string) int {
	f, _ := hpFront(e, tab)
	if f == nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSuffix(string(f.Layout.W), "px"))
	return n
}

func walkNodes(n *ui.Node, f func(*ui.Node)) {
	if n == nil {
		return
	}
	f(n)
	for _, c := range n.Children {
		walkNodes(c, f)
	}
}

// An attached world's scripts run on this computer (waypointmu 25 5.3): /lua typed in its tab
// runs here in Mudlet mode; a Geyser gauge draws in the tab and follows the relay's GMCP; a
// trigger's send reaches the relay, shown once (Mudlet's echo, not the relay's too); a replayed
// line sends nothing; a gag hides a line here only; an alias runs on what is typed.
func TestAttachedWorldRunsLocally(t *testing.T) {
	r, e, s, w, id := localRig(t)
	key, _ := e.AttachedWorld(id)
	if key != mpkg.RelayWorld("game", 4000, "Nexus") {
		t.Fatalf("world key %q", key)
	}
	if pk, ok := s.PackageWorld(id); !ok || pk != key {
		t.Fatalf("package world %q, scripts' world %q", pk, key)
	}
	if !e.AttachedTyped(id, geyserScript) {
		t.Fatal("typed line not run here")
	}

	// the gauge is a window of the attached tab
	eventually(t, "gauge in the tab", func() bool { _, ok := hpFront(e, id); return ok })
	full := gaugeW(e, id) // hp 100
	if !e.LocalWM(id) {
		t.Fatal("the tab's panels are not the local engine's")
	}

	// a live line fires the trigger; its send reaches the relay
	r.e.line("live", "You see a romulan.", proto.KindGame)
	eventually(t, "trigger's send", func() bool { return slices.Contains(r.e.sentLines(), "kill romulan") })
	if slices.Contains(r.e.sentLines(), "kill klingon") {
		t.Fatal("a replayed line sent")
	}
	// Mudlet echoed the send into the line; the relay's echo of it is not shown again
	// kecho is off: Mudlet does not echo the send, and the relay's echo of it is not shown either
	r.e.line("live", "marker zero", proto.KindGame)
	eventually(t, "marker zero", func() bool { return strings.Contains(w.text(id), "marker zero") })
	// with kecho on Mudlet echoes a send into the line; the relay's echo of it is not shown again
	e.Exec("", "/set kecho=on")
	r.e.line("live", "You see a vulcan.", proto.KindGame)
	eventually(t, "echoed line", func() bool { return strings.Contains(w.text(id), "You see a vulcan.kill vulcan") })
	r.e.line("live", "Your password is swordfish", proto.KindGame)
	r.e.line("live", "marker one", proto.KindGame)
	eventually(t, "marker", func() bool { return strings.Contains(w.text(id), "marker one") })
	txt := w.text(id)
	if strings.Contains(txt, "kill romulan") || strings.Count(txt, "kill vulcan") != 1 {
		t.Fatalf("a send shows with kecho off, or twice:\n%s", txt)
	}
	if strings.Contains(txt, "swordfish") || !strings.Contains(txt, "You see a klingon.") {
		t.Fatalf("gag or replay:\n%s", txt)
	}

	// GMCP moves the gauge; a trigger's sendGMCP reaches the relay
	r.e.gmcp("live", "Char.Vitals", `{"hp":"50"}`)
	eventually(t, "gauge at 50", func() bool { return gaugeW(e, id) == full/2 })
	r.e.line("live", "You feel weak.", proto.KindGame)
	eventually(t, "sendGMCP", func() bool { return slices.Contains(r.e.sentGMCP(), "Char.Rest {}") })

	// an alias on what is typed: its send is the user's
	if !e.AttachedTyped(id, "k orc") {
		t.Fatal("typed line not run here")
	}
	eventually(t, "alias send", func() bool { return slices.Contains(r.e.sentLines(), "kill orc") })
	// plain text goes to the relay as typed
	e.AttachedTyped(id, "say hello")
	eventually(t, "typed text", func() bool { return slices.Contains(r.e.sentLines(), "say hello") })
	// TF runs here too: a /def trigger on the relay's lines
	e.AttachedTyped(id, `/def -t"*tribble*" tribble = /send feed tribble`)
	r.e.line("live", "A tribble purrs.", proto.KindGame)
	eventually(t, "TF trigger's send", func() bool { return slices.Contains(r.e.sentLines(), "feed tribble") })
}

// Another display is the session's primary: automatic sends of this display's scripts are dropped
// with one notice; what is typed still goes; display-only work still runs.
func TestAttachedWorldNonPrimary(t *testing.T) {
	r, e, _, w, id := localRig(t)
	e.AttachedTyped(id, geyserScript)
	eventually(t, "gauge in the tab", func() bool { _, ok := hpFront(e, id); return ok })
	full := gaugeW(e, id)
	if err := r.e.loop.Do(t.Context(), func() {
		r.e.srv.Primary = func(string) head.ID { return "phone" }
	}); err != nil {
		t.Fatal(err)
	}
	r.e.srv.ScriptsChanged()
	time.Sleep(300 * time.Millisecond) // head.scripts reaches the display
	r.e.line("live", "You see an orc.", proto.KindGame)
	r.e.line("live", "You see an elf.", proto.KindGame)
	r.e.line("live", "You feel weak.", proto.KindGame)
	r.e.gmcp("live", "Char.Vitals", `{"hp":"25"}`)
	eventually(t, "gauge at 25", func() bool { return gaugeW(e, id) == full/4 })
	r.e.line("live", "marker two", proto.KindGame)
	eventually(t, "marker", func() bool { return strings.Contains(w.text(id), "marker two") })
	for _, l := range r.e.sentLines() {
		if strings.HasPrefix(l, "kill ") {
			t.Fatalf("an automatic send went out: %v", r.e.sentLines())
		}
	}
	if len(r.e.sentGMCP()) != 0 {
		t.Fatalf("an automatic GMCP went out: %v", r.e.sentGMCP())
	}
	if n := strings.Count(w.text(id), "automatic sends of this world's scripts"); n != 1 {
		t.Fatalf("%d notices:\n%s", n, w.text(id))
	}
	e.AttachedTyped(id, "k orc")
	eventually(t, "typed alias", func() bool { return slices.Contains(r.e.sentLines(), "kill orc") })
}

// /recall in an attached world has the lines that arrived while attached, with their times, as a
// direct connection's does.
func TestRecallInAnAttachedWorld(t *testing.T) {
	r, e, _, w, id := localRig(t)
	e.AttachedTyped(id, `/def -ag -t"*secret*" hide_secret`)
	r.e.line("live", "A tribble purrs.", proto.KindGame)
	r.e.line("live", "a secret", proto.KindGame)
	r.e.line("live", "marker", proto.KindGame)
	eventually(t, "lines shown", func() bool { return strings.Contains(w.text(id), "marker") })
	e.AttachedTyped(id, "/recall -qt 40")
	timed := regexp.MustCompile(`\[\d\d:\d\d\] A tribble purrs\.`)
	eventually(t, "recalled with its time", func() bool { return timed.MatchString(w.text(id)) })
	if txt := w.text(id); regexp.MustCompile(`\[\d\d:\d\d\] a secret`).MatchString(txt) {
		t.Fatalf("a gagged line was recalled:\n%s", txt)
	}
}
