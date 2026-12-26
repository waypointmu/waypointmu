// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/gplus"
)

// gplusGame speaks enough telnet GMCP and GNext to deliver a package and serve its data.
type gplusGame struct {
	ln       net.Listener
	mu       sync.Mutex
	conn     net.Conn
	got      []string // GMCP messages of the client
	lines    bytes.Buffer
	archive  []byte
	manifest string
	deaf     int // greetings it loses, as a server still starting does
}

func newGplusGame(t *testing.T, archive []byte, manifest string) *gplusGame {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &gplusGame{ln: ln, archive: archive, manifest: manifest}
	t.Cleanup(func() { ln.Close() })
	go g.serve()
	return g
}

func (g *gplusGame) port() int { return g.ln.Addr().(*net.TCPAddr).Port }

func (g *gplusGame) send(name string, v any) {
	b, _ := json.Marshal(v)
	g.mu.Lock()
	defer g.mu.Unlock()
	_, _ = g.conn.Write(append(append([]byte{255, 250, 201}, []byte(name+" "+string(b))...), 255, 240))
}

// supports is the bodies of every Core.Supports message the game was sent, in order.
func (g *gplusGame) supports() (out []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, m := range g.got {
		if n, body, _ := strings.Cut(m, " "); strings.HasPrefix(n, "Core.Supports.") {
			out = append(out, body)
		}
	}
	return out
}

func (g *gplusGame) messages(name string) (out []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, m := range g.got {
		n, body, _ := strings.Cut(m, " ")
		if n == name {
			out = append(out, body)
		}
	}
	return out
}

func (g *gplusGame) serve() {
	c, err := g.ln.Accept()
	if err != nil {
		return
	}
	g.mu.Lock()
	g.conn = c
	g.mu.Unlock()
	_, _ = c.Write([]byte{255, 251, 201}) // IAC WILL GMCP
	_, _ = c.Write([]byte("Welcome aboard.\r\n"))
	var buf []byte
	chunk := make([]byte, 4096)
	for {
		n, err := c.Read(chunk)
		if err != nil {
			return
		}
		buf = append(buf, chunk[:n]...)
		for {
			i := bytes.Index(buf, []byte{255, 250, 201})
			j := bytes.Index(buf, []byte{255, 240})
			if i < 0 || j < i {
				break
			}
			msg := string(buf[i+3 : j])
			buf = buf[j+2:]
			g.mu.Lock()
			g.got = append(g.got, msg)
			hears := true
			if strings.HasPrefix(msg, "Core.Supports.Set") && g.deaf > 0 {
				g.deaf, hears = g.deaf-1, false
			}
			g.mu.Unlock()
			if hears && strings.HasPrefix(msg, "Core.Supports.Set") && strings.Contains(msg, `"GNext 1"`) {
				g.welcome()
			}
		}
	}
}

func (g *gplusGame) welcome() {
	g.send("GNext.Core.Welcome", map[string]any{"edition": 1, "limits": map[string]any{},
		"packages": []any{map[string]any{"id": "mu/game/hud", "version": "1.0.0", "manifest_sha256": g.manifest,
			"size": len(g.archive), "sha256": gmcpkg.Hash(g.archive)}}})
	g.send("GNext.Package.Chunk", map[string]any{"id": "mu/game/hud", "version": "1.0.0", "n": 1, "of": 1,
		"data": base64.StdEncoding.EncodeToString(g.archive)})
}

const testArt = `{"format":1,"viewBox":[0,0,100,50],"layers":[
 {"id":"bg","box":[0,0,100,50],"visible":true,"svg":"<rect x=\"0\" y=\"0\" width=\"100\" height=\"50\" fill=\"#123\"/>"},
 {"id":"door","box":[10,10,20,20],"visible":true,"svg":"<rect x=\"10\" y=\"10\" width=\"20\" height=\"20\" fill=\"#f90\"/>"}]}`

func hudPackage(t *testing.T) (archive []byte, manifest string) {
	t.Helper()
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files := map[string]string{
		"mudpackage.json": `{"format":1,"id":"mu/game/hud","kind":"world","version":"1.0.0","title":"HUD","scope":"world",
		  "targets":[{"platform":"gnext","versions":"1","features":["gnext-api-1","GNext.Layout"],"sandbox":"enforced"}],
		  "profiles":{"gmcp-plus":{"file":"gmcp.xml"}}}`,
		"gmcp.xml": `<gmcp format="1"><subscribe pkg="Char.Vitals"/><listen name="Space.Event.*"/><routes><route kind="room" view="hud"/></routes>
		  <widgets file="widgets.xml"/>
		  <views><view name="hud" reads="Char.Vitals"><layout file="hud.layout.xml" requires=""/></view></views></gmcp>`,
		"widgets.xml": `<widgets format="1"><widget id="health" name="Health" places="room" zone="top">
		  <bar id="hp" value="{@Char.Vitals:hp}" max="100" label="HP"/></widget></widgets>`,
		"hud.layout.xml": `<layout format="1" id="hud" version="1"><art src="hud.mudart"/><screen id="hud">
		  <button id="go" text="Go" key="g"><on event="click" cmd="hud.go" args='{"hp":"{@Char.Vitals:hp}"}' sound="ping"/></button>
		  <animate ref="go" effect="pulse" on="gmcp:Space.Event.*" for="300"/>
		  <textport/></screen></layout>`,
		"hud.mudart":      testArt,
		"sounds/map.xml":  `<sounds format="1"><event name="ping" file="sounds/ping.wav"/></sounds>`,
		"sounds/ping.wav": "RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x40\x1f\x00\x00\x80\x3e\x00\x00\x02\x00\x10\x00data\x00\x00\x00\x00",
	}
	for n, s := range files {
		p := filepath.Join(dir, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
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

func TestGplusConnectInstallDrawAndArrange(t *testing.T) {
	archive, sha := hudPackage(t)
	g := newGplusGame(t, archive, sha)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "hud", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	// the player is asked, and the package runs only on a yes
	eventually(t, r, "consent", func() bool { return len(e.PendingPackageConsents()) > 0 })
	for len(g.messages("GNext.Package.State")) == 0 {
		for _, q := range e.PendingPackageConsents() {
			_ = e.AnswerPackageConsent(q.ID, true)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s := g.messages("GNext.Package.State")[0]; !strings.Contains(s, `"state":"running"`) {
		t.Fatal(s, r.dump())
	}
	g.send("Player.Place", map[string]any{"places": []any{map[string]any{"kind": "room", "id": "bar"}}})
	// Char.Vitals is another specification's package: asked for with Core.Supports, never GNext.Subscribe,
	// and sent as its plain document (ADR 0009)
	eventually(t, r, "Core.Supports", func() bool { return strings.Contains(strings.Join(g.supports(), " "), `"Char.Vitals 1"`) })
	if strings.Contains(strings.Join(g.messages("GNext.Subscribe"), " "), "Char.Vitals") {
		t.Fatal("Char.Vitals was subscribed with GNext.Subscribe:", g.messages("GNext.Subscribe"))
	}
	// GNext is the whole standard (ADR 0011): the client names the parts it lacks, and sound is not one
	if cc := g.messages("GNext.Core.Client"); len(cc) == 0 || !strings.Contains(cc[0], `"unsupported":["GNext.Package.Upload","GNext.Frame"]`) {
		t.Fatal("GNext.Core.Client:", cc)
	}
	for _, s := range g.supports() {
		if strings.Contains(s, "GNext.Cmd") || strings.Contains(s, "GNext.Sound") || strings.Contains(s, "GNext.Package") {
			t.Fatal("a part listed as a Core.Supports entry:", s)
		}
	}
	g.send("Char.Vitals", map[string]any{"hp": 40})

	view := func() GplusView {
		v, err := e.GplusState("hud")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	eventually(t, r, "a screen", func() bool { m := view().Model; return m != nil && len(m.Screens) == 1 })
	v := view()
	if v.Model.Presentation != gplus.Immersive || v.Model.Textport.Supplied || !slices.Equal(v.Packages, []string{"mu/game/hud"}) {
		t.Fatalf("%+v %v", v.Model, v.Packages)
	}
	art := v.Model.Screens[0].Art
	if art == nil || v.Art[v.Frames[art.Target]] == nil || len(v.Art[v.Frames[art.Target]].Layers) != 2 {
		t.Fatalf("drawing: %+v %+v", art, v.Frames)
	}
	eventually(t, r, "the window is told", func() bool { return len(r.named("gplus.model")) > 0 })

	// an event the screen waits for reaches the window, and its notice the output
	eventually(t, r, "listened", func() bool {
		return strings.Contains(strings.Join(g.messages("Core.Supports.Add"), " "), `"Space.Event 1"`)
	})
	g.send("Space.Event.Hit", map[string]any{"notice": "The hull is struck."})
	eventually(t, r, "the event", func() bool { return len(r.named("gplus.event")) == 1 && r.has("% The hull is struck.") })

	// the button's command goes to the game and is shown; its sound reaches the window
	if err := e.GplusActivate("hud", gplus.Event{Target: "main/go", Event: "click"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "command", func() bool { return len(g.messages("GNext.Cmd")) == 1 })
	eventually(t, r, "sound", func() bool { return len(r.named("gplus.sound")) > 0 })
	if used, err := e.GplusKey("hud", "g"); err != nil || !used {
		t.Fatal(used, err)
	}
	g.send("GNext.Sound.Play", map[string]any{"event": "ping"})
	n := len(r.named("gplus.sound"))
	eventually(t, r, "game sound", func() bool { return len(r.named("gplus.sound")) > n })

	// the arrangement is the player's: the widgets view, /widget, the choices file
	list, err := e.GplusCatalogue("hud")
	if err != nil || len(list) != 1 || list[0].ID != "health" || list[0].Chosen {
		t.Fatal(list, err)
	}
	e.Exec("hud", "/widget view widgets")
	e.Exec("hud", "/widget add health")
	e.Exec("hud", "/widget move health float 41 15")
	w := view().Model.Widgets
	if len(w) != 1 || w[0].Zone != gplus.ZoneFloat || w[0].X != 40 || w[0].Y != 16 {
		t.Fatalf("widgets %+v\n%s", w, r.dump())
	}
	yes := true
	if err := e.GplusArrange("hud", GplusOp{Op: "options", ID: "health", Locked: &yes}); err != nil {
		t.Fatal(err)
	}
	if err := e.GplusArrange("hud", GplusOp{Op: "move", ID: "health", Zone: "left"}); err == nil {
		t.Fatal("a locked widget moved")
	}
	e.Exec("hud", "/widget")
	eventually(t, r, "list", func() bool { return r.has("[x] health") })
	if _, err := os.Stat(filepath.Join(e.DataDir(), "hud.gndata.json")); err != nil {
		t.Fatal(err)
	}

	// renamed while connected: the screens and the choices follow
	if err := e.RenameWorld("hud", "hud2"); err != nil {
		t.Fatal(err)
	}
	v, err = e.GplusState("hud2")
	if err != nil || v.Model == nil || len(v.Model.Widgets) != 1 {
		t.Fatalf("after rename %+v %v\n%s", v, err, r.dump())
	}

	// disconnecting ends the screens
	e.Exec("", "/dc hud2")
	eventually(t, r, "closed", func() bool { v, _ := e.GplusState("hud2"); return v.Model == nil })
}

func TestWidgetCommandArguments(t *testing.T) {
	for _, bad := range []string{"add", "size x 1", "move a left x 2", "title a maybe", "frob a"} {
		if o, err := widgetOp(bad); err == nil {
			t.Error(bad, o)
		}
	}
	o, err := widgetOp("opacity health 50")
	if err != nil || o.Op != "options" || *o.Opacity != 0.5 {
		t.Fatal(o, err)
	}
	if o, err = widgetOp("reset all"); err != nil || o.Op != "resetAll" {
		t.Fatal(o, err)
	}
	if o, err = widgetOp("list"); err != nil || o != nil {
		t.Fatal(o, err)
	}
}

// SPEC.2 2.1.4, ADR 0007: a name under GNext.Relay. is never written on a connection to a game.
func TestRelayNamesAreNeverWrittenToAGame(t *testing.T) {
	s := &session{}
	for _, name := range []string{"GNext.Relay.Listen", "gnext.relay.other"} {
		if err := s.sendProto("gmcp", name, `{"names":[]}`); !errors.Is(err, gnext.ErrRelayName) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := s.sendProto("gmcp", "GNext.Cmd", `{}`); errors.Is(err, gnext.ErrRelayName) {
		t.Errorf("an ordinary name was refused as a relay name: %v", err)
	}
}
