// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/front/gui"
	wsess "github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// asyncEcho registers /asyncecho <word>: it echoes "now <word>" at once and "later <word>" when
// release is closed, through the boot's Background, as /lib install reports a download.
func asyncEcho(t *testing.T, e *Engine) (release func()) {
	t.Helper()
	ch := make(chan struct{})
	var once sync.Once
	_ = e.Do(func() {
		e.in.RegisterCommand("asyncecho", func(_ *gtfparser.Interp, args string) gtfparser.Value {
			w := strings.TrimSpace(args)
			e.echo("now " + w)
			bootHost{e}.Background(func(ctx context.Context) {
				select {
				case <-ch:
				case <-ctx.Done():
				}
			}, func() { e.echo("later " + w) })
			return gtfparser.Int(1)
		})
	})
	return func() { once.Do(func() { close(ch) }) }
}

// A command typed in a direct world's tab prints there, and so does what it reports when its work
// finishes, even after the player moved to Home; a command typed in Home prints in Home.
func TestOutputInTheTypingTab(t *testing.T) {
	g := newFakeGame(t)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "test game", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("test_game|game|Welcome") })
	release := asyncEcho(t, e)
	defer release()

	e.Head().SendLine("test_game", "/echo typed in the world")
	eventually(t, r, "world echo", func() bool { return r.has("test_game|system|typed in the world") })

	e.Head().SendLine("test_game", "/asyncecho w")
	eventually(t, r, "sync", func() bool { return r.has("test_game|system|now w") })
	e.Head().Focus("") // the player looks at Home before the download finishes
	eventually(t, r, "Home in front", func() bool {
		var home bool
		_ = e.Do(func() { home = e.fg == nil })
		return home
	})
	release()
	eventually(t, r, "async in the world's tab", func() bool { return r.has("test_game|system|later w") })
	if !onlyIn(r, "later w", "test_game") {
		t.Fatalf("the result showed elsewhere too:\n%s", r.dump())
	}

	e.Head().SendLine("", "/echo typed in home")
	eventually(t, r, "home echo", func() bool { return r.has("|system|typed in home") })
	if !onlyIn(r, "typed in home", "") {
		t.Fatalf("Home's echo went elsewhere:\n%s", r.dump())
	}

	// TF's explicit targets keep their meaning
	e.Head().SendLine("", "/echo -wtest_game to the world from home")
	eventually(t, r, "-w", func() bool { return r.has("test_game|system|to the world from home") })
}

// onlyIn reports whether every line containing sub is in session.
func onlyIn(r *recorder, sub, session string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.text {
		if strings.Contains(l, sub) && !strings.HasPrefix(l, session+"|") {
			return false
		}
	}
	return true
}

// attLink is an AttachedLink that records what is sent.
type attLink struct {
	mu   sync.Mutex
	sent []string
}

func (l *attLink) Send(world, text string) error        { return l.SendTyped(world, text) }
func (l *attLink) SendGMCP(world, p, data string) error { return nil }
func (l *attLink) Typed(world string, fn func())        { fn() }
func (l *attLink) Auto(string) bool                     { return true }
func (l *attLink) Echoed(string, string)                {}
func (l *attLink) Capture(string, []string, wsess.CaptureOptions, func([]string, error)) {
}
func (l *attLink) SendTyped(world, text string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.sent = append(l.sent, text)
	return nil
}

// tabLines records what the engine shows on attached tabs (the attach service's Show).
type tabLines struct {
	mu    sync.Mutex
	lines []string // "<window>|<text>"
}

func (s *tabLines) show(win string, spans []gui.Span) {
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.S)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lines = append(s.lines, win+"|"+b.String())
}

func (s *tabLines) has(l string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.lines {
		if x == l {
			return true
		}
	}
	return false
}

// A line typed in an attached (relayed) tab runs here: its output, and what its work reports when
// it finishes, show on that tab, not in Home; a client-level command the window runs here for the
// tab (ExecTyped: /lib, /help...) too, also for a tab whose scripts do not run here.
func TestOutputInTheAttachedTab(t *testing.T) {
	e, r := newEngine(t)
	tabs := &tabLines{}
	e.SetAttachedShow(tabs.show)
	const win, other = "@relay/s1", "@relay/s9"
	run := e.AttachedRunner("relay", func(rid string) string { return "@relay/" + rid })
	run.SetLink(&attLink{})
	_ = e.Do(func() {
		run.Session("game.example:4000 @relay", proto.SessionInfo{ID: "s1", Name: "game", Host: "game.example", Port: 4000, State: proto.StateConnected})
	})
	release := asyncEcho(t, e)
	defer release()

	if !e.AttachedTyped(win, "/echo typed in the attached tab") {
		t.Fatal("the attached tab's line did not run here")
	}
	eventually(t, r, "attached echo", func() bool { return tabs.has(win + "|typed in the attached tab") })

	if !e.AttachedTyped(win, "/asyncecho a") {
		t.Fatal("not run here")
	}
	eventually(t, r, "sync", func() bool { return tabs.has(win + "|now a") })
	release()
	eventually(t, r, "async on the attached tab", func() bool { return tabs.has(win + "|later a") })

	// the window runs an attached tab's client-level commands here (app.go, remote.RouteTyped)
	e.ExecTyped(win, "/echo client command in the tab")
	eventually(t, r, "ExecTyped", func() bool { return tabs.has(win + "|client command in the tab") })
	e.ExecTyped(other, "/echo a tab whose scripts are the relay's")
	eventually(t, r, "ExecTyped other", func() bool { return tabs.has(other + "|a tab whose scripts are the relay's") })

	for _, s := range []string{"typed in the attached tab", "now a", "later a", "client command in the tab", "scripts are the relay's"} {
		if r.has(s) {
			t.Fatalf("%q showed in the engine's own output (Home or a world):\n%s", s, r.dump())
		}
	}
}
