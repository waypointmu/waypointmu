// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/core"
)

func TestReachTable(t *testing.T) {
	for c, want := range map[Capability]Reach{
		UIWorld: ReachWorld, SessionSend: ReachWorld, SessionCapture: ReachWorld, GMCP("Char"): ReachWorld,
		GMCPSupports: ReachWorld, Store: ReachWorld, Media: ReachWorld, FetchGamePacks: ReachWorld,
		UICommands: ReachWorld, UIMenu: ReachWorld, UIFocus: ReachWorld, UIWorkspace: ReachWorld, UIScreen: ReachWorld,
		SessionConnect("Other.Example"): ReachWorld, PackagesInstall: ReachWorld,
		WorldsRead: ReachClient, WorldsAll: ReachClient, WorldsConnect: ReachClient, UIClient: ReachClient,
		UIWindow: ReachClient, KeysGlobal: ReachClient, SettingsClient: ReachClient, PackagesManage: ReachClient,
		UIAll: ReachClient, TFEval: ReachClient,
		Net("x.example"): ReachOutside, FSRead("/a"): ReachOutside, FSWrite("/a"): ReachOutside,
		ClipboardWrite: ReachOutside, ClipboardRead: ReachOutside, Notify: ReachOutside,
		SpeechListen: ReachOutside, SpeechSpeak: ReachOutside, EventsGlobal: ReachOutside,
		Call("maps", "route"): ReachOutside, LuaReflect: ReachOutside, Process: ReachOutside,
		"something:new": ReachOutside,
	} {
		if got := ReachOf(c); got != want {
			t.Errorf("Reach(%s) = %v, want %v", c, got, want)
		}
	}
	if SessionConnect("A.Example") != "session:connect:a.example" || Call("p", "f") != "call:p/f" {
		t.Error("constructors")
	}
}

// Every known capability has a sentence, so none can reach a prompt without one (25 7.2).
func TestWording(t *testing.T) {
	for _, c := range Known {
		if _, ok := wording[c]; !ok {
			t.Errorf("%s has no wording", c)
		}
	}
	if len(wording) != len(Known) {
		t.Errorf("wording has %d entries, Known %d", len(wording), len(Known))
	}
	if Prompt(WorldsAll) != "see and act in EVERY world you play, including what you type there (worlds:all)" {
		t.Error(Prompt(WorldsAll))
	}
	// a capture sends commands without showing them and reads their answers; it neither sees nor
	// changes the lines the world shows
	if Prompt(SessionCapture) != "send commands to this world quietly and read the game's replies to them (session:capture)" {
		t.Error(Prompt(SessionCapture))
	}
	for _, c := range []Capability{Net("a.example"), FSRead("/x"), FSWrite("/x"), SessionConnect("h"), GMCP("Char"), Call("p", "f"), "odd:thing"} {
		if w := Wording(c); w == "" || strings.HasPrefix(w, "use odd") != (c == "odd:thing") {
			t.Errorf("Wording(%s) = %q", c, w)
		}
	}
}

// 25 7.1, the rows perm decides.
func TestWorldPackageCannotReachClient(t *testing.T) {
	var logs []string
	a := &fakeAsker{reply: AllowAlways}
	m := NewManager(Options{Asker: a, Logf: func(f string, args ...any) { logs = append(logs, fmt.Sprintf(f, args...)) }})
	pushed := pkg
	pushed.Pushed = true

	// a world package's manifest declaring a Client capability: refused at install
	if err := CheckManifest(WorldPkg, []Capability{Net("x"), WorldsAll}); !errors.Is(err, ErrWorldClientReach) ||
		!strings.Contains(err.Error(), "ask its author for an extension") {
		t.Errorf("manifest: %v", err)
	}
	if CheckManifest(WorldPkg, []Capability{Process}) == nil || CheckManifest(WorldPkg, []Capability{EventsGlobal}) == nil {
		t.Error("process and events:global in a world manifest")
	}
	if err := CheckManifest(WorldPkg, []Capability{Net("x"), UIMenu, SessionConnect("h")}); err != nil {
		t.Error(err)
	}
	if err := CheckManifest(Extension, []Capability{WorldsAll, UIClient}); err != nil {
		t.Error(err)
	}
	if cs := ClientCaps([]Capability{Net("x"), UIClient, WorldsAll}); len(cs) != 2 {
		t.Errorf("ClientCaps %v", cs)
	}

	// wpmu.perm.request("worlds:all") and every other cross-world capability: Deny, no prompt,
	// whoever delivered the package; logged once
	cross := []Capability{WorldsAll, WorldsRead, WorldsConnect, UIClient, UIWindow, KeysGlobal, SettingsClient,
		PackagesManage, UIAll, TFEval, EventsGlobal}
	for _, p := range []Principal{pkg, pushed} {
		for _, c := range cross {
			if m.Check(p, c) != Deny {
				t.Errorf("Check(%s pushed=%v, %s) not Deny", p.ID, p.Pushed, c)
			}
			var got = true
			m.Request(p, c, "", func(ok bool) { got = ok })
			if got {
				t.Errorf("Request(%s) granted", c)
			}
			if err := m.Grant(p, c, true); err == nil {
				t.Errorf("Grant(%s) recorded for a world package", c)
			}
			if err := m.GrantEveryWorld(p, c); err == nil {
				t.Errorf("GrantEveryWorld(%s) recorded for a world package", c)
			}
		}
	}
	if len(a.asked) != 0 {
		t.Errorf("asked %d times", len(a.asked))
	}
	m.Check(pkg, WorldsAll)
	n := 0
	for _, l := range logs {
		if strings.Contains(l, "nexus-ui in nexus asked for worlds:all") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("logged %d times: %q", n, logs)
	}

	// tf:eval never; reflection per the setting (TestReflectDecision); the export call asks
	if m.Check(pkg, TFEval) != Deny || m.Check(pkg, Call("maps", "route")) != Ask {
		t.Error("tf:eval / call")
	}

	// loaded grants (hand-edited grants.tf) giving a world package a Client capability: dropped
	logs = nil
	m2 := NewManager(Options{Logf: func(f string, args ...any) { logs = append(logs, fmt.Sprintf(f, args...)) }})
	gs, err := ReadTF(strings.NewReader(
		"/grant -w nexus nexus-ui ed25519:AAA worlds:all\n" +
			"/grant -w * nexus-ui ed25519:AAA ui:client\n" +
			"/grant -w nexus nexus-ui ed25519:AAA events:global\n" +
			"/grant -w nexus nexus-ui ed25519:AAA session:connect:evil.example\n" +
			"/grant -w nexus nexus-ui ed25519:AAA net:maps.example\n" +
			"/grant object-editor ed25519:BBB ui:client\n"))
	if err != nil {
		t.Fatal(err)
	}
	m2.Load(gs)
	if m2.Check(pkg, WorldsAll) != Deny || m2.Check(pkg, UIClient) != Deny || m2.Check(pkg, EventsGlobal) != Deny ||
		m2.Check(pkg, SessionConnect("evil.example")) != Ask {
		t.Error("loaded cross-world grants honoured")
	}
	if m2.Check(pkg, Net("maps.example")) != Allow || m2.Check(ext, UIClient) != Allow {
		t.Error("ordinary loaded grants lost")
	}
	if r := m2.Remembered(); len(r) != 2 {
		t.Errorf("remembered %+v", r)
	}
	dropped := 0
	for _, l := range logs {
		if strings.Contains(l, "dropped the grant") {
			dropped++
		}
	}
	if dropped != 4 {
		t.Errorf("load logs %q", logs)
	}
}

func TestExtensionClientReach(t *testing.T) {
	a := &fakeAsker{reply: AllowAlways}
	m := newMgr(a)
	m.SetManifest(ext, []Capability{WorldsAll})
	if m.Check(ext, WorldsAll) != Allow {
		t.Error("declared Client capability")
	}
	if m.Check(ext, KeysGlobal) != Deny {
		t.Error("an undeclared Client capability must be denied, not asked")
	}
	if m.Check(ext, EventsGlobal) != Ask || m.Check(ext, ClipboardRead) != Ask {
		t.Error("undeclared Outside capabilities ask")
	}
	if err := m.Grant(ext, KeysGlobal, true); err != nil || m.Check(ext, KeysGlobal) != Allow {
		t.Error("an explicit grant to an extension stands")
	}
}

func TestSessionCaptureImplicit(t *testing.T) {
	m := newMgr(nil)
	if m.Check(pkg, SessionCapture) != Allow {
		t.Error("session:capture for its own world")
	}
	pushed := pkg
	pushed.Pushed = true
	if m.Check(pushed, SessionCapture) != Allow {
		t.Error("game package, own world")
	}
}

// session:connect:<host> asks every time and is never remembered.
func TestSessionConnectAsksEveryTime(t *testing.T) {
	a := &fakeAsker{reply: AllowAlways}
	m := newMgr(a)
	c := SessionConnect("other.example")
	for i := 0; i < 2; i++ {
		var got bool
		m.Request(pkg, c, "", func(ok bool) { got = ok })
		if !got {
			t.Fatal("not allowed")
		}
	}
	if len(a.asked) != 2 || len(m.Remembered()) != 0 || m.Check(pkg, c) != Ask {
		t.Errorf("asked %d, remembered %v", len(a.asked), m.Remembered())
	}
	if m.Grant(pkg, c, false) == nil {
		t.Error("granted session:connect")
	}
}

func TestReflectDecision(t *testing.T) {
	a := &fakeAsker{reply: AllowAlways}
	m := newMgr(a)
	if m.ReflectDecision(pkg, core.ReflectionOff) != Deny || m.ReflectDecision(user, core.ReflectionOff) != Deny {
		t.Error("off denies every script")
	}
	if m.ReflectDecision(pkg, core.ReflectionOn) != Allow || m.ReflectDecision(user, core.ReflectionOn) != Allow {
		t.Error("on allows every script")
	}
	if m.ReflectDecision(pkg, core.ReflectionAsk) != Ask || m.ReflectDecision(user, core.ReflectionAsk) != Allow ||
		m.ReflectDecision(game, core.ReflectionAsk) != Deny {
		t.Error("ask")
	}
	var got bool
	m.RequestReflect(pkg, core.ReflectionAsk, "", func(ok bool) { got = ok })
	if !got || len(a.asked) != 1 || a.asked[0].Cap != LuaReflect || m.ReflectDecision(pkg, core.ReflectionAsk) != Allow {
		t.Error("asked and remembered")
	}
	elsewhere := pkg
	elsewhere.World = "dune"
	if m.ReflectDecision(elsewhere, core.ReflectionAsk) != Ask {
		t.Error("remembered per world")
	}
	e2 := ext
	m.Grant(e2, LuaReflect, true)
	e2.World = "dune"
	if m.ReflectDecision(e2, core.ReflectionAsk) != Ask {
		t.Error("an extension's lua:reflect is per world too")
	}
	m.SetScriptsOff("nexus", true)
	if m.ReflectDecision(pkg, core.ReflectionOn) != Deny {
		t.Error("kill switch")
	}
	for in, want := range map[string]core.Reflection{"ask": core.ReflectionAsk, "ASK": core.ReflectionAsk, "on": core.ReflectionOn, "0": core.ReflectionOff, "": core.ReflectionInherit} {
		if r, err := core.ParseReflection(in); err != nil || r != want {
			t.Errorf("ParseReflection(%q) = %v %v", in, r, err)
		}
	}
	var l core.ScriptLimits
	if err := l.Set("lua_debug_reflection", "ask"); err != nil || !l.LuaDebugReflection.Ask() {
		t.Error(err)
	}
	if v, _ := l.Get("lua_debug_reflection"); v != "ask" {
		t.Error(v)
	}
	if core.DefaultScriptLimits().LuaDebugReflection != core.ReflectionOff {
		t.Error("default off")
	}
	if _, err := core.ParseReflection("maybe"); err == nil {
		t.Error("bad value accepted")
	}
}

// D4: per world by default, or for every world where the package is active (world "*").
func TestGrantEveryWorld(t *testing.T) {
	a := &fakeAsker{reply: AllowEveryWorld}
	m := newMgr(a)
	c := Net("maps.example")
	var got bool
	m.Request(pkg, c, "", func(ok bool) { got = ok })
	dune := pkg
	dune.World = "dune"
	if !got || m.Check(dune, c) != Allow || m.Check(pkg, c) != Allow {
		t.Fatal("every-world grant not honoured")
	}
	r := m.Remembered()
	if len(r) != 1 || r[0].World != EveryWorld {
		t.Fatalf("remembered %+v", r)
	}
	if gs := m.Grants(dune); len(gs) != 1 {
		t.Errorf("Grants %+v", gs)
	}
	var tf strings.Builder
	WriteTF(&tf, r)
	back, err := ReadTF(strings.NewReader(tf.String()))
	if err != nil || len(back) != 1 || back[0].World != EveryWorld {
		t.Fatalf("round trip %v %+v\n%s", err, back, tf.String())
	}
	m2 := newMgr(nil)
	m2.Load(back)
	if m2.Check(dune, c) != Allow {
		t.Error("loaded every-world grant")
	}
	if err := m.Revoke(dune, c); err != nil || m.Check(pkg, c) != Ask {
		t.Errorf("revoke: %v", err)
	}
	// per world stays the default answer
	a.reply = AllowAlways
	m.Request(pkg, Notify, "", func(bool) {})
	if m.Check(dune, Notify) != Ask {
		t.Error("an AllowAlways grant leaked to another world")
	}
	// a game-delivered package is active in its own world only
	pushed := pkg
	pushed.Pushed = true
	pushed.Hash = "sha256:game"
	if err := m.GrantEveryWorld(pushed, ClipboardWrite); err != nil {
		t.Fatal(err)
	}
	pd := pushed
	pd.World = "dune"
	if m.Check(pushed, ClipboardWrite) != Allow || m.Check(pd, ClipboardWrite) != Ask {
		t.Error("game package every-world grant")
	}
}

// D7: speech_packages, default allow for user-installed packages; game packages ask.
func TestSpeechSpeak(t *testing.T) {
	m := newMgr(nil)
	pushed := pkg
	pushed.Pushed = true
	if m.SpeechPackages("nexus") != Allow || m.Check(pkg, SpeechSpeak) != Allow || m.Check(ext, SpeechSpeak) != Allow {
		t.Error("default allow for user-installed packages")
	}
	if m.Check(pushed, SpeechSpeak) != Ask {
		t.Error("game packages ask")
	}
	if m.Check(user, SpeechSpeak) != Allow {
		t.Error("user")
	}
	m.SetSpeechPackages("nexus", Deny)
	if m.Check(pkg, SpeechSpeak) != Deny {
		t.Error("per-world deny")
	}
	m.ClearSpeechPackages("nexus")
	m.SetSpeechPackages("", Ask)
	if m.Check(pkg, SpeechSpeak) != Ask {
		t.Error("global ask")
	}
	m.Grant(pkg, SpeechSpeak, true)
	if m.Check(pkg, SpeechSpeak) != Allow {
		t.Error("ask then grant")
	}
}

// ui:menu shares the commands_* policy and one remembered answer with ui:commands (25 3.6).
func TestMenuDecision(t *testing.T) {
	ask := &fixedAsker{a: AllowAlways}
	m := NewManager(Options{Asker: ask})
	p := Principal{Kind: WorldPkg, ID: "guiflex", World: "achaea", Hash: "sha256:x"}
	if m.MenuDecision(p, Allow) != Allow || m.MenuDecision(p, Deny) != Deny || m.MenuDecision(p, Ask) != Ask {
		t.Error("policy")
	}
	var got bool
	m.RequestMenu(p, Ask, "adds Tools > Achaea > GUIFlex", func(ok bool) { got = ok })
	if !got || ask.asks != 1 {
		t.Fatal("menu asked")
	}
	if m.ScopeDecision(p, UIMenu, Ask) != Allow {
		t.Error("the menu answer is remembered for menus")
	}
	if m.CommandDecision(p, ScopeInstalled, Ask) != Allow {
		t.Error("one answer covers commands and menus")
	}
	if r := m.Remembered(); len(r) != 1 || r[0].Cap != UICommands {
		t.Errorf("remembered %+v", r)
	}
	other := p
	other.World = "dune"
	if m.MenuDecision(other, Ask) != Ask {
		t.Error("per world")
	}
	deny := &fixedAsker{a: DenyAnswer}
	m2 := NewManager(Options{Asker: deny})
	m2.RequestCommands(p, ScopeInstalled, Ask, "", func(bool) {})
	if m2.MenuDecision(p, Ask) != Deny {
		t.Error("a deny for commands covers menus this session")
	}
	// a world package's app-wide menus are ui:client: never
	if m.Check(p, UIClient) != Deny {
		t.Error("ui:client")
	}
}
