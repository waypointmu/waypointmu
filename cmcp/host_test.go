// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/itsnotyoutoday/cmcp/sdks/go/schema"
	sdk "github.com/itsnotyoutoday/cmcp/sdks/go/session"
)

// hostRig is a host's core (headless: no own screen) handshaken to READY with no display attached.
func hostRig(t *testing.T, fallback string) (*Session, *wire) {
	t.Helper()
	w := &wire{}
	clk := &clock{t: time.Unix(1700000000, 0)}
	base := FrontConfig(FrontTUI, "wpmu", "1.0.0", "")
	s := New(Options{World: "w", Host: "game.example", Config: HostConfig(base, "", nil, fallback), Send: w.send, Now: clk.now})
	s.Option(true)
	feed(s, "Cobra.Server", map[string]any{"proto": []int{2}, "server": "test"})
	feed(s, "Cobra.Welcome", map[string]any{"proto": 2, "session": "s1", "commands": []any{helmVerb}})
	if st := s.UI().State; st != sdk.StateReady {
		t.Fatalf("state %s", st)
	}
	return s, w
}

// helloSchema checks a Hello against the CMCP 2 schema of the conformance suite.
func helloSchema(t *testing.T, h map[string]any) {
	t.Helper()
	b, _ := json.Marshal(h)
	if file := schema.V2Schema("Cobra.Hello"); file != "" {
		if errs := schema.Default().ValidateJSON(file, b); len(errs) > 0 {
			t.Fatalf("Hello fails the schema: %v\n%s", errs[0], b)
		}
	}
}

func peersOf(h map[string]any) []map[string]any {
	var out []map[string]any
	ps, _ := h["peers"].([]any)
	for _, p := range ps {
		out = append(out, p.(map[string]any))
	}
	return out
}

// Test (2): with no display attached a host announces the class %headless_display names (gui by
// default) with no peers, so the game sends full content before the first display attaches.
func TestHostNoDisplayDefault(t *testing.T) {
	_, w := hostRig(t, "")
	h := w.take(t, "Cobra.Hello")
	helloSchema(t, h)
	cl := h["client"].(map[string]any)
	if cl["kind"] != "squatter" {
		t.Fatalf("kind %v", cl["kind"])
	}
	r, _ := h["render"].(map[string]any)
	if r == nil || r["kind"] != "gpu" {
		t.Fatalf("render %v: want gpu (the expected GUI)", h["render"])
	}
	if a, _ := h["audio"].(map[string]any); a == nil || a["play"] != true {
		t.Fatalf("audio %v", h["audio"])
	}
	if ws, _ := h["widgets"].(map[string]any); ws["scope"] == nil {
		t.Fatalf("widgets %v", h["widgets"])
	}
	if len(peersOf(h)) != 0 {
		t.Fatalf("peers %v", h["peers"])
	}

	// %headless_display=headless: a script-only client
	_, w2 := hostRig(t, FrontHeadless)
	h2 := w2.take(t, "Cobra.Hello")
	helloSchema(t, h2)
	if h2["render"] != nil || h2["widgets"] != nil {
		t.Fatalf("headless announces %v %v", h2["render"], h2["widgets"])
	}
	if a, _ := h2["audio"].(map[string]any); a == nil || a["play"] == true {
		t.Fatalf("headless audio %v", h2["audio"])
	}
	// tui: a terminal's class
	_, w3 := hostRig(t, FrontTUI)
	if r := w3.take(t, "Cobra.Hello")["render"].(map[string]any); r["kind"] != "cell" {
		t.Fatalf("tui render %v", r)
	}
}

// Test (1): the Hello's union follows the displays: a GUI attaching makes it gpu with the GUI's
// widgets and audio and lists it in peers (a re-Hello), detaching re-Hellos back, and an unchanged
// announcement sends nothing.
func TestHostHelloUnionFollowsDisplays(t *testing.T) {
	s, w := hostRig(t, FrontTUI)
	w.take(t, "Cobra.Hello")
	base := FrontConfig(FrontTUI, "wpmu", "1.0.0", "")

	tui := Display{ID: "7", Front: FrontTUI, Role: RoleOperator}
	if !s.SetConfig(HostConfig(base, "", []Display{tui}, FrontTUI)) {
		t.Fatal("a display attaching did not re-Hello")
	}
	h := w.take(t, "Cobra.Hello")
	helloSchema(t, h)
	if r := h["render"].(map[string]any); r["kind"] != "cell" {
		t.Fatalf("render %v", r)
	}
	if ps := peersOf(h); len(ps) != 1 || ps[0]["id"] != "7" || ps[0]["kind"] != "tty" || ps[0]["role"] != "operator" {
		t.Fatalf("peers %v", ps)
	}
	if a := h["audio"].(map[string]any); a["play"] == true {
		t.Fatal("a terminal does not play sound")
	}

	gui := Display{ID: "8", Front: FrontGUI, Role: RoleAdmin, Sound: true}
	s.SetConfig(HostConfig(base, "", []Display{tui, gui}, FrontTUI))
	h = w.take(t, "Cobra.Hello")
	helloSchema(t, h)
	r := h["render"].(map[string]any)
	if r["kind"] != "gpu" {
		t.Fatalf("render %v: gpu wins", r)
	}
	if surf := r["surfaces"].([]any); len(surf) != 4 {
		t.Fatalf("surfaces %v: the union", surf)
	}
	if a := h["audio"].(map[string]any); a["play"] != true {
		t.Fatal("audio: the GUI plays")
	}
	if ws := h["widgets"].(map[string]any); ws["scope"] == nil || ws["joystick"] == nil {
		t.Fatalf("widgets %v", ws)
	}
	ps := peersOf(h)
	if len(ps) != 2 || ps[1]["kind"] != "gui" || ps[1]["widgets"] == nil {
		t.Fatalf("peers %v", ps)
	}

	// the same displays again: nothing is sent
	if s.SetConfig(HostConfig(base, "", []Display{tui, gui}, FrontTUI)) {
		t.Fatal("re-Hello with nothing changed")
	}
	w.none(t, "Cobra.Hello")

	// the GUI detaches: back to the terminal's class
	s.SetConfig(HostConfig(base, "", []Display{tui}, FrontTUI))
	h = w.take(t, "Cobra.Hello")
	if h["render"].(map[string]any)["kind"] != "cell" || h["widgets"] != nil || len(peersOf(h)) != 1 {
		t.Fatalf("after detach %v", h)
	}
	// the game's Welcome answers; the session stays ready, contexts and seq carry on
	feed(s, "Cobra.Welcome", map[string]any{"proto": 2, "session": "s1", "commands": []any{helmVerb}})
	if st := s.UI().State; st != sdk.StateReady {
		t.Fatalf("state %s after the re-Welcome", st)
	}
}

// The host's own screen counts as a display ("local", admin), the richest class still wins.
func TestHostOwnScreen(t *testing.T) {
	base := FrontConfig(FrontTUI, "wpmu", "1.0.0", "")
	cfg := HostConfig(base, FrontTUI, nil, FrontGUI)
	if cfg.Kind != KindSquatter || cfg.Render.Kind != "cell" || len(cfg.Peers) != 1 || cfg.Peers[0].ID != LocalPeer || cfg.Peers[0].Role != RoleAdmin {
		t.Fatalf("own screen only: %+v", cfg)
	}
	cfg = HostConfig(base, FrontTUI, []Display{{ID: "3", Front: FrontGUI, Role: RoleViewer, Sound: true}}, FrontGUI)
	if cfg.Render.Kind != "gpu" || len(cfg.Peers) != 2 || cfg.Peers[1].Role != RoleViewer || !cfg.Audio.Play {
		t.Fatalf("with a GUI: %+v", cfg)
	}
	if len(cfg.ThemeClasses) != 2 {
		t.Fatalf("theme classes %v: a terminal and a GUI need both", cfg.ThemeClasses)
	}
}

// The conformance vectors' surface choice, per display: the host announces the union, and each
// display picks from its own surfaces (a dock request reaches the GUI as a dock and falls to a
// panel on the terminal), as CMCP 0.2 part 11 has every client do.
func TestHostSurfacesPerDisplay(t *testing.T) {
	var f struct {
		Scenarios []struct {
			Name       string
			Prefs      []string
			Surfaces   []string
			Remembered *string
			Expect     string
		}
	}
	if err := json.Unmarshal(readVectors(t, "presentation.json"), &f); err != nil {
		t.Fatal(err)
	}
	base := FrontConfig(FrontTUI, "wpmu", "1.0.0", "")
	union := HostConfig(base, "", []Display{{ID: "1", Front: FrontTUI}, {ID: "2", Front: FrontGUI}}, "")
	n := 0
	for _, sc := range f.Scenarios {
		if sc.Remembered != nil {
			continue
		}
		for _, front := range []string{FrontGUI, FrontTUI} {
			_, _, own, _, _ := frontCaps(front, false)
			if !sameSet(sc.Surfaces, own) {
				continue
			}
			// the vector's client is this display: its choice is the vector's, whatever the union
			if got := sdk.ChooseSurface(sc.Prefs, own, ""); got != sc.Expect {
				t.Errorf("%s on %s: %q, want %q", sc.Name, front, got, sc.Expect)
			}
			if !subset(own, union.Surfaces) {
				t.Errorf("the union %v misses %s's %v", union.Surfaces, front, own)
			}
			n++
		}
	}
	if n < 2 {
		t.Fatalf("only %d vectors matched a display", n)
	}
}

func sameSet(a, b []string) bool { return len(a) == len(b) && subset(a, b) }

func subset(a, b []string) bool {
	for _, x := range a {
		found := false
		for _, y := range b {
			found = found || x == y
		}
		if !found {
			return false
		}
	}
	return true
}
