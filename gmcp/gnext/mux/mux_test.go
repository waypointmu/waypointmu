// SPDX-License-Identifier: GPL-3.0-or-later

package mux

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"testing"
	"time"
)

type rec struct {
	game  []string // "pkg body" sent to the game
	local []string
	held  []string
	now   time.Time
}

type disp struct{ got []string }

func (d *disp) Open()                                 { d.got = append(d.got, "open") }
func (d *disp) Close(string)                          { d.got = append(d.got, "close") }
func (d *disp) Message(pkg string, b json.RawMessage) { d.got = append(d.got, pkg+" "+string(b)) }

func (d *disp) take() []string { g := d.got; d.got = nil; return g }

func (r *rec) take() []string { g := r.game; r.game = nil; return g }

func setup() (*Mux, *rec) {
	r := &rec{now: time.Unix(1000, 0)}
	m := New(Options{
		Send: func(_, pkg string, b json.RawMessage) error { r.game = append(r.game, pkg+" "+string(b)); return nil },
		Supports: func(_ string, e []string) bool {
			n := len(r.held)
			for _, x := range e {
				if !slices.Contains(r.held, x) {
					r.held = append(r.held, x)
				}
			}
			return len(r.held) > n
		},
		Local: func(_, pkg string, b json.RawMessage) { r.local = append(r.local, pkg+" "+string(b)) },
		Now:   func() time.Time { return r.now },
	})
	return m, r
}

var (
	gui  = Caps{Classes: []string{"graphical"}, Widgets: []string{"radar"}, Features: []string{"GNext 1"}}
	term = Caps{Classes: []string{"cell", "text"}, Features: []string{"GNext 1"}}
)

func has(t *testing.T, got []string, want string) {
	t.Helper()
	if !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, want) }) {
		t.Fatalf("no %q in %q", want, got)
	}
}

func lacks(t *testing.T, got []string, want string) {
	t.Helper()
	if slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, want) }) {
		t.Fatalf("%q in %q", want, got)
	}
}

const welcomeMsg = `{"edition":1,"limits":{},"packages":[{"id":"dev/g/hud","version":"1","manifest_sha256":"m","url":"https://g.example/p"}]}`

func TestTwoDisplaysShareOneSession(t *testing.T) {
	m, r := setup()
	a, b := &disp{}, &disp{}
	m.Up("w", "g.example", 4000)
	if err := m.Join("w", "1", a, gui); err != nil {
		t.Fatal(err)
	}
	has(t, a.take(), "open")
	if !slices.Contains(r.held, "GNext 1") || slices.Contains(r.held, "GNext.Package 1") {
		t.Fatalf("not advertised: %q", r.held)
	}
	_, local, record := m.FromGame("w", "GNext.Core.Welcome", []byte(welcomeMsg))
	if !local || record {
		t.Fatal("welcome", local, record)
	}
	has(t, a.take(), "GNext.Core.Welcome")
	has(t, r.take(), `GNext.Core.Client {"classes":["graphical"],"widgets":["radar"]}`)

	// the display's own Core.Client is not passed on
	if err := m.Send("w", "1", "GNext.Core.Client", json.RawMessage(`{"classes":["text"]}`)); err != nil {
		t.Fatal(err)
	}
	if got := r.take(); len(got) != 0 {
		t.Fatalf("sent %q", got)
	}

	sub := json.RawMessage(`{"subs":[{"pkg":"Space.Shields"}]}`)
	_ = m.Send("w", "1", "GNext.Subscribe", sub)
	has(t, r.take(), "GNext.Subscribe")
	m.FromGame("w", "GNext.Subscribed", []byte(`{"subs":[{"pkg":"Space.Shields","source":"client"}]}`))
	_, _, record = m.FromGame("w", "Space.Shields", []byte(`{"hp":5,"mp":2}`))
	if record {
		t.Fatal("subscribed data went to the scrollback too")
	}
	m.FromGame("w", "Space.Shields", []byte(`{"p":{"hp":7}}`))
	has(t, a.take(), `Space.Shields {"p":{"hp":7}}`)

	// a late display with other capabilities: the welcome, then the current document
	if err := m.Join("w", "2", b, term); err != nil {
		t.Fatal(err)
	}
	got := b.take()
	has(t, got, "open")
	has(t, got, "GNext.Core.Welcome")
	sent := r.take()
	has(t, sent, `GNext.Core.Client {"classes":["graphical","cell","text"]`)
	has(t, sent, `Core.Supports.Add ["GNext 1"]`) // a new welcome with what both can draw
	_ = m.Send("w", "2", "GNext.Subscribe", sub)
	got = b.take()
	has(t, got, "GNext.Subscribed")
	has(t, got, `Space.Shields {"hp":7,"mp":2}`)
	r.take()

	// commands of both with the same id: each reply goes to its sender with its own id
	cmd := json.RawMessage(`{"id":1,"cmd":"ship.jump","args":{}}`)
	_ = m.Send("w", "1", "GNext.Cmd", cmd)
	_ = m.Send("w", "2", "GNext.Cmd", cmd)
	_ = m.Send("w", LocalPort, "GNext.Cmd", cmd)
	sent = r.take()
	has(t, sent, `GNext.Cmd {"args":{},"cmd":"ship.jump","id":1}`)
	has(t, sent, `GNext.Cmd {"args":{},"cmd":"ship.jump","id":3}`)
	a.take()
	m.FromGame("w", "GNext.Cmd.Reply", []byte(`{"id":2,"ok":true}`))
	has(t, b.take(), `GNext.Cmd.Reply {"id":1,"ok":true}`)
	lacks(t, a.take(), "GNext.Cmd.Reply")
	own, local, _ := m.FromGame("w", "GNext.Cmd.Reply", []byte(`{"id":3,"ok":true}`))
	if !local || string(own) != `{"id":1,"ok":true}` {
		t.Fatal("local reply", local, string(own))
	}

	// running anywhere is running
	state := func(port, st string) {
		_ = m.Send("w", port, "GNext.Package.State", json.RawMessage(`{"id":"dev/g/hud","version":"1","state":"`+st+`"}`))
	}
	state("1", "running")
	has(t, r.take(), "GNext.Package.State")
	state("2", "refused")
	if got := r.take(); len(got) != 0 {
		t.Fatalf("refusal passed on: %q", got)
	}

	// one leaves: its subscription is still the other's; both leave: it ends
	m.Leave("w", "1")
	lacks(t, r.take(), "GNext.Unsubscribe")
	m.LeaveAll("2")
	has(t, r.take(), `GNext.Unsubscribe {"pkgs":["Space.Shields"]}`)
}

func TestWhatADisplayMaySend(t *testing.T) {
	m, r := setup()
	a := &disp{}
	m.Up("w", "g.example", 4000)
	_ = m.Join("w", "1", a, gui)
	m.FromGame("w", "GNext.Core.Welcome", []byte(welcomeMsg))
	r.take()
	for _, pkg := range []string{"Core.Supports.Set", "Char.Login.Credentials", "GNext.Core.Welcome", "GNext.Package.Offer"} {
		if err := m.Send("w", "1", pkg, json.RawMessage(`{}`)); err == nil {
			t.Errorf("%s passed", pkg)
		}
	}
	if err := m.Send("w", "9", "GNext.Cmd", json.RawMessage(`{"id":1}`)); err == nil {
		t.Error("a display that did not join sent")
	}
	for i := range CmdPerSecond + 5 {
		_ = m.Send("w", "1", "GNext.Cmd", json.RawMessage(`{"id":`+string(rune('1'+i%9))+`,"cmd":"a.b"}`))
	}
	if n := len(r.take()); n != CmdPerSecond {
		t.Errorf("%d commands passed", n)
	}
	has(t, a.got, "GNext.Cmd.Reply")
}

func TestFetchNamesAnOfferNeverAnAddress(t *testing.T) {
	m, _ := setup()
	m.Up("w", "g.example", 4000)
	_ = m.Join("w", "1", &disp{}, gui)
	m.FromGame("w", "GNext.Core.Welcome", []byte(welcomeMsg))
	o, err := m.Fetch("w", "1", "dev/g/hud", "1", "m")
	if err != nil || o.URL != "https://g.example/p" {
		t.Fatal(o, err)
	}
	for _, bad := range [][3]string{{"g/other", "1", "m"}, {"dev/g/hud", "2", "m"}, {"dev/g/hud", "1", "x"}} {
		if _, err := m.Fetch("w", "1", bad[0], bad[1], bad[2]); err == nil {
			t.Error("fetched", bad)
		}
	}
	if _, err := m.Fetch("w", "2", "dev/g/hud", "1", "m"); err == nil {
		t.Error("fetched for a display that did not join")
	}
}

func TestChunksReachALateDisplay(t *testing.T) {
	m, _ := setup()
	m.Up("w", "g.example", 4000)
	_ = m.Join("w", "1", &disp{}, gui)
	m.FromGame("w", "GNext.Core.Welcome", []byte(`{"edition":1,"limits":{}}`))
	m.FromGame("w", "GNext.Package.Offer", []byte(`{"id":"dev/g/in","version":"1","manifest_sha256":"m"}`))
	m.FromGame("w", "GNext.Package.Chunk", []byte(`{"id":"dev/g/in","version":"1","n":1,"of":1,"data":"aGk="}`))
	b := &disp{}
	_ = m.Join("w", "2", b, gui)
	has(t, b.got, "GNext.Package.Offer")
	has(t, b.got, "GNext.Package.Chunk")
	// the game's GMCP goes and comes back: displays start afresh
	b.take()
	m.Down("w", "off")
	m.Up("w", "g.example", 4000)
	if got := b.take(); len(got) != 2 || got[0] != "close" || got[1] != "open" {
		t.Fatalf("%q", got)
	}
}

// A relay's path must not be able to install or run anything.
func TestTheMuxImportsNoPresentationAndNoPackages(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "mux.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range f.Imports {
		for _, bad := range []string{"gplus", "mpkg", "gmcpkg", "/lang/"} {
			if strings.Contains(i.Path.Value, bad) {
				t.Error("imports", i.Path.Value)
			}
		}
	}
}

// A game that lost the relay's greeting is asked again while displays wait for its welcome.
func TestMissingWelcomeIsAskedAgain(t *testing.T) {
	m, r := setup()
	m.Up("w", "g.example", 4000)
	if err := m.Join("w", "1", &disp{}, gui); err != nil {
		t.Fatal(err)
	}
	r.take()
	m.Tick()
	r.now = r.now.Add(3 * time.Second)
	m.Tick()
	got := r.take()
	has(t, got, `Core.Supports.Remove ["GNext"]`)
	has(t, got, `Core.Supports.Add ["GNext 1"`)
	m.FromGame("w", "GNext.Core.Welcome", []byte(welcomeMsg))
	r.take()
	r.now = r.now.Add(time.Hour)
	m.Tick()
	lacks(t, r.take(), "Core.")
}

func TestDisplaysListen(t *testing.T) {
	r := &rec{now: time.Unix(1000, 0)}
	var gone []string
	m := New(Options{
		Send:       func(_, pkg string, b json.RawMessage) error { r.game = append(r.game, pkg+" "+string(b)); return nil },
		Supports:   func(_ string, e []string) bool { r.held = append(r.held, e...); return true },
		Unsupports: func(_ string, e []string) { gone = append(gone, e...) },
		Now:        func() time.Time { return r.now },
	})
	m.Up("w", "g.example", 4000)
	for _, id := range []string{"1", "2"} {
		if err := m.Join("w", id, &disp{}, gui); err != nil {
			t.Fatal(err)
		}
	}
	r.held, r.game = nil, nil
	say := func(id, names string) {
		t.Helper()
		if err := m.Send("w", id, "GNext.Relay.Listen", json.RawMessage(`{"names":[`+names+`]}`)); err != nil {
			t.Fatal(err)
		}
	}
	say("1", `"Space.Event.*","Core.Ping","Char.Login.*"`)
	say("2", `"Space.Event.*","Crew.Event.Hurt"`)
	if !slices.Equal(r.held, []string{"Space.Event 1", "Crew.Event.Hurt 1"}) || len(r.game) != 0 {
		t.Fatal(r.held, r.game)
	}
	m.Leave("w", "2")
	if !slices.Equal(gone, []string{"Crew.Event.Hurt 1"}) {
		t.Fatal(gone)
	}
	say("1", ``)
	if !slices.Equal(gone, []string{"Crew.Event.Hurt 1", "Space.Event 1"}) {
		t.Fatal(gone)
	}
}

// ADR 0009: a document is the message body, a patch is {"p":...}; only integrity wraps.
func TestLateDisplayGetsTheBareDocument(t *testing.T) {
	m, _ := setup()
	m.Up("w", "g.example", 4000)
	_ = m.Join("w", "1", &disp{}, gui)
	m.FromGame("w", "GNext.Core.Welcome", []byte(welcomeMsg))
	sub := json.RawMessage(`{"subs":[{"pkg":"Space.Shields"}]}`)
	_ = m.Send("w", "1", "GNext.Subscribe", sub)
	m.FromGame("w", "GNext.Subscribed", []byte(`{"subs":[{"pkg":"Space.Shields","source":"client"}]}`))
	m.FromGame("w", "Space.Shields", []byte(`{"forward":100,"aft":80}`))
	m.FromGame("w", "Space.Shields", []byte(`{"p":{"aft":75}}`))
	b := &disp{}
	_ = m.Join("w", "2", b, term)
	_ = m.Send("w", "2", "GNext.Subscribe", sub)
	has(t, b.take(), `Space.Shields {"aft":75,"forward":100}`)
}

func TestLateDisplayGetsTheWrapperWithIntegrity(t *testing.T) {
	m, _ := setup()
	m.Up("w", "g.example", 4000)
	_ = m.Join("w", "1", &disp{}, gui)
	m.FromGame("w", "GNext.Core.Welcome", []byte(`{"edition":1,"features":{"GNext.Integrity":1},"limits":{}}`))
	sub := json.RawMessage(`{"subs":[{"pkg":"Space.Shields"}]}`)
	_ = m.Send("w", "1", "GNext.Subscribe", sub)
	m.FromGame("w", "GNext.Subscribed", []byte(`{"subs":[{"pkg":"Space.Shields","source":"client"}]}`))
	m.FromGame("w", "Space.Shields", []byte(`{"q":4294967297,"f":{"forward":100}}`))
	m.FromGame("w", "Space.Shields", []byte(`{"q":4294967298,"p":{"forward":90}}`))
	b := &disp{}
	_ = m.Join("w", "2", b, term)
	_ = m.Send("w", "2", "GNext.Subscribe", sub)
	has(t, b.take(), `Space.Shields {"f":{"forward":90},"q":4294967298}`)
}

func TestDisplaysDoNotSubscribeOrdinaryPackages(t *testing.T) {
	m, r := setup()
	a := &disp{}
	m.Up("w", "g.example", 4000)
	_ = m.Join("w", "1", a, gui)
	m.FromGame("w", "GNext.Core.Welcome", []byte(welcomeMsg))
	r.take()
	a.take()
	_ = m.Send("w", "1", "GNext.Subscribe", json.RawMessage(`{"subs":[{"pkg":"Char.Vitals"},{"pkg":"Room.Info"}]}`))
	if got := r.take(); len(got) != 0 {
		t.Fatalf("an ordinary package was subscribed at the game: %q", got)
	}
	has(t, a.take(), `GNext.Subscribed {"subs":[{"err":"not_subscribable","ok":false,"pkg":"Char.Vitals","source":"client"}`)
}

func TestNeedsUnsupportedPartsOfEveryDisplay(t *testing.T) {
	m, r := setup()
	m.Up("w", "g.example", 4000)
	one, two := gui, term
	one.Unsupported = []string{"GNext.Frame", "GNext.Package.Upload", "GNext.Sound", "GNext.Bogus"}
	two.Unsupported = []string{"GNext.Frame", "GNext.Package.Upload"}
	_ = m.Join("w", "1", &disp{}, one)
	m.FromGame("w", "GNext.Core.Welcome", []byte(welcomeMsg))
	has(t, r.take(), `GNext.Core.Client {"classes":["graphical"],"unsupported":["GNext.Package.Upload","GNext.Frame","GNext.Sound"],"widgets":["radar"]}`)
	_ = m.Join("w", "2", &disp{}, two) // a part is lacking only when every display lacks it
	has(t, r.take(), `GNext.Core.Client {"classes":["graphical","cell","text"],"unsupported":["GNext.Package.Upload","GNext.Frame"],"widgets":["radar"]}`)
	m.Leave("w", "2")
	has(t, r.take(), `GNext.Core.Client {"classes":["graphical"],"unsupported":["GNext.Package.Upload","GNext.Frame","GNext.Sound"]`)
}

// ADR 0007: names under GNext.Relay. never reach a game, and are not taken from one.
func TestRelayNamesNeverReachAGameNorComeFromOne(t *testing.T) {
	m, r := setup()
	a := &disp{}
	m.Up("w", "g.example", 4000)
	_ = m.Join("w", "1", a, gui)
	m.FromGame("w", "GNext.Core.Welcome", []byte(welcomeMsg))
	r.take()
	a.take()
	// from the relay's own client: dropped
	for _, pkg := range []string{"GNext.Relay.Listen", "GNext.Relay.Anything", "gnext.relay.listen"} {
		if err := m.Send("w", LocalPort, pkg, json.RawMessage(`{"names":["Space.Event.*"]}`)); err != nil {
			t.Fatalf("%s: %v", pkg, err)
		}
	}
	// from a display: Listen is the relay's, any other is refused
	if err := m.Send("w", "1", "GNext.Relay.Other", json.RawMessage(`{}`)); err == nil {
		t.Error("a display's unknown relay message passed")
	}
	if got := r.take(); len(got) != 0 {
		t.Fatalf("a relay name reached the game: %q", got)
	}
	// from the game: ignored, to nobody
	for _, pkg := range []string{"GNext.Relay.Listen", "GNext.Relay.Whatever"} {
		data, local, record := m.FromGame("w", pkg, []byte(`{"names":[]}`))
		if data != nil || local || record {
			t.Errorf("%s from a game was taken: %q %v %v", pkg, data, local, record)
		}
	}
	if got := a.take(); len(got) != 0 {
		t.Fatalf("a display was handed a relay name from a game: %q", got)
	}
}

// ADR 0015: a server may report an upload stored; a display never says it.
func TestStoredIsAServersStateOnly(t *testing.T) {
	m, r := setup()
	a, b := &disp{}, &disp{}
	m.Up("w", "g.example", 4000)
	_ = m.Join("w", "1", a, gui)
	_ = m.Join("w", "2", b, term)
	m.FromGame("w", "GNext.Core.Welcome", []byte(welcomeMsg))
	r.take()
	a.take()
	b.take()
	m.FromGame("w", "GNext.Package.State", []byte(`{"id":"dev/me/pack","version":"1","state":"stored"}`))
	has(t, a.take(), `GNext.Package.State {"id":"dev/me/pack","version":"1","state":"stored"}`)
	has(t, b.take(), `GNext.Package.State {"id":"dev/me/pack","version":"1","state":"stored"}`)
	if err := m.Send("w", "1", "GNext.Package.State", json.RawMessage(`{"id":"dev/me/pack","version":"1","state":"stored"}`)); err == nil {
		t.Error("a display reported stored")
	}
	if got := r.take(); len(got) != 0 {
		t.Fatalf("sent %q", got)
	}
}
