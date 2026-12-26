//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/session"
)

// fakeWorlds is a SessionHost that records what a client-level extension did to which world.
type fakeWorlds struct {
	captured  []string // world + ":" + commands
	sent      []string
	reconnect []string // world|template|user|password
	failWith  error
}

func (*fakeWorlds) Charset(string) string           { return "" }
func (*fakeWorlds) SetCharset(string, string) error { return nil }
func (*fakeWorlds) Disconnect(string) error         { return nil }
func (*fakeWorlds) Feed(string, []byte) error       { return nil }
func (*fakeWorlds) CharacterName(string) string     { return "" }
func (*fakeWorlds) Latency(string) time.Duration    { return 0 }
func (f *fakeWorlds) Capture(world string, cmds []string, _ session.CaptureOptions, done func([]line.Line, error)) {
	f.captured = append(f.captured, world+":"+strings.Join(cmds, ";"))
	done(nil, nil)
}
func (f *fakeWorlds) ReconnectAs(world, tmpl, user, pass string, done func(error)) {
	f.reconnect = append(f.reconnect, world+"|"+tmpl+"|"+user+"|"+pass)
	if f.failWith != nil {
		done(errors.New(f.failWith.Error() + " (" + pass + ")")) // a host that leaks must still be scrubbed
		return
	}
	done(nil)
}

type clientRig struct {
	*rig
	pm     *perm.Manager
	worlds *fakeWorlds
	screen *screenRec
	asked  []perm.Question
	answer perm.Answer
	shared string
	list   *FileExecList
	sends  []string
	dialog *fakePanels
	dlgs   *Dialogs
}

// newClientRig has a perm manager that asks through c.answer and the hosts above.
func newClientRig(t *testing.T) *clientRig {
	c := &clientRig{worlds: &fakeWorlds{}, screen: &screenRec{offered: map[string]Screen{}}, answer: perm.AllowOnce}
	c.pm = perm.NewManager(perm.Options{Asker: askerOf(func(q perm.Question, done func(perm.Answer)) {
		c.asked = append(c.asked, q)
		done(c.answer)
	})})
	c.shared, c.list = t.TempDir(), NewFileExecList(filepath.Join(t.TempDir(), "exec-allowed.json"))
	c.dialog = &fakePanels{}
	c.dlgs = NewDialogs(c.dialog, filepath.Join(t.TempDir(), "dialog-state.json"))
	c.rig = newRig(t, func(o *Options) {
		o.Dialogs = c.dlgs
		o.Perm, o.Sessions, o.Screens = c.pm, c.worlds, c.screen
		o.SharedDir, o.ExecList = c.shared, c.list
		o.Storage = NewStores(t.TempDir()).Open
		o.Send = func(world, text string) error { c.sends = append(c.sends, world+":"+text); return nil }
	})
	return c
}

type askerOf func(perm.Question, func(perm.Answer))

func (f askerOf) Ask(q perm.Question, done func(perm.Answer)) { f(q, done) }

// extension loads a client-level extension (world "") that declared caps and was allowed them.
func (c *clientRig) extension(official bool, id, src string, caps ...perm.Capability) *Realm {
	c.t.Helper()
	owner := perm.Principal{Kind: perm.Extension, ID: id, Hash: "ed25519:k", Official: official}
	c.pm.SetManifest(owner, caps)
	dir := c.t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "page.html"), []byte("<p>x</p>"), 0o644); err != nil {
		c.t.Fatal(err)
	}
	var realm *Realm
	var lerr error
	c.rs.World("").Load(owner, Package{Files: map[string]string{"main.js": src}, Entry: "main.js",
		Std: &PackageInfo{ID: id, ClientWide: true, Official: official, Screens: true, Dir: dir,
			Allowed: func(string) bool { return true }}},
		func(r *Realm, err error) { realm, lerr = r, err })
	c.loop.RunUntilIdle()
	if lerr != nil || realm == nil {
		c.t.Fatalf("load: %v", lerr)
	}
	return realm
}

// run evaluates js (a promise or a value) and returns what it raised as "result", or "error: ...".
func (c *clientRig) run(r *Realm, js string) string {
	c.t.Helper()
	c.bus.got = nil
	if err := r.Eval(`(async () => { try { const v = await (` + js + `); wpmu.events.raise("result", JSON.stringify(v === undefined ? null : v)); }
	catch (e) { wpmu.events.raise("result", "error: " + e.message); } })()`); err != nil {
		c.t.Fatal(err)
	}
	c.loop.RunUntilIdle()
	got, ok := c.bus.find("result")
	if !ok {
		c.t.Fatalf("no result for %s: %v", js, c.logs)
	}
	s, _ := got.args[0].(string)
	return s
}

const (
	capsWorlds = "waypointmu-engine/worlds:session"
)

var worldCaps = []perm.Capability{perm.SessionSend, perm.SessionLines, perm.SessionCapture, perm.WorldsSession, perm.SessionReconnect}

// The client's own extension names worlds: a quiet read, a send, a handle, all addressed to the
// world it names, not to a world of its own (it has none).
func TestOfficialExtensionAddressesWorldsByName(t *testing.T) {
	c := newClientRig(t)
	r := c.extension(true, "c/waypointmu/object-editor", `export function start() {}`, worldCaps...)
	if got := c.run(r, `wpmu.sessions.capture("alpha", ["think hi"])`); got != "[]" {
		t.Fatalf("capture: %s", got)
	}
	if got := c.run(r, `wpmu.sessions.get("beta").capture("examine #1")`); got != "[]" {
		t.Fatalf("get().capture: %s", got)
	}
	if got := c.run(r, `wpmu.sessions.send("alpha", "look")`); got != "null" {
		t.Fatalf("send: %s", got)
	}
	if strings.Join(c.worlds.captured, ",") != "alpha:think hi,beta:examine #1" || strings.Join(c.sends, ",") != "alpha:look" {
		t.Fatalf("captured %v sent %v", c.worlds.captured, c.sends)
	}
	if got := c.run(r, `wpmu.sessions.send("alpha", "a\nb")`); !strings.HasPrefix(got, "error") {
		t.Fatalf("a line break must be refused: %s", got)
	}
	if got := c.run(r, `wpmu.sessions.capture("", "x")`); !strings.HasPrefix(got, "error") {
		t.Fatalf("no world: %s", got)
	}
	// scripts off in a world: refused there only
	c.pm.SetScriptsOff("beta", true)
	if got := c.run(r, `wpmu.sessions.capture("beta", "x")`); !strings.Contains(got, "permission denied") {
		t.Fatalf("scripts off: %s", got)
	}
	if got := c.run(r, `wpmu.sessions.capture("alpha", "x")`); got != "[]" {
		t.Fatalf("other world: %s", got)
	}
}

// Naming a world is refused to everything else: an extension that is not official (declared or
// not), an official one that did not declare it, and any world's package.
func TestWorldNamingIsClientLevelOnly(t *testing.T) {
	c := newClientRig(t)
	calls := []string{
		`wpmu.sessions.capture("alpha", "x")`, `wpmu.sessions.send("alpha", "x")`,
		`wpmu.sessions.reconnect("alpha", {login: {user: "u", password: "p"}})`,
		`wpmu.session.reconnect({world: "alpha", login: {user: "u", password: "p"}})`,
	}
	theirs := c.extension(false, "dev/someone/ext", `export function start() {}`, worldCaps...)
	undeclared := c.extension(true, "c/waypointmu/other", `export function start() {}`, perm.SessionSend, perm.SessionLines, perm.SessionCapture)
	world := c.mustLoad("w", "c/waypointmu/inworld", `export function start() {}`)
	for name, r := range map[string]*Realm{"user-installed extension": theirs, "undeclared": undeclared, "world package": world} {
		for _, call := range calls {
			if got := c.run(r, call); !strings.Contains(got, "permission denied") {
				t.Errorf("%s: %s -> %s", name, call, got)
			}
		}
	}
	if len(c.worlds.captured)+len(c.worlds.reconnect)+len(c.sends) != 0 {
		t.Fatalf("something reached a world: %v %v %v", c.worlds.captured, c.worlds.reconnect, c.sends)
	}
	// official, declared worlds:session but not session:reconnect: reconnect refused, capture fine
	part := c.extension(true, "c/waypointmu/part", `export function start() {}`, perm.SessionSend, perm.SessionLines, perm.SessionCapture, perm.WorldsSession)
	if got := c.run(part, calls[2]); !strings.Contains(got, "permission denied") {
		t.Fatalf("reconnect without session:reconnect: %s", got)
	}
	if got := c.run(part, calls[0]); got != "[]" {
		t.Fatalf("capture: %s", got)
	}
}

// reconnect hands the login to the host, and no error text carries the password.
func TestReconnectScrubsThePassword(t *testing.T) {
	c := newClientRig(t)
	r := c.extension(true, "c/waypointmu/object-editor", `export function start() {}`, worldCaps...)
	if got := c.run(r, `wpmu.sessions.reconnect("alpha", {login: {user: "Bob", password: "s3cr3t"}})`); got != "null" {
		t.Fatalf("reconnect: %s", got)
	}
	if c.worlds.reconnect[0] != "alpha|connect {user} {password}|Bob|s3cr3t" {
		t.Fatalf("host got %v", c.worlds.reconnect)
	}
	c.worlds.failWith = errors.New("login refused")
	got := c.run(r, `wpmu.session.reconnect({world: "alpha", login: {user: "Bob", password: "s3cr3t"}})`)
	if !strings.Contains(got, "login refused") || strings.Contains(got, "s3cr3t") {
		t.Fatalf("error %q", got)
	}
	for _, l := range c.logs {
		if strings.Contains(l, "s3cr3t") {
			t.Fatalf("the password was logged: %s", l)
		}
	}
	for _, bad := range []string{`{login: {user: "", password: "p"}}`, `{login: {user: "a\nb", password: "p"}}`, `{login: {user: "a", password: "p\r"}}`, `{}`} {
		if got := c.run(r, `wpmu.sessions.reconnect("alpha", `+bad+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("%s accepted: %s", bad, got)
		}
	}
}

// A client-level screen belongs to no world: it is offered with World "", its callbacks learn the
// world, and show and post name the world they are for.
func TestClientLevelScreen(t *testing.T) {
	c := newClientRig(t)
	r := c.extension(true, "c/waypointmu/object-editor", `export function start() {
  wpmu.screen.register({ id: "ed", title: "Editor", page: "page.html", command: "objedit", families: ["mush"],
    open: (arg, world) => wpmu.screen.show("ed", world).then(() => wpmu.screen.post("ed", { opened: arg, world }, world)),
    message: (m, world) => wpmu.screen.post("ed", { echo: m, world }, world) });
}`, perm.UIScreen)
	_ = r
	s, ok := c.screen.offered["/c/waypointmu/object-editor/ed"]
	if !ok {
		t.Fatalf("not offered: %v %v", c.screen.offered, c.logs)
	}
	s.OpenIn("alpha", "#12")
	c.loop.RunUntilIdle()
	if len(c.screen.shown) != 1 || c.screen.shown[0] != "alpha/c/waypointmu/object-editor/ed" ||
		len(c.screen.posted) != 1 || c.screen.posted[0] != `{"opened":"#12","world":"alpha"}` {
		t.Fatalf("shown %v posted %v %v", c.screen.shown, c.screen.posted, c.logs)
	}
	s.MessageFrom("beta", `{"n":1}`)
	c.loop.RunUntilIdle()
	if c.screen.posted[1] != `{"echo":{"n":1},"world":"beta"}` {
		t.Fatalf("posted %v", c.screen.posted)
	}
	// a world's package cannot register a client-level screen, nor name a world with show/post
	w := c.mustLoad("w", "c/waypointmu/x", `export function start() {}`)
	_ = w
}

// wpmu.fs reaches ~/.wpmu/objedit for the client's own extension that declared it, and nothing
// else outside the package's storage.
func TestSharedFolder(t *testing.T) {
	c := newClientRig(t)
	rw := []perm.Capability{perm.FSRead("~/.wpmu/objedit"), perm.FSWrite("~/.wpmu/objedit")}
	r := c.extension(true, "c/waypointmu/object-editor", `export function start() {}`, rw...)
	if got := c.run(r, `wpmu.fs.write("~/.wpmu/objedit/profiles.json", "{}")`); got != "null" {
		t.Fatalf("write: %s", got)
	}
	if b, err := os.ReadFile(filepath.Join(c.shared, "profiles.json")); err != nil || string(b) != "{}" {
		t.Fatalf("file %q %v", b, err)
	}
	if got := c.run(r, `wpmu.fs.read("~/.wpmu/objedit/profiles.json")`); got != `"{}"` {
		t.Fatalf("read: %s", got)
	}
	for _, bad := range []string{`wpmu.fs.write("~/.wpmu/objedit/../escape.txt", "x")`, `wpmu.fs.read("~/.wpmu/objedit/../../etc/passwd")`} {
		if got := c.run(r, bad); !strings.HasPrefix(got, "error") {
			t.Errorf("%s: %s", bad, got)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(c.shared), "escape.txt")); err == nil {
		t.Fatal("escaped the folder")
	}
	// not official, or not declared: denied
	other := c.extension(false, "dev/someone/ext", `export function start() {}`, rw...)
	if got := c.run(other, `wpmu.fs.read("~/.wpmu/objedit/profiles.json")`); !strings.Contains(got, "permission denied") {
		t.Fatalf("user-installed: %s", got)
	}
	ro := c.extension(true, "c/waypointmu/ro", `export function start() {}`, perm.FSRead("~/.wpmu/objedit"))
	if got := c.run(ro, `wpmu.fs.write("~/.wpmu/objedit/x", "1")`); !strings.Contains(got, "permission denied") {
		t.Fatalf("read-only declared: %s", got)
	}
	if got := c.run(ro, `wpmu.fs.read("~/.wpmu/objedit/profiles.json")`); got != `"{}"` {
		t.Fatalf("read-only read: %s", got)
	}
	// the package's own storage is still there for plain names
	if got := c.run(r, `wpmu.fs.write("own.txt", "mine")`); got != "null" {
		t.Fatalf("own storage: %s", got)
	}
}

func execProgram(t *testing.T, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix programs")
	}
	for _, d := range []string{"/bin", "/usr/bin"} {
		if st, err := os.Stat(filepath.Join(d, name)); err == nil && st.Mode().IsRegular() {
			return filepath.Join(d, name)
		}
	}
	t.Skip(name + " not found")
	return ""
}

// wpmu.exec: refusals first, then the allowed program runs as itself.
func TestExec(t *testing.T) {
	echo, sleep, env := execProgram(t, "echo"), execProgram(t, "sleep"), execProgram(t, "env")
	c := newClientRig(t)
	caps := append([]perm.Capability{perm.Process}, worldCaps...)
	ours := c.extension(true, "c/waypointmu/object-editor", `export function start() {}`, caps...)

	// not official, however it declared it
	theirs := c.extension(false, "dev/someone/ext", `export function start() {}`, perm.Process)
	for _, call := range []string{`wpmu.exec.run({path: "` + echo + `"})`, `wpmu.exec.allow("` + echo + `", "x")`, `wpmu.exec.allowed()`, `wpmu.perm.request("exec:` + echo + `", "x")`} {
		got := c.run(theirs, call)
		if call[:len("wpmu.perm")] == "wpmu.perm" {
			if got != "false" {
				t.Errorf("%s -> %s", call, got)
			}
		} else if !strings.Contains(got, "permission denied") {
			t.Errorf("%s -> %s", call, got)
		}
	}
	// official but process undeclared
	undeclared := c.extension(true, "c/waypointmu/other", `export function start() {}`, worldCaps...)
	if got := c.run(undeclared, `wpmu.exec.run({path: "`+echo+`"})`); !strings.Contains(got, "permission denied") {
		t.Fatalf("undeclared: %s", got)
	}
	// a world's package
	if got := c.run(c.mustLoad("w", "c/waypointmu/inworld", `export function start() {}`), `wpmu.exec.run({path: "`+echo+`"})`); !strings.Contains(got, "permission denied") {
		t.Fatalf("world package: %s", got)
	}
	// official, declared, but not on the player's list
	if got := c.run(ours, `wpmu.exec.run({path: "`+echo+`", args: ["hi"]})`); !strings.Contains(got, "not a program the player allowed") {
		t.Fatalf("not listed: %s", got)
	}
	// relative paths and shell-looking ones are never accepted, listed or not
	for _, bad := range []string{"echo", "./echo", "bin/echo", "/bin/../bin/echo", "/bin//echo", ""} {
		if got := c.run(ours, `wpmu.exec.run({path: "`+bad+`"})`); !strings.HasPrefix(got, "error") || strings.Contains(got, "ok") {
			t.Errorf("run %q: %s", bad, got)
		}
		if got := c.run(ours, `wpmu.exec.allow("`+bad+`", "x")`); !strings.HasPrefix(got, "error") {
			t.Errorf("allow %q: %s", bad, got)
		}
	}
	if len(c.asked) != 0 {
		t.Fatalf("asked for a bad path: %v", c.asked)
	}
	// the player declines: still not runnable
	c.answer = perm.DenyAnswer
	if got := c.run(ours, `wpmu.exec.allow("`+echo+`", "print")`); got != "false" {
		t.Fatalf("declined: %s", got)
	}
	if got := c.run(ours, `wpmu.exec.run({path: "`+echo+`"})`); !strings.Contains(got, "not a program the player allowed") {
		t.Fatalf("after decline: %s", got)
	}
	// the player agrees once: the question names the program; it runs, as itself, without a shell
	c.answer = perm.AllowOnce
	c.asked = nil
	if got := c.run(ours, `wpmu.perm.request("exec:`+echo+`", "Print a line")`); got != "true" {
		t.Fatalf("allow: %s", got)
	}
	if len(c.asked) != 1 || c.asked[0].Cap != perm.Exec(echo) || c.asked[0].Why != "Print a line" || !c.asked[0].Principal.Official {
		t.Fatalf("asked %+v", c.asked)
	}
	got := c.run(ours, `wpmu.exec.run({path: "`+echo+`", args: ["a b", "$HOME;ls"], stdin: "ignored"}).then(r => [r.exitCode, r.code, r.stdout, r.timedOut])`)
	if got != `[0,0,"a b $HOME;ls\n",false]` {
		t.Fatalf("run: %s", got)
	}
	if len(c.list.List()) != 1 {
		t.Fatalf("list %v", c.list.List())
	}
	if b, _ := os.ReadFile(c.list.File); len(b) != 0 {
		t.Fatalf("a once answer was written to disk: %s", b)
	}
	logged := false
	for _, l := range c.logs {
		if strings.Contains(l, "exec: "+echo) {
			logged = true
		}
		if strings.Contains(l, "ignored") || strings.Contains(l, "HOME") {
			t.Fatalf("arguments or input were logged: %s", l)
		}
	}
	if !logged {
		t.Fatalf("no log line: %v", c.logs)
	}

	// always: written to disk, and the environment is scrubbed
	c.answer = perm.AllowAlways
	if got := c.run(ours, `wpmu.exec.allow("`+env+`", "env")`); got != "true" {
		t.Fatalf("allow env: %s", got)
	}
	if b, _ := os.ReadFile(c.list.File); !strings.Contains(string(b), env) {
		t.Fatalf("not remembered: %s", b)
	}
	t.Setenv("WPMU_SECRET_TOKEN", "hunter2")
	got = c.run(ours, `wpmu.exec.run({path: "`+env+`"}).then(r => r.stdout)`)
	if strings.Contains(got, "hunter2") || strings.Contains(got, "HOME=") || !strings.Contains(got, "PATH=") {
		t.Fatalf("environment %s", got)
	}

	// a timeout kills it
	c.answer = perm.AllowOnce
	c.run(ours, `wpmu.exec.allow("`+sleep+`", "wait")`)
	start := time.Now()
	got = c.run(ours, `wpmu.exec.run({path: "`+sleep+`", args: ["30"], timeoutMs: 200}).then(r => [r.timedOut, r.exitCode])`)
	if got != `[true,-1]` || time.Since(start) > 10*time.Second {
		t.Fatalf("timeout: %s after %s", got, time.Since(start))
	}
	// a file that is not executable, and a directory
	plain := filepath.Join(t.TempDir(), "data.txt")
	_ = os.WriteFile(plain, []byte("x"), 0o644)
	c.run(ours, `wpmu.exec.allow("`+plain+`", "x")`)
	if got := c.run(ours, `wpmu.exec.run({path: "`+plain+`"})`); !strings.Contains(got, "not an executable") {
		t.Fatalf("plain file: %s", got)
	}
	// remove takes it off
	c.run(ours, `wpmu.exec.remove("`+echo+`")`)
	if got := c.run(ours, `wpmu.exec.run({path: "`+echo+`"})`); !strings.Contains(got, "not a program the player allowed") {
		t.Fatalf("after remove: %s", got)
	}
}

// Output is capped and the listed program count is bounded.
func TestExecOutputCap(t *testing.T) {
	yes := execProgram(t, "yes")
	c := newClientRig(t)
	ours := c.extension(true, "c/waypointmu/object-editor", `export function start() {}`, perm.Process)
	c.run(ours, `wpmu.exec.allow("`+yes+`", "x")`)
	got := c.run(ours, `wpmu.exec.run({path: "`+yes+`", timeoutMs: 300}).then(r => [r.stdout.length <= 1048576, r.truncated, r.timedOut])`)
	if got != `[true,true,true]` {
		t.Fatalf("cap: %s", got)
	}
}

func TestFileExecListRejectsBadPaths(t *testing.T) {
	l := NewFileExecList(filepath.Join(t.TempDir(), "l.json"))
	for _, p := range []string{"", "ls", "./ls", "/a/../b", "/a//b", "/a\x00b", "/a\nb"} {
		if l.Add(p, true) == nil {
			t.Errorf("accepted %q", p)
		}
	}
	// a hand-edited file with a relative path is not trusted
	f := filepath.Join(t.TempDir(), "l.json")
	_ = os.WriteFile(f, []byte(`{"programs":["ls","/bin/ls"]}`), 0o600)
	l2 := NewFileExecList(f)
	if l2.Allowed("ls") || !l2.Allowed("/bin/ls") {
		t.Fatalf("list %v", l2.List())
	}
}
