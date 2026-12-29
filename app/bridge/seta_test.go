// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// game is a TCP game that greets and keeps what it is sent.
type game struct {
	ln   net.Listener
	mu   sync.Mutex
	got  []string
	port int
}

func newGame(t *testing.T, ln net.Listener) *game {
	t.Helper()
	g := &game{ln: ln, port: ln.Addr().(*net.TCPAddr).Port}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				fmt.Fprintf(c, "The Lantern Inn\r\n")
				sc := bufio.NewScanner(c)
				for sc.Scan() {
					g.mu.Lock()
					g.got = append(g.got, sc.Text())
					g.mu.Unlock()
				}
			}()
		}
	}()
	return g
}

func (g *game) has(s string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.ContainsFunc(g.got, func(l string) bool { return strings.Contains(l, s) })
}

func startPhone(t *testing.T) (*Bridge, *heard, string) {
	t.Helper()
	root := t.TempDir()
	// StartWith sets these; the test puts them back
	t.Setenv("HOME", root)
	t.Setenv("WPMU_HOME", root)
	wd, _ := os.Getwd()
	t.Chdir(wd)
	h := &heard{}
	o := Options{DataDir: filepath.Join(root, "system"), UserDir: filepath.Join(root, "user"), Version: "test"}
	b, err := StartWith(o, &keychain{m: map[string]string{}}, h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return b, h, root
}

func open(t *testing.T, b *Bridge, args map[string]any) string {
	t.Helper()
	var s struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(call(t, b, "connect", args), &s); err != nil || s.ID == "" {
		t.Fatalf("connect: %q %v", s.ID, err)
	}
	return s.ID
}

func TestSetANamesThePageSends(t *testing.T) {
	b, _, _ := startPhone(t)
	var have []string
	_ = json.Unmarshal([]byte(b.Methods()), &have)
	for _, n := range strings.Fields(`reconnect answerPermission revokeGrant pendingPrompts answerPrompt pendingQuestions
		answerQuestion trustCertificate worldPin forgetWorldPin history recordHistory deleteHistory clearHistory search
		sendLink sendSecret setGameType bootMode model activate listThemes saveTheme deleteTheme emojiTable emojiSuggest
		scriptKeys scriptKey`) {
		if !slices.Contains(have, n) {
			t.Errorf("%s is missing", n)
		}
	}
	for _, n := range []string{"pendingPrompts", "pendingQuestions", "bootMode", "model", "listThemes", "emojiTable"} {
		call(t, b, n, nil)
	}
	call(t, b, "emojiSuggest", map[string]any{"prefix": "smi", "max": 3})
}

func TestSetAOnAGame(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := newGame(t, ln)
	b, h, root := startPhone(t)
	id := open(t, b, map[string]any{"host": "127.0.0.1", "port": g.port})
	eventually(t, "the greeting", func() bool { return h.has("lines", "Lantern Inn") })

	call(t, b, "sendSecret", map[string]any{"session": id, "text": "connect me hunter2"})
	eventually(t, "the secret at the game", func() bool { return g.has("hunter2") })
	if h.has("lines", "hunter2") || strings.Contains(string(call(t, b, "history", map[string]any{"session": id})), "hunter2") {
		t.Fatal("the secret was echoed or kept")
	}
	call(t, b, "recordHistory", map[string]any{"session": id, "text": "wave"})
	if got := string(call(t, b, "history", map[string]any{"session": id, "query": "wa", "limit": 10})); !strings.Contains(got, "wave") {
		t.Fatalf("history: %s", got)
	}
	call(t, b, "clearHistory", map[string]any{"session": id})
	if got := string(call(t, b, "search", map[string]any{"session": id, "query": "lantern"})); !strings.Contains(got, "Lantern Inn") {
		t.Fatalf("search: %s", got)
	}

	call(t, b, "disconnect", map[string]any{"session": id})
	eventually(t, "the end", func() bool { return h.has("session", `"state":"ended"`) })
	call(t, b, "reconnect", map[string]any{"session": id})
	eventually(t, "the second greeting", func() bool {
		var n int
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, e := range h.events {
			if strings.HasPrefix(e, "lines ") {
				n += strings.Count(e, "Lantern Inn")
			}
		}
		return n >= 2
	})

	ansi := strings.Repeat(`"#000000",`, 15) + `"#ffffff"`
	call(t, b, "saveTheme", map[string]any{"id": "mine", "json": `{"id":"mine","name":"Mine","kind":"dark","fg":"#ffffff","bg":"#000000","cursor":"#ffffff","selection":"#333333","link":"#8888ff","chrome":{"panel":"#111111","panelAlt":"#111111","border":"#111111","text":"#eeeeee","textDim":"#999999","accent":"#8888ff","accentText":"#000000","danger":"#ff0000","warn":"#ffff00","ok":"#00ff00"},"ansi":[` + ansi + `]}`})
	call(t, b, "listThemes", nil)
	call(t, b, "deleteTheme", map[string]any{"id": "mine"})

	call(t, b, "setNotifyRules", map[string]any{"pages": true, "words": []string{"Lantern"}})
	call(t, b, "disconnect", map[string]any{"session": id})
	call(t, b, "reconnect", map[string]any{"session": id})
	eventually(t, "the notification", func() bool { return h.has("notify", `"kind":"word"`) })
	call(t, b, "reportError", map[string]any{"kind": "web", "message": "Error: failed"})
	if got := string(call(t, b, "errorReporting", nil)); got != "true" {
		t.Fatalf("errorReporting: %s", got)
	}
	call(t, b, "setErrorReporting", map[string]any{"on": false})

	// StartWith made the player's folder the working folder, so relative names work
	if err := os.WriteFile(filepath.Join(root, "user", "mine.tf"), []byte("/def mine=/echo mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, l := range []string{"/load mine.tf", "/log rel.log", "/mine", "/log OFF"} {
		call(t, b, "input", map[string]any{"session": "", "text": l})
	}
	eventually(t, "the log", func() bool {
		got, err := os.ReadFile(filepath.Join(root, "user", "logs", "rel.log"))
		if err != nil { // a gtfparser that opens /log itself
			got, _ = os.ReadFile(filepath.Join(root, "user", "rel.log"))
		}
		return strings.Contains(string(got), "mine")
	})

	// a script cannot write the system folder, and can write the player's
	call(t, b, "input", map[string]any{"session": "", "text": "/def probe=/echo"})
	call(t, b, "input", map[string]any{"session": "", "text": "/save /etc/x"})
	call(t, b, "input", map[string]any{"session": "", "text": "/save /home/waypoint/ok.tf"})
	eventually(t, "the saved file", func() bool { _, err := os.Stat(filepath.Join(root, "user", "ok.tf")); return err == nil })
	if _, err := os.Stat(filepath.Join(root, "system", "etc", "x")); err == nil {
		t.Fatal("/etc/x was written")
	}
}

func TestSetACertificate(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &game{ln: ln, port: ln.Addr().(*net.TCPAddr).Port}
	t.Cleanup(func() { ln.Close() })
	secure := tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	go func() {
		for {
			c, err := secure.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				fmt.Fprintf(c, "The Sealed Door\r\n")
				sc := bufio.NewScanner(c)
				for sc.Scan() {
				}
			}()
		}
	}()

	b, h, _ := startPhone(t)
	var w struct {
		ID string `json:"id"`
	}
	raw := call(t, b, "saveWorld", map[string]any{"name": "Sealed", "host": "127.0.0.1", "port": g.port, "tls": true, "tlsVerify": "verify"})
	_ = json.Unmarshal(raw, &w)
	open(t, b, map[string]any{"worldId": w.ID})
	eventually(t, "the refusal", func() bool { return h.has("tls-refused", "Sealed") })
	call(t, b, "trustCertificate", map[string]any{"world": "Sealed", "worldId": w.ID, "mode": "pin"})
	open(t, b, map[string]any{"worldId": w.ID})
	eventually(t, "the pinned game", func() bool { return h.has("lines", "The Sealed Door") })
	if got := string(call(t, b, "worldPin", map[string]any{"id": w.ID})); !strings.Contains(got, "fingerprint") {
		t.Fatalf("worldPin: %s", got)
	}
	call(t, b, "forgetWorldPin", map[string]any{"id": w.ID})
}

func TestDeviceFromTheShell(t *testing.T) {
	root := t.TempDir()
	b, err := StartWith(Options{DataDir: root, Version: "test", Platform: "ios", Device: "tablet"}, &keychain{m: map[string]string{}}, &heard{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	// the page does not know what it runs on: what it says for platform does not count
	call(t, b, "setChromeInfo", map[string]any{"platform": "mac", "widthClass": "wide"})
}

func TestWidgetsAndMute(t *testing.T) {
	b, h, _ := startPhone(t)
	if got := string(call(t, b, "getSettings", nil)); !strings.Contains(got, `"reconnectOnReturn":true`) {
		t.Fatalf("settings: %s", got)
	}
	call(t, b, "userWidgets", map[string]any{"world": ""})
	call(t, b, "setWorldSoundMuted", map[string]any{"session": "s1", "muted": true})
	if got := string(call(t, b, "soundMuteState", map[string]any{"session": "s1"})); got != `"world"` {
		t.Fatalf("mute: %s", got)
	}
	if !h.has("sound-mute", `"muted":"world"`) {
		t.Fatal("no sound-mute event")
	}
}

// A client-level extension on a phone: it hears worlds open and connect, and its world field is
// listed, stored with the world and announced.
func TestExtensionWorldFields(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := newGame(t, ln)
	b, h, root := startPhone(t)
	const id = "c/waypointmu/trivial-hook"
	pkg := filepath.Join(root, "user", "pkg")
	if err := os.MkdirAll(pkg, 0o700); err != nil {
		t.Fatal(err)
	}
	for n, s := range map[string]string{"mudpackage.json": `{"format":1,"id":"` + id + `","kind":"extension","version":"1.0.0","title":"t","scope":"global",
"targets":[{"platform":"waypointmu-client","versions":"*","sandbox":"enforced"}],"permissions":[{"name":"waypointmu-engine/ui:worlds","reason":"worlds"}],
"entries":[{"lang":"js","file":"main.js","priority":1}]}`, "main.js": `
export async function start() {
  if (!(await wpmu.perm.request("ui:worlds", "hear worlds"))) return;
  wpmu.worlds.fields.register({ id: "seen", label: "Seen", type: "text" });
  wpmu.events.on("world.opened", (e) => wpmu.worlds.setField(e.name, "seen", "opened"));
  wpmu.events.on("world.connected", (e) => wpmu.worlds.setField(e.name, "seen", wpmu.worlds.getField(e.name, "seen") + " connected"));
}`} {
		if err := os.WriteFile(filepath.Join(pkg, n), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var w struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(call(t, b, "saveWorld", map[string]any{"name": "Inn", "host": "127.0.0.1", "port": g.port}), &w)
	say := func(l string) { call(t, b, "inputTyped", map[string]any{"session": "", "text": l}) }
	consent := func() {
		eventually(t, "a package question", func() bool { return len(b.svc.Engine().PendingPackageConsents()) > 0 })
		if err := b.svc.Engine().AnswerPackageConsent(b.svc.Engine().PendingPackageConsents()[0].ID, true); err != nil {
			t.Fatal(err)
		}
	}
	say("/package developer on")
	consent()
	say("/package link " + pkg)
	consent()
	say("/package -g -e " + id)
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if t.Failed() {
			t.Log(strings.Join(h.events, "\n"))
		}
	}()
	eventually(t, "the field", func() bool {
		for _, q := range b.svc.Engine().PendingPermissions() {
			call(t, b, "answerPermission", map[string]any{"id": q.ID, "answer": "once"})
		}
		return strings.Contains(string(call(t, b, "worldFields", map[string]any{"world": "Inn"})), id+".seen")
	})
	if !h.has("world-fields", "") {
		t.Fatal("no world-fields event")
	}
	open(t, b, map[string]any{"worldId": w.ID})
	eventually(t, "the hooks", func() bool { return strings.Contains(string(call(t, b, "listWorlds", nil)), "opened connected") })
}

// Every call a script's UI needs answers on a fresh phone engine, and a script's copy reaches the shell.
func TestHookMethods(t *testing.T) {
	b, h, _ := startPhone(t)
	for name := range b.hooks() {
		out := b.Call(name, `{"session":"","world":""}`)
		if strings.Contains(out, "not available in this app") {
			t.Errorf("%s: %s", name, out)
		}
	}
	for _, name := range []string{"menuSections", "chromeCommands", "slots", "packages", "addonCommands", "pendingPackageConsents", "scriptLog", "launcherHidden"} {
		if got := string(call(t, b, name, map[string]any{})); !strings.HasPrefix(got, "[") {
			t.Errorf("%s: %s", name, got)
		}
	}
	if err := (phoneClipboard{h}).SetClipboardText("copied"); err != nil || !h.has("clipboard-write", `"copied"`) {
		t.Errorf("clipboard: %v", err)
	}
}

// A phone's first screen names no folders and offers no library to share with wpmu.
func TestThePhoneStartsQuietly(t *testing.T) {
	b, _, root := startPhone(t)
	eventually(t, "the greeting", func() bool { return strings.Contains(string(call(t, b, "consoleLines", map[string]any{})), "WaypointMU Mobile") })
	time.Sleep(500 * time.Millisecond) // the rest of the start-up
	got := string(call(t, b, "consoleLines", map[string]any{}))
	if !strings.Contains(got, "WaypointMU Mobile test, powered by Waypoint engine 0.4.") {
		t.Errorf("greeting: %s", got)
	}
	if strings.Contains(got, "GPL") || strings.Contains(got, "Copyright") || strings.Contains(got, "/help") {
		t.Errorf("a licence on the phone: %s", got)
	}
	for _, no := range []string{root, "Loading commands", "tf-lib", ".wpmu"} {
		if strings.Contains(got, no) {
			t.Errorf("the console says %q: %s", no, got)
		}
	}
}

// Saved worlds are defined again at every start and connect, and a phone says nothing of it.
func TestSavedWorldsAreDefinedQuietly(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("WPMU_HOME", root)
	wd, _ := os.Getwd()
	t.Chdir(wd)
	start := func() *Bridge {
		b, err := StartWith(Options{DataDir: filepath.Join(root, "system"), UserDir: filepath.Join(root, "user"), Version: "test"}, &keychain{m: map[string]string{}}, &heard{})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := start()
	defer func() { b.Close() }()
	var w struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(call(t, b, "saveWorld", map[string]any{"name": "Two Words", "host": "127.0.0.1", "port": 1}), &w)
	b.Close()
	t.Chdir(wd)
	b = start()
	open(t, b, map[string]any{"worldId": w.ID})
	time.Sleep(500 * time.Millisecond)
	got := string(call(t, b, "consoleLines", map[string]any{})) + string(call(t, b, "scrollback", map[string]any{"session": "Two_Words", "limit": 100}))
	if strings.Contains(got, "Redefined") {
		t.Errorf("the phone says: %s", got)
	}
}
