// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/cmcp"
	"github.com/itsnotyoutoday/waypointmu/display"
	"github.com/itsnotyoutoday/waypointmu/gmcp"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

// The cmcp-0.2 extension (waypointmu-libs/cmcp-0.2, ruling R6: the CMCP 0.2 presentation over the
// engine's CMCP core) is pinned in testdata/libs/cmcp-0.2 as built.

func readTestdata(t *testing.T, p ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"testdata"}, p...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type gmcpSent struct{ pkg, data string }

type sentLog struct{ got []gmcpSent }

func (s *sentLog) SendGMCP(_ string, payload []byte) error {
	name, data := gmcp.Split(payload)
	s.got = append(s.got, gmcpSent{name, string(data)})
	return nil
}

func (s *sentLog) take(t *testing.T, pkg string) map[string]any {
	t.Helper()
	for i, m := range s.got {
		if m.pkg == pkg {
			s.got = append(s.got[:i:i], s.got[i+1:]...)
			var v map[string]any
			if err := json.Unmarshal([]byte(m.data), &v); err != nil {
				t.Fatalf("%s: %v", pkg, err)
			}
			return v
		}
	}
	t.Fatalf("%s was not sent (sent %v)", pkg, s.got)
	return nil
}

func hexSHA(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

const cmcpDemoDefs = `{"format":1,"id":"demo","version":"1.0.0",
 "scopes":{"ship":{"owner":{"id":"ship","epoch":true}}},
 "packages":{"Ship.Nav":{"scope":"ship"}},
 "context_types":{"console":{"scope":"ship","layout":"demo/helm","presentation":["screen"]}},
 "layouts":[{"id":"demo"}]}`

const cmcpDemoPack = `{"format":1,"id":"demo","version":"1.0.0","needs":{"proto":2},"screens":{"helm":{"title":"HELM","root":
 {"widget":"label","layout":{"dir":"col"},"children":[
  {"id":"hdg","widget":"label","bind":{"text":"'HDG ' + fmt(@Ship.Nav:heading, 0)"}},
  {"id":"turn","widget":"button","props":{"text":"COME ABOUT"},
   "on":{"click":[{"set":"ui.want","to":"=clamp(@Ship.Nav:heading + 180, 0, 359)"},
                  {"cmd":"helm.turn","args":{"heading":"=$ui.want"}}]}}]}}}}`

// chunks sends a document inline as base64 parts (CMCP-0.2.md 10.2).
func chunks(g *gmcp.State, session, pkg, sha string, doc []byte, parts int) {
	b64 := base64.StdEncoding.EncodeToString(doc)
	step := (len(b64) + parts - 1) / parts
	step += (4 - step%4) % 4
	n := (len(b64) + step - 1) / step
	for i := range n {
		end := min((i+1)*step, len(b64))
		msg, _ := json.Marshal(map[string]any{"id": "demo", "version": "1.0.0", "sha256": sha, "part": i + 1, "parts": n, "data": b64[i*step : end]})
		_, _ = g.Feed(session, append([]byte(pkg+" "), msg...))
	}
}

// TestCMCP02Session plays a whole 0.2 session: the engine's CMCP core (package cmcp, attached to the
// GMCP layer) speaks the protocol (gate, handshake, inline definition and pack, scope, context, live
// data, resync), and the extension loaded from its library dir presents it: the pack screen in the
// window manager, live data into a native binding, a click running the pack's actions, the command
// through wpmu.cmcp.cmd with its echo, and the reply.
func TestCMCP02Session(t *testing.T) {
	sent := &sentLog{}
	gs := gmcp.New(gmcp.Options{Sender: sent})
	hub := cmcp.NewHub()
	u := newUIRigWith(t, func(o *Options) {
		o.GMCP = gs
		o.CMCP = hub
		o.Display = func(string) display.Caps { return display.Caps{Frontend: display.GUI} }
	})
	const sess = "s-fs"
	core := cmcp.New(cmcp.Options{World: sess, Host: "game.example", Config: cmcp.FrontConfig(cmcp.FrontGUI, "WaypointMU", "1.0.0", ""),
		Loop: u.loop, Trees: u.trees})
	detach := cmcp.Attach(gs, sess, core)
	defer detach()
	hub.Set(sess, core)
	var debug []string
	core.Listen(func(e cmcp.Event) {
		if e.Kind == cmcp.Debug {
			debug = append(debug, e.Text)
		}
	})
	if err := gs.Enable(sess); err != nil {
		t.Fatal(err)
	}
	core.Option(true)
	sent.got = nil
	feed := func(pkg string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if _, err := gs.Feed(sess, append([]byte(pkg+" "), b...)); err != nil {
			t.Fatal(err)
		}
		u.loop.RunUntilIdle()
	}
	u.rs.o.WM("fs")
	var lerr error
	done := false
	u.rs.World("fs").LoadExtension("cmcp-0.2", func(_ *Realm, err error) { lerr, done = err, true })
	u.loop.RunUntilIdle()
	if !done || lerr != nil {
		t.Fatalf("load: %v %v (logs %v)", done, lerr, u.logs)
	}
	if !strings.Contains(strings.Join(gs.Supports(sess), ","), "Cobra 2") {
		t.Fatalf("gate not held: %v", gs.Supports(sess))
	}

	defs := []byte(cmcpDemoDefs)
	dsha := hexSHA(defs)
	feed("Cobra.Server", map[string]any{"proto": []int{2}, "server": "test", "def": map[string]any{"id": "demo", "version": "1.0.0", "sha256": dsha, "size": len(defs)}})
	if h := sent.take(t, "Cobra.Hello"); h["proto"] != 2.0 || h["client"].(map[string]any)["kind"] != "gui" {
		t.Fatalf("hello %v", h)
	}
	pack := []byte(cmcpDemoPack)
	psha := hexSHA(pack)
	feed("Cobra.Welcome", map[string]any{"proto": 2, "session": "s1",
		"commands": []any{map[string]any{"name": "helm.turn", "consoles": []string{"helm"}, "mutating": true, "text": "helm {heading}",
			"args": map[string]any{"heading": map[string]any{"type": "int", "min": 0, "max": 359, "required": true}}}},
		"packs": []any{map[string]any{"id": "demo", "kind": "layout", "version": "1.0.0", "sha256": psha, "size": len(pack), "inline": true}}})
	if g := sent.take(t, "Cobra.Defs.Get"); g["sha256"] != dsha { // asked once the session is up
		t.Fatalf("defs get %v", g)
	}
	chunks(gs, sess, "Cobra.Defs.Data", dsha, defs, 3)
	u.loop.RunUntilIdle()
	sent.take(t, "Cobra.Defs.Have")

	feed("Cobra.Scope", map[string]any{"rev": 1, "scope": "ship", "owner": map[string]any{"id": "ss-a", "epoch": 1}})
	feed("Cobra.Context", map[string]any{"rev": 2, "op": "push", "context": map[string]any{
		"key": "console:helm", "ctx": 1, "type": "console", "id": "helm", "commands": []string{"helm.turn"}, "subscribe": []any{map[string]any{"pkg": "Ship.Nav"}}}})
	if g := sent.take(t, "Cobra.Pack.Get"); g["sha256"] != psha {
		t.Fatalf("pack get %v", g)
	}
	if n, _ := u.findNode("fs", "c1.fallback"); n == nil {
		t.Fatalf("the built-in screen shows while the pack loads (logs %v)", u.logs)
	}
	chunks(gs, sess, "Cobra.Pack.Data", psha, pack, 2)
	u.loop.RunUntilIdle()

	feed("Ship.Nav", map[string]any{"seq": 1, "owner": "ss-a", "epoch": 1, "full": true, "d": map[string]any{"heading": 42}})
	hdg, tree := u.findNode("fs", "c2.hdg")
	if hdg == nil || hdg.Props["text"] != "HDG 42" {
		var ids []string
		for _, tr := range u.trees.Snapshot("s-fs").Trees {
			var walk func(n *ui.Node)
			walk = func(n *ui.Node) {
				ids = append(ids, string(n.ID))
				for _, c := range n.Children {
					walk(c)
				}
			}
			walk(tr.Root)
		}
		t.Fatalf("bound label: %+v (logs %v) nodes %v debug %v", hdg, u.logs, ids, debug)
	}
	feed("Ship.Nav", map[string]any{"seq": 2, "owner": "ss-a", "epoch": 1, "d": map[string]any{"heading": 45}})
	if hdg, _ = u.findNode("fs", "c2.hdg"); hdg.Props["text"] != "HDG 45" {
		t.Fatalf("delta: %v", hdg.Props)
	}
	if m := u.wms["fs"]; m.Current() != "cmcp" {
		t.Fatalf("screen %s", m.Current())
	}

	if err := u.trees.Emit(tree, "c2.turn", "click", nil); err != nil {
		t.Fatal(err)
	}
	u.loop.RunUntilIdle()
	c := sent.take(t, "Cobra.Cmd")
	if c["cmd"] != "helm.turn" || c["args"].(map[string]any)["heading"] != 225.0 || c["epoch"] != 1.0 {
		t.Fatalf("cmd %v", c)
	}
	if e, ok := u.bus.find("cmcp.echo"); !ok || e.args[0] != "helm 225" {
		t.Fatalf("echo %v", e)
	}
	feed("Cobra.Reply", map[string]any{"id": c["id"], "ok": true})

	// A gap in the stream asks for a resync.
	feed("Ship.Nav", map[string]any{"seq": 5, "owner": "ss-a", "epoch": 1, "d": map[string]any{"heading": 1}})
	if r := sent.take(t, "Cobra.Resync"); r["pkg"] != "Ship.Nav" || r["have"] != 2.0 {
		t.Fatalf("resync %v", r)
	}
	// The context pops: the CMCP screen goes away.
	feed("Cobra.Context", map[string]any{"rev": 3, "op": "pop", "key": "console:helm", "ctx": 1})
	if n, _ := u.findNode("fs", "c2.hdg"); n != nil {
		t.Fatal("popped context still shown")
	}
}
