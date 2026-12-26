// SPDX-License-Identifier: GPL-3.0-or-later

// Package gplustest runs a GMCP+ package end to end: a game offers it over GNext, the player
// agrees, it is installed and run, and its layouts are drawn from the game's data.
package gplustest

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/lang/lua/mudlet"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

type host struct{ logs []string }

func (h *host) Echo(string, []proto.Span)             {}
func (h *host) Notify(string, string)                 {}
func (h *host) Log(_ lua.LogLevel, p, text string)    { h.logs = append(h.logs, p+": "+text) }
func (h *host) Send(string, string) error             { return nil }
func (h *host) WorldName(w string) string             { return w }
func (h *host) Schedule(time.Duration, func()) func() { return func() {} }
func (h *host) ReadScript(string) ([]byte, error)     { return nil, os.ErrNotExist }
func (h *host) ListScripts() ([]string, error)        { return nil, nil }
func (h *host) RunTF(string, string) error            { return errors.New("no TF") }

type game struct{ sent []string }

func (g *game) SendGMCP(_ string, payload []byte) error {
	g.sent = append(g.sent, string(payload))
	return nil
}

func (g *game) got(name string) (out []string) {
	for _, s := range g.sent {
		n, body, _ := strings.Cut(s, " ")
		if n == name {
			out = append(out, body)
		}
	}
	return out
}

type asker struct {
	asked []mpkg.Consent
	yes   bool
}

func (a *asker) Confirm(c mpkg.Consent, answer func(bool)) {
	a.asked = append(a.asked, c)
	answer(a.yes)
}

const main = `local start_api
function raise(action) return start_api:textport(action) end
function title(data) return "Hull " .. tostring((data["Char.Vitals"] or {}).hp or "?") end
function start(api)
  start_api = api
  api:log("info", "textport at start " .. tostring(api:textport("expand")))
  api:publish("Mine", { greeting = "hello" })
  api:on("data", "Mine", function(doc) api:log("info", "mine " .. doc.greeting) end)
  api:publish("Mine", { greeting = "again" })
  api:on("gmcp", "Space.Event.*", function(body, name)
    api:log("info", "heard " .. name .. " " .. tostring(body and body.strength))
  end)
  api:log("info", "undeclared " .. tostring(pcall(function() api:on("gmcp", "Crew.Event.Hurt", function() end) end)))
end
`

func release(t *testing.T, key gmcpkg.Key) (archive []byte, manifestSHA string) {
	t.Helper()
	dir := source(t)
	b, err := gmcpkg.Pack(dir, key, nil, time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC))
	return opened(t, b, err)
}

func source(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"mudpackage.json": `{"format":1,"id":"mu/game/hud","kind":"world","version":"1.0.0","title":"HUD","scope":"world",
		  "targets":[{"platform":"gnext","versions":"1","features":["gnext-api-1","GNext.Layout"],"sandbox":"enforced"}],
		  "entries":[{"lang":"lua","file":"main.lua","priority":1}],"profiles":{"gmcp-plus":{"file":"gmcp.xml"}}}`,
		"main.lua": main,
		"gmcp.xml": `<gmcp format="1"><subscribe pkg="Char.Vitals"/><listen name="Space.Event.*"/><routes><route kind="room" view="hud"/></routes>
		  <views><view name="hud" reads="Char.Vitals"><layout file="hud.layout.xml" requires=""/></view></views></gmcp>`,
		"hud.layout.xml": `<layout format="1" id="hud" version="1"><screen id="hud">
		  <label id="title" text="{fn:title}"/><label id="mine" text="{@Mine:greeting}"/><label id="nofn" text="{fn:absent}"/>
		  <button id="go" text="Go"><on event="click" cmd="hud.go" args='{"hp":"{@Char.Vitals:hp}"}'/></button>
		  <hologram id="h"/><textport/></screen></layout>`,
	}
	for n, s := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func opened(t *testing.T, b []byte, err error) ([]byte, string) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	p, err := gmcpkg.Open(b)
	if err != nil {
		t.Fatal(err)
	}
	if p.Manifest.Profiles["gmcp-plus"].File != "gmcp.json" || p.Files["hud.layout.json"] == nil || p.Files["gmcp.xml"] != nil {
		t.Fatal("packing did not compile", p.Manifest.Files)
	}
	return b, p.SHA
}

// noJS takes a JavaScript package and runs nothing: the client has the language, and the tests
// that run such a package load it in the headless engine.
type noJS struct{ mpkg.Target }

func (noJS) LoadWPK(mpkg.Record, []byte) error { return nil }
func (noJS) Unload(mpkg.Record, bool)          {}
func (noJS) Owned(string) map[string]int       { return nil }

type rig struct {
	g      *gmcp.State
	gn     *gnext.Client
	game   *game
	client *gplus.Client
	asker  *asker
	lua    *host
	shown  []string
	data   string
	pm     *mpkg.Manager
}

func newRig(t *testing.T, yes bool, policy perm.PushPolicy) *rig {
	t.Helper()
	return newRigIn(t, t.TempDir(), yes, policy)
}

// newRigIn is newRig over a data folder that is set up already.
func newRigIn(t *testing.T, data string, yes bool, policy perm.PushPolicy) *rig {
	t.Helper()
	r := &rig{game: &game{}, asker: &asker{yes: yes}, lua: &host{}, data: data}
	r.g = gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: r.game})
	caps := gplus.Caps{Client: "test", Classes: []string{"cell"}, Colour: "truecolor", Cols: 100}
	r.gn = gnext.New(r.g, gplus.GNextOptions(caps, gnext.Options{}))
	var rt *lua.Runtime
	pm := mpkg.NewManager(mpkg.Options{DataDir: r.data, Asker: r.asker,
		Target: func(string) mpkg.Target { return mudlet.TargetFor(rt) },
		JS:     func(string) mpkg.Target { return noJS{} }})
	r.pm = pm
	r.client = gplus.NewClient(gplus.ClientOptions{Engine: gplus.Options{Caps: caps, DataDir: r.data}, GNext: r.gn, GMCP: r.g,
		Packages: pm, Policy: func(string) perm.PushPolicy { return policy },
		Show: func(_, text string) { r.shown = append(r.shown, text) }})
	rt = lua.New(r.lua, lua.Options{GNext: &lua.GNextBinding{Client: r.gn, Session: r.client.SessionOf}})
	t.Cleanup(rt.Close)
	windows, err := wm.New(wm.Options{Trees: ui.NewTrees(ui.Options{}), Session: "w"})
	if err != nil {
		t.Fatal(err)
	}
	rt.SetWM(func(string) *wm.WM { return windows })
	if _, err := r.client.Attach("s1", "w", "mud.example.org", 4000); err != nil {
		t.Fatal(err)
	}
	if err := r.gn.Attach("s1"); err != nil {
		t.Fatal(err)
	}
	if err := r.g.Enable("s1"); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) feed(t *testing.T, name string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.g.Feed("s1", []byte(name+" "+string(b))); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) welcome(t *testing.T, offers []any) {
	t.Helper()
	r.feed(t, "GNext.Core.Welcome", map[string]any{"edition": 1, "limits": map[string]any{}, "packages": offers})
}

func deliver(t *testing.T, r *rig, archive []byte, sha string) {
	t.Helper()
	r.welcome(t, []any{map[string]any{"id": "mu/game/hud", "version": "1.0.0", "manifest_sha256": sha, "size": len(archive),
		"sha256": gmcpkg.Hash(archive)}})
	half := len(archive) / 2
	for i, part := range [][]byte{archive[:half], archive[half:]} {
		r.feed(t, "GNext.Package.Chunk", map[string]any{"id": "mu/game/hud", "version": "1.0.0", "n": i + 1, "of": 2,
			"data": base64.StdEncoding.EncodeToString(part)})
	}
}

func text(m *gplus.Model, id string) any {
	for _, s := range m.Screens {
		for _, n := range s.Nodes {
			if n.ID == id {
				return n.Props["text"]
			}
		}
	}
	return nil
}

func TestOfferRunAndDraw(t *testing.T) {
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	archive, sha := release(t, key)
	r := newRig(t, true, perm.PushAsk)
	deliver(t, r, archive, sha)
	if len(r.asker.asked) != 2 || r.asker.asked[0].Question != mpkg.QuestionTrustGame || !r.asker.asked[1].Offer {
		t.Fatalf("questions %+v\n%v\n%v\n%v", r.asker.asked, r.game.sent, r.shown, r.lua.logs)
	}
	state := r.game.got("GNext.Package.State")
	if len(state) != 1 || !strings.Contains(state[0], `"state":"running"`) {
		t.Fatal(state, r.shown, r.lua.logs)
	}
	if add := strings.Join(r.game.got("Core.Supports.Add"), " "); !strings.Contains(add, `"Space.Event 1"`) {
		t.Fatal("the listened name is not asked for:", r.game.sent)
	}
	r.feed(t, "Space.Event.Hit", map[string]any{"strength": 2, "notice": "The hull is struck."})
	if _, err := r.g.Feed("s1", []byte("Space.Event.Alarm")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"heard Space.Event.Hit 2", "heard Space.Event.Alarm nil", "undeclared false"} {
		if !slices.ContainsFunc(r.lua.logs, func(s string) bool { return strings.Contains(s, want) }) {
			t.Fatal("missing", want, r.lua.logs)
		}
	}
	subs := strings.Join(r.game.got("GNext.Subscribe"), " ")
	if strings.Contains(subs, "Player.Place") || strings.Contains(subs, "Char.Vitals") {
		t.Fatal("Player.Place is pushed and Char.Vitals is another specification's: neither is subscribed:", subs)
	}
	if add := strings.Join(r.game.got("Core.Supports.Add"), " "); !strings.Contains(add, `"Char.Vitals 1"`) {
		t.Fatal("the package the layout reads is not asked for with Core.Supports:", r.game.sent)
	}
	r.feed(t, "Player.Place", map[string]any{"places": []any{map[string]any{"kind": "room", "id": "bar"}}})
	r.feed(t, "Char.Vitals", map[string]any{"hp": 40}) // an ordinary package: the whole document, as plain GMCP
	w, _ := r.client.World("s1")
	m := w.Model()
	if m.Presentation != gplus.Immersive || m.Textport.Supplied {
		t.Fatal(m.Presentation, m.Textport)
	}
	if got := text(m, "main/title"); got != "Hull 40" {
		t.Fatal("function:", got, r.lua.logs)
	}
	if got := text(m, "main/mine"); got != "again" {
		t.Fatal("publish:", got, r.lua.logs)
	}
	if !slices.ContainsFunc(r.lua.logs, func(s string) bool { return strings.Contains(s, "mine again") }) {
		t.Fatal("local listener", r.lua.logs)
	}
	reports := strings.Join(r.game.got("GNext.Support.Report"), " ")
	for _, want := range []string{`"name":"hologram","reason":"unsupported_widget"`, `"name":"absent","reason":"missing_function"`, `"package":"mu/game/hud"`} {
		if !strings.Contains(reports, want) {
			t.Error("no report", want, reports)
		}
	}
	if err := w.Activate(gplus.Event{Target: "main/go", Event: "click"}); err != nil {
		t.Fatal(err)
	}
	cmd := r.game.got("GNext.Cmd")
	if len(cmd) != 1 || !strings.Contains(cmd[0], `"cmd":"hud.go"`) || !strings.Contains(cmd[0], `"hp":40`) || slices.Contains(r.shown, "> go 40") {
		t.Fatal(cmd, r.shown)
	}
	// installed already: a new connection runs it without asking and without chunks
	n := len(r.asker.asked)
	r.client.Detach("s1")
	r.gn.Detach("s1")
	r.g.Disable("s1")
	if _, err := r.client.Attach("s1", "w", "mud.example.org", 4000); err != nil {
		t.Fatal(err)
	}
	_ = r.gn.Attach("s1")
	_ = r.g.Enable("s1")
	r.welcome(t, []any{map[string]any{"id": "mu/game/hud", "version": "1.0.0", "manifest_sha256": sha}})
	w, _ = r.client.World("s1")
	if len(r.asker.asked) != n || !slices.Equal(w.Packages(), []string{"mu/game/hud"}) {
		t.Fatal("again", len(r.asker.asked), w.Packages(), r.shown)
	}
}

func TestOfferRefusedAndHostile(t *testing.T) {
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	archive, sha := release(t, key)
	for name, c := range map[string]struct {
		yes    bool
		policy perm.PushPolicy
		change func([]byte) []byte
		sha    string
		want   string
	}{
		"declined":    {false, perm.PushAsk, nil, sha, `"refused"`},
		"never":       {true, perm.PushNever, nil, sha, `"refused"`},
		"wrong bytes": {true, perm.PushAsk, func(b []byte) []byte { b = slices.Clone(b); b[len(b)/3] ^= 1; return b }, sha, `"refused"`},
		"wrong id":    {true, perm.PushAsk, nil, strings.Repeat("0", 64), `"refused"`},
	} {
		r := newRig(t, c.yes, c.policy)
		b := archive
		if c.change != nil {
			b = c.change(archive)
		}
		deliver(t, r, b, c.sha)
		state := strings.Join(r.game.got("GNext.Package.State"), " ")
		w, _ := r.client.World("s1")
		if !strings.Contains(state, c.want) || len(w.Packages()) != 0 {
			t.Errorf("%s: %s %v", name, state, w.Packages())
		}
	}
	// bad chunks and offers do nothing
	r := newRig(t, true, perm.PushAsk)
	r.welcome(t, []any{map[string]any{"id": "dev/x/y", "version": "1.0.0", "manifest_sha256": sha}, map[string]any{"id": ""},
		map[string]any{"id": "dev/x/z", "version": "1.0.0", "manifest_sha256": sha, "url": "http://elsewhere.invalid/a.mudcpk"}})
	for _, m := range []map[string]any{
		{"id": "dev/x/y", "version": "1.0.0", "n": 5, "of": 2, "data": "aaaa"},
		{"id": "dev/x/y", "version": "1.0.0", "n": 1, "of": 1 << 30, "data": "aaaa"},
		{"id": "dev/x/y", "version": "1.0.0", "n": 1, "of": 2, "data": base64.StdEncoding.EncodeToString(make([]byte, 200<<10))},
		{"id": "nobody", "version": "1", "n": 1, "of": 1, "data": "aaaa"},
	} {
		r.feed(t, "GNext.Package.Chunk", m)
	}
	r.feed(t, "GNext.Package.Offer", "nonsense")
	w, _ := r.client.World("s1")
	if len(w.Packages()) != 0 || len(r.asker.asked) != 0 {
		t.Fatal(w.Packages(), r.asker.asked)
	}
	if got := fmt.Sprint(r.game.got("GNext.Package.State")); !strings.Contains(got, `"dev/x/z"`) {
		t.Fatal(got)
	}
}

// A game cannot switch on a package of the player's own library by naming it in an offer.
func TestOfferDoesNotEnableLibraryPackages(t *testing.T) {
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	archive, sha := release(t, key)
	file := filepath.Join(t.TempDir(), "hud.mudcpk")
	if err := os.WriteFile(file, archive, 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRig(t, true, perm.PushAsk)
	var failed error
	r.pm.Install(mpkg.Request{World: "w", Arg: file, LibraryOnly: true}, func(_ string, err error) { failed = err })
	if failed != nil || len(r.pm.Running("w")) != 0 {
		t.Fatal(failed, r.pm.Running("w"))
	}
	r.asker.asked, r.asker.yes = nil, false
	r.welcome(t, []any{map[string]any{"id": "mu/game/hud", "version": "1.0.0", "manifest_sha256": sha, "size": len(archive),
		"url": "https://mud.example.org/none.mudcpk"}})
	w, _ := r.client.World("s1")
	if len(r.pm.Running("w")) != 0 || len(w.Packages()) != 0 {
		t.Fatal("it was switched on without a yes", r.pm.Running("w"), w.Packages(), r.shown)
	}
}

// A package's script raises the player's text pane through gnext:textport.
func TestScriptTextport(t *testing.T) {
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	archive, sha := release(t, key)
	r := newRig(t, true, perm.PushAsk)
	deliver(t, r, archive, sha)
	w, _ := r.client.World("s1")
	if _, err := r.pm.CallExport("w", "mu/game/hud", "raise", []any{"expand"}); err != nil {
		t.Fatal(err, r.lua.logs)
	}
	if !w.Raised() {
		t.Fatal("not raised", r.lua.logs)
	}
}

// A package whose code does not run says so, once, with what is missing.
func TestUnsignedPackageSaysItsCodeDoesNotRun(t *testing.T) {
	b, err := gmcpkg.Build(source(t), gmcpkg.BuildOptions{})
	archive, sha := opened(t, b, err)
	r := newRig(t, true, perm.PushAsk)
	deliver(t, r, archive, sha)
	r.welcome(t, nil)
	w, _ := r.client.World("s1")
	said := 0
	for _, s := range r.shown {
		if strings.Contains(s, "mu/game/hud") && strings.Contains(s, "scripts do not run") && strings.Contains(s, "signed copy") {
			said++
		}
	}
	if len(w.Packages()) != 1 || said != 1 {
		t.Fatalf("presented %v, shown %q, state %v", w.Packages(), r.shown, r.game.got("GNext.Package.State"))
	}
}

// What an installed package listens for is in the first greeting, before any welcome.
func TestListenFromTheFirstGreeting(t *testing.T) {
	key, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	archive, sha := release(t, key)
	first := newRig(t, true, perm.PushAsk)
	deliver(t, first, archive, sha)

	r := newRigIn(t, first.data, true, perm.PushAsk) // installed already
	if set := r.game.got("Core.Supports.Set"); len(set) != 1 || !strings.Contains(set[0], `"Space.Event 1"`) || !strings.Contains(set[0], `"GNext 1"`) {
		t.Fatal("first greeting:", r.game.sent)
	}
}

// A package no longer presented takes what it listened for with it.
func TestListenWithdrawn(t *testing.T) {
	g := &game{}
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: g})
	caps := gplus.Caps{Client: "test", Classes: []string{"cell"}, Colour: "truecolor", Cols: 100}
	gn := gnext.New(gm, gplus.GNextOptions(caps, gnext.Options{}))
	c := gplus.NewClient(gplus.ClientOptions{Engine: gplus.Options{Caps: caps, DataDir: t.TempDir()}, GNext: gn, GMCP: gm})
	w, err := c.Attach("s1", "w", "mud.example.org", 4000)
	if err != nil {
		t.Fatal(err)
	}
	if err := gm.Enable("s1"); err != nil {
		t.Fatal(err)
	}
	if err := w.AddPackage(gplus.PackageSpec{ID: "mu/game/hud", Version: "1.0.0", Dir: source(t), Profile: "gmcp.xml"}); err != nil {
		t.Fatal(err)
	}
	if add := strings.Join(g.got("Core.Supports.Add"), " "); !strings.Contains(add, `"Space.Event 1"`) {
		t.Fatal("not asked for:", g.sent)
	}
	w.RemovePackage("mu/game/hud")
	if gone := strings.Join(g.got("Core.Supports.Remove"), " "); !strings.Contains(gone, `"Space.Event"`) {
		t.Fatal("not withdrawn:", g.sent)
	}
}

// ADR 0017: Player.Place is pushed by the server, so the client never subscribes to it.
func TestPlacesAreNeverSubscribed(t *testing.T) {
	r := newRig(t, true, perm.PushAsk)
	r.feed(t, "GNext.Core.Welcome", map[string]any{"edition": 1, "limits": map[string]any{}})
	if got := r.game.got("GNext.Subscribe"); len(got) != 0 {
		t.Fatalf("subscribed: %v", got)
	}
}
