// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"bufio"
	"encoding/json"
	"github.com/waypointmu/gtfparser"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/lang/js"
	wline "github.com/waypointmu/waypointmu/line"
	wsess "github.com/waypointmu/waypointmu/session"
)

// screenGame is a loopback fake MUSH: think echoes, examine answers in colour with a page arriving
// in the middle of it.
func screenGame(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.Write([]byte("Welcome.\r\n"))
		sc := bufio.NewScanner(c)
		for sc.Scan() {
			l := strings.TrimRight(sc.Text(), "\r")
			switch {
			case strings.HasPrefix(l, "think "):
				c.Write([]byte(strings.TrimPrefix(l, "think ") + "\r\n"))
			case strings.HasPrefix(l, "examine "):
				c.Write([]byte("\x1b[1;31mWidget\x1b[0m(#12)\r\nBob pages: hi there\r\nOwner: Me\r\n"))
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

type screenTest struct {
	t *testing.T
	e *Engine
	r *recorder
}

func newScreenEngine(t *testing.T, isolation bool) screenTest {
	t.Helper()
	return newScreenEngineWith(t, isolation, nil)
}

// newScreenEngineWith is newScreenEngine with mod changing the options first.
func newScreenEngineWith(t *testing.T, isolation bool, mod func(*Options)) screenTest {
	t.Helper()
	r := &recorder{}
	o := Options{Emit: r, Version: "test", Home: t.TempDir(), DataDir: t.TempDir(), NoRC: true, Screens: isolation}
	if mod != nil {
		mod(&o)
	}
	e, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	return screenTest{t, e, r}
}

// link turns developer mode on and links a package folder into world, answering what is asked.
func (s screenTest) link(world, dir string) {
	s.t.Helper()
	s.e.PlayerSend(world, "/package developer on")
	s.consent()
	s.e.PlayerSend(world, "/package link "+dir)
	s.consent()
}

func (s screenTest) consent() {
	s.t.Helper()
	eventually(s.t, s.r, "a package question", func() bool { return len(s.e.PendingPackageConsents()) > 0 })
	if err := s.e.AnswerPackageConsent(s.e.PendingPackageConsents()[0].ID, true); err != nil {
		s.t.Fatal(err)
	}
}

func (s screenTest) allow() {
	s.t.Helper()
	eventually(s.t, s.r, "a permission question", func() bool { return len(s.e.PendingPermissions()) > 0 })
	q := s.e.PendingPermissions()[0]
	if q.Cap != "ui:screen" {
		s.t.Fatalf("asked %+v", q)
	}
	if err := s.e.AnswerPermission(q.ID, "once"); err != nil {
		s.t.Fatal(err)
	}
}

// posted are the data of the screen-message events so far.
func (s screenTest) posted() []map[string]any {
	var out []map[string]any
	for _, v := range s.r.named("screen-message") {
		if d, ok := v.(map[string]any)["data"].(map[string]any); ok {
			out = append(out, d)
		}
	}
	return out
}

func (s screenTest) answer(t string, id float64) map[string]any {
	s.t.Helper()
	var found map[string]any
	eventually(s.t, s.r, "the "+t+" message", func() bool {
		for _, d := range s.posted() {
			if d["t"] == t && (id == 0 || d["id"] == id) {
				found = d
				return true
			}
		}
		return false
	})
	return found
}

func (s screenTest) connect(port int) {
	s.t.Helper()
	if _, err := s.e.Connect(WorldSpec{Name: "mush", Host: "127.0.0.1", Port: port}); err != nil {
		s.t.Fatal(err)
	}
	eventually(s.t, s.r, "greeting", func() bool { return s.r.has("mush|game|Welcome.") })
	if err := s.e.SetGameType("mush", "pennmush"); err != nil {
		s.t.Fatal(err)
	}
}

const testScreenManifest = `{"format":1,"id":"someone/viewer","kind":"world","version":"1.0.0","title":"Viewer","scope":"world",
"targets":[{"platform":"waypointmu-client","versions":"*","sandbox":"enforced"}],
"permissions":[{"name":"waypointmu-engine/ui:screen","reason":"the viewer"}],
"entries":[{"lang":"js","file":"main.js","priority":1}]}`

const testScreenMain = `export function start() {
  wpmu.screen.register({ id: "viewer", title: "Viewer", page: "page.html", command: "viewer", families: ["mush"],
    open: (arg) => wpmu.screen.show("viewer").then(() => wpmu.screen.post("viewer", { t: "open", arg })),
    message: (m) => wpmu.screen.post("viewer", { t: "echo", m }) });
}`

// A linked package offers a screen: the window lists it, gets its page, its command opens it once
// the player allows, and messages pass both ways. Another kind of game does not have it.
func TestPackageScreen(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"mudpackage.json": testScreenManifest, "main.js": testScreenMain, "page.html": "<p>viewer</p>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.link("mush", dir)
	eventually(t, s.r, "the offer", func() bool { return len(s.e.Screens()) == 1 })
	got := s.e.Screens()[0]
	if got.Session != "mush" || got.Package != "someone/viewer" || got.Command != "viewer" {
		t.Fatalf("offer %+v", got)
	}
	if page, err := s.e.ScreenPage("mush", "someone/viewer", "viewer"); err != nil || page != "<p>viewer</p>" {
		t.Fatalf("page %q %v", page, err)
	}
	if _, err := s.e.ScreenPage("other", "someone/viewer", "viewer"); err == nil {
		t.Fatal("a page for a world that does not offer it")
	}
	s.e.PlayerSend("mush", "/viewer #12")
	s.allow()
	if o := s.answer("open", 0); o["arg"] != "#12" {
		t.Fatalf("open %v", o)
	}
	if len(s.r.named("screen-show")) != 1 {
		t.Fatalf("show %v", s.r.named("screen-show"))
	}
	if err := s.e.ScreenMessage("mush", "someone/viewer", "viewer", `{"n":1}`); err != nil {
		t.Fatal(err)
	}
	if e := s.answer("echo", 0); e["m"].(map[string]any)["n"] != float64(1) {
		t.Fatalf("echo %v", e)
	}
	if err := s.e.SetGameType("mush", "circlemud"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.e.OpenScreen("mush", "viewer", ""); ok || err != nil {
		t.Fatalf("offered to another kind of game: %v %v", ok, err)
	}
}

// Without the window's isolation no screen is offered at all, and /objedit says why.
func TestNoScreensWithoutIsolation(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"mudpackage.json": testScreenManifest, "main.js": testScreenMain, "page.html": "x"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := newScreenEngine(t, false)
	s.connect(screenGame(t))
	s.link("mush", dir)
	s.e.PlayerSend("mush", "/objedit")
	eventually(t, s.r, "the note", func() bool { return strings.Contains(s.r.dump(), "cannot be shown here") })
	if len(s.e.Screens()) != 0 {
		t.Fatalf("offered %v", s.e.Screens())
	}
}

// /objedit with no package installed says so on a MU* and is unknown elsewhere.
func TestObjeditWithoutThePackage(t *testing.T) {
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.e.PlayerSend("mush", "/objedit")
	eventually(t, s.r, "not installed", func() bool { return strings.Contains(s.r.dump(), "not installed or not switched on") })
	if err := s.e.SetGameType("mush", "circlemud"); err != nil {
		t.Fatal(err)
	}
	s.e.PlayerSend("mush", "/objedit")
	eventually(t, s.r, "unknown", func() bool { return strings.Contains(s.r.dump(), "objedit: no such command") })
}

// A Color capture on a direct connection keeps the game's colour (capture.go lineSpans).
func TestCaptureColourDirect(t *testing.T) {
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	got := make(chan []byte, 1)
	_ = s.e.Do(func() {
		s.e.capture("mush", []string{"examine #12"}, wsess.CaptureOptions{Timeout: 5 * time.Second, Color: true, Reject: "pages"},
			func(ls []wline.Line, err error) {
				if err != nil {
					t.Error(err)
				}
				b, _ := json.Marshal(wsess.CaptureSpans(ls))
				got <- b
			})
	})
	select {
	case b := <-got:
		if string(b) != `[[{"s":"Widget","fg":1,"b":true},{"s":"(#12)"}],[{"s":"Owner: Me"}]]` {
			t.Fatalf("captured %s", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no capture")
	}
}

// The object editor itself, built (waypointmu-libs/object-editor/dist), on this engine and a fake
// MUSH: set OBJECT_EDITOR_DIR to that folder. /objedit, the screen's hello, a coloured examine
// through the capture with a page left on screen, and the drafts kept in the package's storage.
func TestObjectEditorPackage(t *testing.T) {
	dir := os.Getenv("OBJECT_EDITOR_DIR")
	if dir == "" {
		t.Skip("OBJECT_EDITOR_DIR is not set")
	}
	const pkg, id = "waypointmu/object-editor", "object-editor"
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.link("mush", dir)
	eventually(t, s.r, "the offer", func() bool { return len(s.e.Screens()) == 1 })
	if page, err := s.e.ScreenPage("mush", pkg, id); err != nil || !strings.Contains(page, `<div id="root">`) {
		t.Fatalf("page %d bytes, %v", len(page), err)
	}
	s.e.PlayerSend("mush", "/objedit #12")
	s.allow()
	if o := s.answer("open", 0); o["arg"] != "#12" {
		t.Fatalf("open %v", o)
	}
	send := func(v any) {
		b, _ := json.Marshal(v)
		if err := s.e.ScreenMessage("mush", pkg, id, string(b)); err != nil {
			t.Fatal(err)
		}
	}
	send(map[string]any{"t": "store", "key": "squat.editor.wrap", "value": "1"})
	send(map[string]any{"t": "hello"})
	if h := s.answer("hello", 0); h["storage"].(map[string]any)["squat.editor.wrap"] != "1" {
		t.Fatalf("storage %v", h)
	}
	send(map[string]any{"t": "call", "id": 7, "method": "editExamine", "args": []any{"#12", ""}})
	res := s.answer("result", 7)["result"].(map[string]any)
	if res["ok"] != true {
		t.Fatalf("examine %v", res)
	}
	b, _ := json.Marshal(res["lines"])
	t.Logf("examine lines: %s", b)
	if !strings.Contains(string(b), "Widget") || strings.Contains(string(b), "pages") {
		t.Fatalf("lines %s", b)
	}
	time.Sleep(100 * time.Millisecond)
	if !s.r.has("Bob pages: hi there") {
		t.Fatalf("the page vanished:\n%s", s.r.dump())
	}
	if s.r.has("SQUATCAP") || s.r.has("Owner: Me") {
		t.Fatalf("the quiet read showed:\n%s", s.r.dump())
	}
}

// /edit #123 and /edit #123/ATTRIBUTE open the object editor (as in squatClient); anything else stays
// TinyFugue's /edit.
func TestEditOpensTheObjectEditor(t *testing.T) {
	dir := t.TempDir()
	main := strings.ReplaceAll(testScreenMain, `command: "viewer"`, `command: "objedit"`)
	for name, text := range map[string]string{"mudpackage.json": testScreenManifest, "main.js": main, "page.html": "<p>editor</p>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.link("mush", dir)
	eventually(t, s.r, "the offer", func() bool { return len(s.e.Screens()) == 1 })
	s.e.PlayerSend("mush", "/edit #12/DESC")
	s.allow()
	if o := s.answer("open", 0); o["arg"] != "#12/DESC" {
		t.Fatalf("open %v", o)
	}
	// a macro name is TinyFugue's: the object editor is not opened and nothing is said about it
	s.e.PlayerSend("mush", "/edit somemacro")
	time.Sleep(200 * time.Millisecond)
	if strings.Contains(s.r.dump(), "object editor") {
		t.Fatalf("/edit somemacro reached the object editor: %s", s.r.dump())
	}
}

// A macro that has the name of an object reference is TinyFugue's: /edit here edits it and the object
// editor is not opened; /edit me with no such macro still opens the editor.
func TestEditKeepsAMacroOfThatName(t *testing.T) {
	dir := t.TempDir()
	main := strings.ReplaceAll(testScreenMain, `command: "viewer"`, `command: "objedit"`)
	for name, text := range map[string]string{"mudpackage.json": testScreenManifest, "main.js": main, "page.html": "<p>editor</p>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.link("mush", dir)
	eventually(t, s.r, "the offer", func() bool { return len(s.e.Screens()) == 1 })
	s.e.PlayerSend("mush", "/def here = /echo i am a macro")
	s.e.PlayerSend("mush", "/edit here") // TinyFugue's: the editor is not opened
	s.e.PlayerSend("mush", "/edit me")   // no macro of that name: the object editor, for me
	s.allow()
	if o := s.answer("open", 0); o["arg"] != "me" {
		t.Fatalf("the first thing the object editor was asked to open: %v (want me, not here)", o)
	}
}

// What a peer or a script typed is not the player: its /edit is TinyFugue's, the editor is not opened
// for it.
func TestEditByAnOriginIsTinyFugues(t *testing.T) {
	dir := t.TempDir()
	main := strings.ReplaceAll(testScreenMain, `command: "viewer"`, `command: "objedit"`)
	for name, text := range map[string]string{"mudpackage.json": testScreenManifest, "main.js": main, "page.html": "<p>editor</p>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.link("mush", dir)
	eventually(t, s.r, "the offer", func() bool { return len(s.e.Screens()) == 1 })
	s.e.in.SetOriginRestriction("peer:p", gtfparser.RestrictFile)
	s.e.in.ExecAs("peer:p", "/edit #99") // not opened
	s.e.PlayerSend("mush", "/edit #12")
	s.allow()
	if o := s.answer("open", 0); o["arg"] != "#12" {
		t.Fatalf("the first thing the object editor was asked to open: %v (want #12, not the peer's #99)", o)
	}
}

// Where there is no editor to open, /edit me is TinyFugue's and says nothing of an object editor; a
// plain dbref still says how to get it.
func TestEditMeWithoutThePackage(t *testing.T) {
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.e.PlayerSend("mush", "/edit me")
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(s.r.dump(), "not installed or not switched on") {
		t.Fatalf("/edit me was taken for the object editor:\n%s", s.r.dump())
	}
}

// Without the package, /edit #12 says how to get the editor.
func TestEditWithoutThePackage(t *testing.T) {
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.e.PlayerSend("mush", "/edit #12")
	eventually(t, s.r, "not installed", func() bool { return strings.Contains(s.r.dump(), "not installed or not switched on") })
}

// A client-level screen that asks for a menu item gets one in Tools while it is offered, named after
// its label, and loses it when the package withdraws the screen. The client names no package.
func TestScreenMenuItemFollowsTheOffer(t *testing.T) {
	s := newScreenEngine(t, true)
	labels := func() []string {
		var out []string
		_ = s.e.Do(func() {
			for _, c := range s.e.menuReg().App().List() {
				out = append(out, c.Name)
			}
		})
		return out
	}
	var withdraw func()
	var err error
	_ = s.e.Do(func() {
		withdraw, err = jsScreens{s.e}.OfferScreen(js.Screen{
			Package: "someone/tool", ID: "main", Title: "A Tool", Menu: &js.ScreenMenu{Path: "Tools", Label: "My Tool"},
			Open: func(string) {}, OpenIn: func(string, string) {},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := labels(); len(got) != 1 || got[0] != "My Tool" {
		t.Fatalf("app menu items after the offer: %v", got)
	}
	if infos := s.e.Screens(); len(infos) != 1 || infos[0].Menu != "My Tool" {
		t.Fatalf("the window is told %+v", infos)
	}
	_ = s.e.Do(func() { withdraw() })
	if got := labels(); len(got) != 0 {
		t.Fatalf("the item stayed after the screen went: %v", got)
	}
}

// The Tools menu has no entry for Mudlet's repository: /mudletrepo typed with nothing after it opens
// the repository window; with a subcommand it stays text.
func TestMudletRepoOpensItsWindow(t *testing.T) {
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.e.PlayerSend("mush", "/mudletrepo search")
	eventually(t, s.r, "the usage", func() bool { return strings.Contains(s.r.dump(), "mudletrepo") })
	if got := dialogNamesSeen(s.r); len(got) != 0 {
		t.Fatalf("a subcommand opened a window: %v", got)
	}
	s.e.PlayerSend("mush", "/mudletrepo")
	eventually(t, s.r, "the window", func() bool { return len(dialogNamesSeen(s.r)) == 1 })
	if got := dialogNamesSeen(s.r); got[0] != "mudletrepo" {
		t.Fatalf("opened %v", got)
	}
}

// With no world open (the console tab) the Tools menu item still opens the window, as the menu entry did.
func TestMudletRepoOpensItsWindowWithNoWorld(t *testing.T) {
	s := newScreenEngine(t, true)
	typeLine(s.e, "/mudletrepo")
	eventually(t, s.r, "the window", func() bool { return len(dialogNamesSeen(s.r)) == 1 })
	if s.r.has("works on a world") {
		t.Fatalf("it refused: %s", s.r.dump())
	}
}

// /objedit --offline opens the Offline Code Editor screen (a package of its own, no command of its own);
// a plain /objedit still opens the object editor, and without the package it says how to get it.
func TestObjeditOfflineOpensTheOfflineEditor(t *testing.T) {
	dir := t.TempDir()
	main := `export function start() {
  wpmu.screen.register({ id: "viewer", title: "Viewer", page: "page.html", command: "objedit", families: ["mush"],
    open: (arg) => wpmu.screen.show("viewer").then(() => wpmu.screen.post("viewer", { t: "open", which: "editor", arg })),
    message: (m) => wpmu.screen.post("viewer", { t: "echo", m }) });
  wpmu.screen.register({ id: "offline-code-editor", title: "Offline Code Editor", page: "page.html", families: [],
    open: (arg) => wpmu.screen.show("offline-code-editor").then(() => wpmu.screen.post("offline-code-editor", { t: "open", which: "offline", arg })),
    message: (m) => wpmu.screen.post("offline-code-editor", { t: "echo", m }) });
}`
	for name, text := range map[string]string{"mudpackage.json": testScreenManifest, "main.js": main, "page.html": "<p>x</p>"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.link("mush", dir)
	eventually(t, s.r, "both offers", func() bool { return len(s.e.Screens()) == 2 })
	s.e.PlayerSend("mush", "/objedit --offline")
	s.allow()
	if o := s.answer("open", 0); o["which"] != "offline" {
		t.Fatalf("open %v", o)
	}
	s.e.PlayerSend("mush", "/objedit #12")
	eventually(t, s.r, "the object editor", func() bool {
		for _, d := range s.posted() {
			if d["t"] == "open" && d["which"] == "editor" && d["arg"] == "#12" {
				return true
			}
		}
		return false
	})
}

func TestObjeditOfflineWithoutThePackage(t *testing.T) {
	s := newScreenEngine(t, true)
	s.connect(screenGame(t))
	s.e.PlayerSend("mush", "/objedit --offline")
	eventually(t, s.r, "not installed", func() bool { return strings.Contains(s.r.dump(), "Offline Code Editor is not installed") })
	for in, want := range map[string]string{"--offline": "", " --offline  ": "", "--offline x y": "x y"} {
		if got, ok := offlineArg(in); !ok || got != want {
			t.Errorf("offlineArg(%q) = %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "#12", "--offlinex", "x --offline"} {
		if _, ok := offlineArg(in); ok {
			t.Errorf("offlineArg(%q) is an offline request", in)
		}
	}
}
