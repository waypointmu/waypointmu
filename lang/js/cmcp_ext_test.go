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

	"github.com/itsnotyoutoday/waypointmu/display"
	"github.com/itsnotyoutoday/waypointmu/gmcp"
)

// The cmcp-0.2 client extension (waypointmu-libs/cmcp-0.2, ruling R6) is pinned in
// testdata/libs/cmcp-0.2 as built; the cmcp conformance/v2 vectors in testdata/cmcp-v2.

func readTestdata(t *testing.T, p ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"testdata"}, p...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestCMCP02Conformance runs every conformance/v2 vector through the extension's model in QuickJS.
func TestCMCP02Conformance(t *testing.T) {
	g := newRig(t, nil)
	var vec strings.Builder
	vec.WriteString("export const V = {")
	for _, n := range []string{"handshake", "definitions", "scopes", "contexts", "presentation", "levels"} {
		vec.WriteString(n + ": " + readTestdata(t, "cmcp-v2", n+".json") + ",\n")
	}
	vec.WriteString("};\n")
	_, err := g.load("nexus", "conformance", map[string]string{
		"main.js":     readTestdata(t, "cmcp-v2", "harness.js"),
		"cmcp-0.2.js": readTestdata(t, "libs", "cmcp-0.2", "cmcp-0.2.js"),
		"vectors.js":  vec.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	r, ok := g.bus.find("conformance")
	if !ok {
		t.Fatalf("no result; logs %v", g.logs)
	}
	checks, fails := r.args[0].(float64), r.args[1].(float64)
	t.Logf("cmcp conformance/v2: %v checks, %v failed", checks, fails)
	if checks < 122 || fails != 0 { // 122: every model check of validate_v2.py (the rest are schema checks)
		t.Fatalf("%v of %v checks failed:\n%v", fails, checks, r.args[2])
	}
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

const cmcpDemoPack = `{"format":1,"id":"demo","version":"1.0.0","screens":{"helm":{"title":"HELM","root":
 {"widget":"label","layout":{"dir":"column"},"children":[
  {"id":"hdg","widget":"label","bind":{"text":"'HDG ' + fmt(@Ship.Nav:heading, 0)"}},
  {"id":"turn","widget":"button","props":{"text":"COME ABOUT"},
   "on":{"click":[{"set":"ui.want","to":"=clamp(@Ship.Nav:heading + 180, 0, 359)"},
                  {"cmd":"helm","args":{"heading":"=$ui.want"}}]}}]}}}}`

// chunks sends a document inline as base64 parts (CMCP-0.2.md 10.2).
func chunks(g *gmcp.State, session, pkg, sha string, doc []byte, parts int) {
	b64 := base64.StdEncoding.EncodeToString(doc)
	step := (len(b64) + parts - 1) / parts
	step += (4 - step%4) % 4
	n := (len(b64) + step - 1) / step
	for i := range n {
		end := min((i+1)*step, len(b64))
		msg, _ := json.Marshal(map[string]any{"sha256": sha, "part": i + 1, "parts": n, "data": b64[i*step : end]})
		_, _ = g.Feed(session, append([]byte(pkg+" "), msg...))
	}
}

// TestCMCP02Session plays a whole 0.2 session against the extension loaded from its library dir:
// gate, handshake, inline definition and pack, scope, context, live data into a native binding,
// a click running the pack's actions and the command and reply.
func TestCMCP02Session(t *testing.T) {
	sent := &sentLog{}
	gs := gmcp.New(gmcp.Options{Sender: sent})
	u := newUIRigWith(t, func(o *Options) {
		o.GMCP = gs
		o.Display = func(string) display.Caps { return display.Caps{Frontend: display.GUI} }
	})
	const sess = "s-fs"
	if err := gs.Enable(sess); err != nil {
		t.Fatal(err)
	}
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
		t.Fatalf("gate not declared: %v", gs.Supports(sess))
	}

	defs := []byte(cmcpDemoDefs)
	dsha := hexSHA(defs)
	feed("Cobra.Server", map[string]any{"proto": []int{2}, "server": "test", "def": map[string]any{"id": "demo", "version": "1.0.0", "sha256": dsha, "size": len(defs)}})
	if h := sent.take(t, "Cobra.Hello"); h["proto"] != 2.0 || h["client"].(map[string]any)["kind"] != "gui" {
		t.Fatalf("hello %v", h)
	}
	if g := sent.take(t, "Cobra.Defs.Get"); g["sha256"] != dsha {
		t.Fatalf("defs get %v", g)
	}
	chunks(gs, sess, "Cobra.Defs.Data", dsha, defs, 3)
	u.loop.RunUntilIdle()
	sent.take(t, "Cobra.Defs.Have")

	pack := []byte(cmcpDemoPack)
	psha := hexSHA(pack)
	feed("Cobra.Welcome", map[string]any{"proto": 2, "session": "s1",
		"commands": []any{map[string]any{"name": "helm", "consoles": []string{"helm"}, "mutating": true, "text": "helm {heading}",
			"args": map[string]any{"heading": map[string]any{"type": "int", "min": 0, "max": 359, "required": true}}}},
		"packs": []any{map[string]any{"id": "demo", "kind": "layout", "version": "1.0.0", "sha256": psha, "size": len(pack), "inline": true}}})
	feed("Cobra.Scope", map[string]any{"rev": 1, "scope": "ship", "owner": map[string]any{"id": "ss-a", "epoch": 1}})
	feed("Cobra.Context", map[string]any{"rev": 2, "op": "push", "context": map[string]any{
		"key": "console:helm", "ctx": 1, "type": "console", "id": "helm", "commands": []string{"helm"}, "subscribe": []any{map[string]any{"pkg": "Ship.Nav"}}}})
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
		t.Fatalf("bound label: %+v (logs %v)", hdg, u.logs)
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
	if c["cmd"] != "helm" || c["args"].(map[string]any)["heading"] != 225.0 || c["epoch"] != 1.0 {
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

// TestCMCP02HelloBytes: on a terminal the extension's Cobra.Hello is byte for byte what wpmu's
// built-in Go client sends (the CMCP Go SDK's member order, empty members left out, the host
// application as the client), because gmcp.send keeps the script's own JSON.
func TestCMCP02HelloBytes(t *testing.T) {
	sent := &sentLog{}
	gs := gmcp.New(gmcp.Options{Sender: sent})
	u := newUIRigWith(t, func(o *Options) {
		o.GMCP = gs
		o.Display = func(string) display.Caps {
			c := display.Caps{Frontend: display.TUI}
			c.Client.Name, c.Client.Version = "wpmu", "9.9.9"
			return c
		}
	})
	const sess = "s-fs"
	if err := gs.Enable(sess); err != nil {
		t.Fatal(err)
	}
	u.rs.o.WM("fs")
	var lerr error
	u.rs.World("fs").LoadExtension("cmcp-0.2", func(_ *Realm, err error) { lerr = err })
	u.loop.RunUntilIdle()
	if lerr != nil {
		t.Fatal(lerr)
	}
	sent.got = nil
	_, _ = gs.Feed(sess, []byte(`Cobra.Server {"proto":[2],"server":"test"}`))
	u.loop.RunUntilIdle()
	want := `{"proto":2,"client":{"name":"wpmu","version":"9.9.9","kind":"tty"},"max":65536,` +
		`"render":{"kind":"cell","fps":4,"surfaces":["screen","panel"]},"themes":["plain","tng","klingon","romulan","ferengi"],` +
		`"theme":"plain","packs":{"formats":[1],"inline":true,"https":true}}`
	if len(sent.got) != 1 || sent.got[0].pkg != "Cobra.Hello" || sent.got[0].data != want {
		t.Fatalf("sent %q\nwant Cobra.Hello %s", sent.got, want)
	}
}
