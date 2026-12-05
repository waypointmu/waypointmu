// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	sdk "github.com/itsnotyoutoday/cmcp/sdks/go/session"
)

// wire is a fake game connection: what the core sent, in order.
type wire struct{ sent []sentMsg }

type sentMsg struct {
	pkg  string
	data string
}

func (w *wire) send(pkg string, payload any) error {
	var b []byte
	switch p := payload.(type) {
	case nil:
	case json.RawMessage:
		b = p
	default:
		b, _ = json.Marshal(p)
	}
	w.sent = append(w.sent, sentMsg{pkg, string(b)})
	return nil
}

// take removes and returns the first message of pkg (fails when there is none).
func (w *wire) take(t *testing.T, pkg string) map[string]any {
	t.Helper()
	for i, m := range w.sent {
		if m.pkg == pkg {
			w.sent = append(w.sent[:i:i], w.sent[i+1:]...)
			var v map[string]any
			_ = json.Unmarshal([]byte(m.data), &v)
			return v
		}
	}
	t.Fatalf("%s was not sent (sent %v)", pkg, w.sent)
	return nil
}

func (w *wire) none(t *testing.T, pkg string) {
	t.Helper()
	for _, m := range w.sent {
		if m.pkg == pkg {
			t.Fatalf("%s was sent: %s", pkg, m.data)
		}
	}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) add(d time.Duration)     { c.t = c.t.Add(d) }
func hexSHA(b []byte) string             { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func js(v any) json.RawMessage           { b, _ := json.Marshal(v); return b }
func feed(s *Session, pkg string, v any) { s.Feed(pkg, js(v)) }

const demoDefs = `{"format":1,"id":"demo","version":"1.0.0",
 "scopes":{"ship":{"owner":{"id":"ship","epoch":true}},"place":{"owner":{"id":"place","epoch":true}}},
 "packages":{"Ship.Nav":{"scope":"ship"},"Place.Look":{"scope":"place"}},
 "context_types":{"console":{"scope":"ship","layout":"std.frame","presentation":["screen"]},
                  "room":{"scope":"place","layout":"std.frame","presentation":["screen"]}}}`

var helmVerb = map[string]any{"name": "helm.turn", "consoles": []string{"helm"}, "mutating": true, "text": "helm {heading}", "rate_per_s": 2,
	"args": map[string]any{"heading": map[string]any{"type": "int", "min": 0, "max": 359, "required": true}}}

// rig is a core on a fake wire, handshaken to ready with the demo definition (inline), a ship scope
// owned by ss-a epoch 1 and a helm console subscribed to Ship.Nav.
type rig struct {
	s    *Session
	w    *wire
	clk  *clock
	evs  []Event
	defs []byte
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{w: &wire{}, clk: &clock{t: time.Unix(1700000000, 0)}, defs: []byte(demoDefs)}
	cfg := FrontConfig(FrontTUI, "wpmu", "1.0.0", "")
	cfg.Logf = t.Logf
	r.s = New(Options{World: "w", Host: "game.example", Config: cfg, Send: r.w.send, Now: r.clk.now})
	r.s.Listen(func(e Event) { r.evs = append(r.evs, e) })
	r.s.Option(true)
	dsha := hexSHA(r.defs)
	feed(r.s, "Cobra.Server", map[string]any{"proto": []int{2}, "server": "test", "def": map[string]any{"id": "demo", "version": "1.0.0", "sha256": dsha, "size": len(r.defs)}})
	r.w.take(t, "Cobra.Hello")
	// the definition is asked for once the session is up (Welcome), as the SDK does
	feed(r.s, "Cobra.Welcome", map[string]any{"proto": 2, "session": "s1", "commands": []any{helmVerb}, "limits": map[string]any{"cmd_rate_per_s": 5}})
	if st := r.s.UI().State; st != sdk.StateReady {
		t.Fatalf("state %s after Welcome", st)
	}
	if g := r.w.take(t, "Cobra.Defs.Get"); g["sha256"] != dsha {
		t.Fatalf("defs get %v", g)
	}
	feed(r.s, "Cobra.Defs.Data", map[string]any{"id": "demo", "version": "1.0.0", "sha256": dsha, "part": 1, "parts": 1, "data": base64.StdEncoding.EncodeToString(r.defs)})
	r.w.take(t, "Cobra.Defs.Have")
	r.scope(1, "ss-a", 1)
	feed(r.s, "Cobra.Context", map[string]any{"rev": 2, "op": "push", "context": map[string]any{
		"key": "console:helm", "ctx": 1, "type": "console", "id": "helm", "commands": []string{"helm.turn"}, "subscribe": []any{map[string]any{"pkg": "Ship.Nav"}}}})
	return r
}

func (r *rig) scope(rev int, owner string, epoch int) {
	var o any
	if owner != "" {
		o = map[string]any{"id": owner, "epoch": epoch}
	}
	feed(r.s, "Cobra.Scope", map[string]any{"rev": rev, "scope": "ship", "owner": o})
}

func (r *rig) nav(seq int, owner string, epoch int, full bool, d map[string]any) {
	m := map[string]any{"seq": seq, "owner": owner, "epoch": epoch, "d": d}
	if full {
		m["full"] = true
	}
	feed(r.s, "Ship.Nav", m)
}

func (r *rig) doc(t *testing.T) map[string]any {
	t.Helper()
	d, _ := r.s.Doc("Ship.Nav").(map[string]any)
	return d
}

func TestHandshakeAndGate(t *testing.T) {
	r := newRig(t)
	if v := r.s.View(); v.Edition != "0.2" || v.State != "ready" || v.Active != "console:helm" {
		t.Fatalf("view %+v", v)
	}
}

// The handshake bytes on a terminal are what wpmu has always sent (the SDK's member order).
func TestHelloBytesTUI(t *testing.T) {
	w := &wire{}
	s := New(Options{Config: FrontConfig(FrontTUI, "wpmu", "9.9.9", ""), Send: w.send})
	s.Option(true)
	s.Feed("Cobra.Server", json.RawMessage(`{"proto":[2],"server":"test"}`))
	want := `{"proto":2,"client":{"name":"wpmu","version":"9.9.9","kind":"tty"},"max":65536,` +
		`"render":{"kind":"cell","fps":4,"surfaces":["screen","panel"]},"themes":["plain","tng","klingon","romulan","ferengi"],` +
		`"theme":"plain","packs":{"formats":[1],"inline":true,"https":true}}`
	if len(w.sent) != 1 || w.sent[0].pkg != "Cobra.Hello" || w.sent[0].data != want {
		t.Fatalf("sent %q\nwant Cobra.Hello %s", w.sent, want)
	}
}

func TestMergePatches(t *testing.T) {
	r := newRig(t)
	r.nav(1, "ss-a", 1, true, map[string]any{"heading": 42, "speed": 3, "course": map[string]any{"x": 1, "y": 2}})
	r.nav(2, "ss-a", 1, false, map[string]any{"speed": nil, "course": map[string]any{"y": 5}})
	d := r.doc(t)
	if _, has := d["speed"]; has || d["heading"] != float64(42) || d["course"].(map[string]any)["x"] != float64(1) || d["course"].(map[string]any)["y"] != float64(5) {
		t.Fatalf("RFC 7386 merge: %v", d)
	}
}

func TestStaleOwnerDropped(t *testing.T) {
	r := newRig(t)
	r.nav(1, "ss-a", 1, true, map[string]any{"heading": 42})
	r.nav(2, "ss-b", 1, false, map[string]any{"heading": 99}) // another owner
	r.nav(3, "ss-a", 0, false, map[string]any{"heading": 98}) // an older epoch
	if d := r.doc(t); d["heading"] != float64(42) {
		t.Fatalf("stale data applied: %v", d)
	}
}

func TestSeqGapResync(t *testing.T) {
	r := newRig(t)
	r.nav(1, "ss-a", 1, true, map[string]any{"heading": 42})
	r.nav(2, "ss-a", 1, false, map[string]any{"heading": 45})
	r.w.sent = nil
	r.nav(5, "ss-a", 1, false, map[string]any{"heading": 1})
	if rs := r.w.take(t, "Cobra.Resync"); rs["pkg"] != "Ship.Nav" || rs["have"] != float64(2) {
		t.Fatalf("resync %v", rs)
	}
	if d := r.doc(t); d["heading"] != float64(45) {
		t.Fatalf("a patch past the gap was applied: %v", d)
	}
	r.nav(6, "ss-a", 1, true, map[string]any{"heading": 7}) // the snapshot answers the resync
	if d := r.doc(t); d["heading"] != float64(7) {
		t.Fatalf("snapshot after resync: %v", d)
	}
}

func TestScopeChangeClears(t *testing.T) {
	r := newRig(t)
	r.nav(1, "ss-a", 1, true, map[string]any{"heading": 42})
	gen := r.s.View().Generation
	r.scope(3, "ss-b", 1)
	v := r.s.View()
	if len(v.Contexts) != 0 || v.Active != "" {
		t.Fatalf("the ship's contexts survived its owner change: %+v", v.Contexts)
	}
	if r.s.Doc("Ship.Nav") != nil {
		t.Fatalf("the ship's data survived its owner change: %v", r.s.Doc("Ship.Nav"))
	}
	if v.Generation == gen {
		t.Fatal("a scope reset must start a new generation")
	}
	if o := v.Scopes["ship"].Owner; o == nil || o.ID != "ss-b" {
		t.Fatalf("owner %+v", o)
	}
}

func TestCatalogueAndArgsChecks(t *testing.T) {
	r := newRig(t)
	r.w.sent = nil
	if _, err := r.s.Cmd("warp.go", map[string]any{}, "", nil); err == nil {
		t.Fatal("a verb outside the catalogue was accepted")
	}
	if _, err := r.s.Cmd("helm.turn", map[string]any{"heading": 400}, "", nil); err == nil {
		t.Fatal("an argument outside its range was accepted")
	}
	r.w.none(t, "Cobra.Cmd")
	var got *sdk.CmdResult
	tk, err := r.s.Cmd("helm.turn", map[string]any{"heading": 90}, "", func(res sdk.CmdResult) { got = &res })
	if err != nil {
		t.Fatal(err)
	}
	c := r.w.take(t, "Cobra.Cmd")
	if c["cmd"] != "helm.turn" || c["epoch"] != float64(1) || c["args"].(map[string]any)["heading"] != float64(90) {
		t.Fatalf("cmd %v", c)
	}
	echo := false
	for _, e := range r.evs {
		echo = echo || (e.Kind == Echo && e.Text == "helm 90")
	}
	if !echo {
		t.Fatal("no echo of the typed form")
	}
	feed(r.s, "Cobra.Reply", map[string]any{"id": tk.ID, "ok": false, "err": "denied", "hint": "Engines offline"})
	if got == nil || got.OK || got.Hint != "Engines offline" {
		t.Fatalf("reply %+v", got)
	}
}

func TestRateLimit(t *testing.T) {
	r := newRig(t)
	r.w.sent = nil
	ok := 0
	for i := 0; i < 5; i++ {
		_, err := r.s.Cmd("helm.turn", map[string]any{"heading": i}, "", nil)
		if err == nil {
			ok++
		} else if !errors.Is(err, sdk.ErrThrottled) {
			t.Fatalf("refused for another reason: %v", err)
		}
	}
	if ok != 1 { // rate_per_s 2: one every 500 ms
		t.Fatalf("%d commands passed in the same instant at 2 a second", ok)
	}
	r.clk.add(500 * time.Millisecond)
	if _, err := r.s.Cmd("helm.turn", map[string]any{"heading": 9}, "", nil); err != nil {
		t.Fatalf("after 500 ms: %v", err)
	}
	if n := strings.Count(fmt.Sprint(r.w.sent), "Cobra.Cmd"); n != 2 {
		t.Fatalf("%d Cobra.Cmd sent", n)
	}
}

func TestReplyTimeoutAndClose(t *testing.T) {
	r := newRig(t)
	var res []sdk.CmdResult
	if _, err := r.s.Cmd("helm.turn", map[string]any{"heading": 1}, "", func(x sdk.CmdResult) { res = append(res, x) }); err != nil {
		t.Fatal(err)
	}
	r.clk.add(11 * time.Second)
	r.s.Tick()
	if len(res) != 1 || !res[0].TimedOut {
		t.Fatalf("timeout %+v", res)
	}
	r.clk.add(time.Second)
	if _, err := r.s.Cmd("helm.turn", map[string]any{"heading": 2}, "", func(x sdk.CmdResult) { res = append(res, x) }); err != nil {
		t.Fatal(err)
	}
	r.s.Close()
	if len(res) != 2 || res[1].Err != "closed" {
		t.Fatalf("close %+v", res)
	}
}

// A game that never answers the gate is told about once, after cmcp_wait.
func TestSilentGameTextMode(t *testing.T) {
	w := &wire{}
	clk := &clock{t: time.Unix(1700000000, 0)}
	var texts []string
	s := New(Options{Config: FrontConfig(FrontTUI, "wpmu", "1", ""), Send: w.send, Now: clk.now, Wait: func() time.Duration { return 2 * time.Second }})
	s.Listen(func(e Event) {
		if e.Kind == TextMode {
			texts = append(texts, e.Text)
		}
	})
	s.Option(true)
	clk.add(time.Second)
	s.Tick()
	clk.add(2 * time.Second)
	s.Tick()
	s.Tick()
	if len(texts) != 1 || !strings.Contains(texts[0], "does not answer CMCP 2") {
		t.Fatalf("text mode notices %v", texts)
	}
}

// The documents reach the "cmcp" data root a widget binding reads, and the hub follows a reconnect.
func TestHubFollowsReconnect(t *testing.T) {
	h := NewHub()
	var n int
	h.Listen("w", func(e Event) {
		if e.Kind == Data {
			n++
		}
	})
	r := newRig(t)
	h.Set("w", r.s)
	r.nav(1, "ss-a", 1, true, map[string]any{"heading": 1})
	r2 := newRig(t)
	h.Set("w", r2.s)
	r.nav(2, "ss-a", 1, false, map[string]any{"heading": 2}) // the replaced core is closed
	r2.nav(1, "ss-a", 1, true, map[string]any{"heading": 3})
	if n != 2 || h.Get("w") != r2.s {
		t.Fatalf("data events %d, current %p", n, h.Get("w"))
	}
}

// A renamed world keeps its core and its listeners.
func TestHubRenameWorld(t *testing.T) {
	h := NewHub()
	var n int
	cancel := h.Listen("w", func(e Event) {
		if e.Kind == Data {
			n++
		}
	})
	r := newRig(t)
	h.Set("w", r.s)
	h.RenameWorld("w", "v")
	if h.Get("w") != nil || h.Get("v") != r.s {
		t.Fatal("core did not move")
	}
	r.nav(1, "ss-a", 1, true, map[string]any{"heading": 1})
	if n != 1 {
		t.Fatalf("listener got %d events after the rename", n)
	}
	cancel()
	r.nav(2, "ss-a", 1, false, map[string]any{"heading": 2})
	if n != 1 {
		t.Fatal("cancel after a rename did not stop the listener")
	}
}
