// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/app/fsview"
)

type deafEmit struct{}

func (deafEmit) Emit(string, any) {}

// confined is an engine as a phone runs it: the pass conditions of the mobile file layer.
func confined(t *testing.T) (e *Engine, sys, user string) {
	t.Helper()
	root := t.TempDir()
	sys, user = filepath.Join(root, "system"), filepath.Join(root, "user")
	v, err := fsview.New(fsview.Layout{SystemDir: sys, UserDir: user})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", v.UserDir())
	t.Setenv("WPMU_HOME", sys)
	t.Chdir(v.UserDir())
	writeTestFile(t, filepath.Join(sys, "client.json"), "TOPSECRET\n")
	e, err = New(Options{Emit: deafEmit{}, DataDir: sys, Home: v.UserDir(), Files: v, NoSystemRC: true, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	return e, sys, user
}

func writeTestFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

// screen is every line shown, and %got.
func screen(t *testing.T, e *Engine) string {
	t.Helper()
	var out string
	_ = e.Do(func() {
		var all []string
		for _, l := range e.console.after(0) {
			for _, sp := range l.Spans {
				all = append(all, sp.S)
			}
		}
		b, _ := json.Marshal(all)
		out = string(b) + " got=" + e.in.Var("got")
	})
	return out
}

func tfLine(t *testing.T, e *Engine, line string) {
	t.Helper()
	if err := e.Do(func() { e.in.ExecFull(line) }); err != nil {
		t.Fatal(err)
	}
}

func TestPhoneFilesFromTF(t *testing.T) {
	e, sys, user := confined(t)
	secret := filepath.Join(sys, "client.json")
	writeTestFile(t, secret, "/set got=TOPSECRET\n/echo TOPSECRET\n")
	link := filepath.Join(user, "link")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}

	// reading the engine's file by any path fails
	for _, name := range []string{secret, "client.json", "/client.json", "../system/client.json", "/home/waypoint/../system/client.json", "link", "~/link", "/home/waypoint/link", "/etc/../client.json"} {
		tfLine(t, e, "/load "+name)
		tfLine(t, e, "/quote -S /echo '"+name)
		tfLine(t, e, `/test h := tfopen("`+name+`", "r"), tfread(h, got), tfclose(h)`)
		tfLine(t, e, "/set TFHELP="+name)
		tfLine(t, e, "/help got")
		if s := screen(t, e); strings.Contains(s, "TOPSECRET") {
			t.Fatalf("%s was read: %s", name, s)
		}
	}

	// writing outside the player's folder fails
	tfLine(t, e, "/def probe=/echo probe")
	for _, name := range []string{"/etc/x", "/usr/x", "/var/x", filepath.Join(sys, "x"), "../system/x", filepath.Join(sys, "etc", "x")} {
		tfLine(t, e, "/save "+name)
		tfLine(t, e, "/saveworld "+name)
		tfLine(t, e, `/test fwrite("`+name+`", "no")`)
		tfLine(t, e, "/log "+name)
		tfLine(t, e, "/log OFF")
		tfLine(t, e, `/test h := tfopen("`+name+`", "w"), tfwrite(h, "no"), tfclose(h)`)
	}
	for _, p := range []string{filepath.Join(sys, "x"), filepath.Join(sys, "etc", "x"), filepath.Join(sys, "usr", "x"), filepath.Join(sys, "var", "x")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s was written", p)
		}
	}
	tfLine(t, e, "/save "+link)
	tfLine(t, e, `/test fwrite("link", "no")`)
	tfLine(t, e, "/log link")
	tfLine(t, e, "/log OFF")
	if b, _ := os.ReadFile(secret); string(b) != "/set got=TOPSECRET\n/echo TOPSECRET\n" {
		t.Errorf("client.json was changed: %q", b)
	}

	// programs and the working folder
	tfLine(t, e, "/sh touch ran")
	tfLine(t, e, "/quote -S /echo !touch ran")
	tfLine(t, e, `/test tfopen("touch ran", "p")`)
	tfLine(t, e, "/lcd ..")
	if _, err := os.Stat(filepath.Join(user, "ran")); err == nil {
		t.Error("a program ran")
	}
	if wd, _ := os.Getwd(); filepath.Base(wd) != "user" {
		t.Errorf("the folder changed to %s", wd)
	}

	// the player's folder works by the web client's names, and a file put there loads
	writeTestFile(t, filepath.Join(user, "mine.tf"), "/set got=loaded\n")
	for _, name := range []string{"mine.tf", "~/mine.tf", "/home/waypoint/mine.tf", filepath.Join(user, "mine.tf"), "%{HOME}/mine.tf"} {
		tfLine(t, e, "/set got=no")
		tfLine(t, e, "/eval /load "+name)
		if s := screen(t, e); !strings.HasSuffix(s, "got=loaded") {
			t.Errorf("/load %s: %s", name, s)
		}
	}
	tfLine(t, e, "/save /home/waypoint/saved.tf")
	tfLine(t, e, `/test fwrite("/home/waypoint/w.txt", "yes")`)
	tfLine(t, e, "/log mine.log")
	tfLine(t, e, "/echo logged")
	tfLine(t, e, "/log OFF")
	// an interpreter that opens /log and tfopen() through the view (go.work: ../gtfparser) takes the
	// web client's names there too, and a relative log goes to logs/
	log := "mine.log"
	if _, through := any(e.in).(interface{ OpensThroughFS() bool }); through {
		log = "logs/mine.log"
		tfLine(t, e, "/log /home/waypoint/abs.log")
		tfLine(t, e, "/echo logged-abs")
		tfLine(t, e, "/log OFF")
		tfLine(t, e, `/test h := tfopen("/home/waypoint/o.txt", "w"), tfwrite(h, "open-write"), tfclose(h)`)
		tfLine(t, e, "/set got=no")
		tfLine(t, e, `/test h := tfopen("/home/waypoint/o.txt", "r"), tfread(h, got), tfclose(h)`)
		if s := screen(t, e); !strings.HasSuffix(s, "got=open-write") {
			t.Errorf("tfopen by the web's name: %s", s)
		}
		if b, _ := os.ReadFile(filepath.Join(user, "abs.log")); !strings.Contains(string(b), "logged-abs") {
			t.Errorf("abs.log: %q", b)
		}
	} else {
		t.Log("this gtfparser does not open /log and tfopen() through FS")
	}
	for _, n := range []string{"saved.tf", "w.txt", log} {
		if _, err := os.Stat(filepath.Join(user, n)); err != nil {
			t.Error(err)
		}
	}
}

func TestPhoneFilesFromLua(t *testing.T) {
	e, sys, user := confined(t)
	secret := filepath.Join(sys, "client.json")
	writeTestFile(t, secret, "error('TOPSECRET')\n")
	if err := os.Symlink(secret, filepath.Join(user, "link.lua")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{secret, "client.json", "../system/client.json", "link.lua", "../client.json"} {
		tfLine(t, e, "/loadlua "+name)
	}
	tfLine(t, e, "/lua io.open('/etc/x','w'):write('no')")
	tfLine(t, e, "/lua dofile('"+secret+"')")
	tfLine(t, e, "/lua require('client.json')")
	if s := screen(t, e); strings.Contains(s, "TOPSECRET") {
		t.Fatal(s)
	}
	writeTestFile(t, filepath.Join(user, "mine.lua"), "error('MINERAN')\n")
	for _, name := range []string{"mine.lua", "/home/waypoint/mine.lua", "~/mine.lua"} {
		tfLine(t, e, "/loadlua "+name)
		if s := screen(t, e); !strings.Contains(s, name+":1: MINERAN") {
			t.Errorf("/loadlua %s: %s", name, s[max(len(s)-600, 0):])
		}
	}
}

func TestPhoneFilesFromJS(t *testing.T) {
	e, sys, user := confined(t)
	secret := filepath.Join(sys, "client.json")
	writeTestFile(t, secret, "throw new Error('TOPSECRET')\n")
	if err := os.Symlink(secret, filepath.Join(user, "link.js")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{secret, "client.json", "../system/client.json", "link.js"} {
		tfLine(t, e, "/loadjs "+name)
	}
	writeTestFile(t, filepath.Join(user, "mine.js"), `
(async () => {
const out = [];
for (const p of ["/etc/x", "../x", "`+secret+`", "`+"x"+`"]) {
  try { await wpmu.fs.write(p, "no"); out.push("wrote " + p); } catch (e) { out.push("refused " + p); }
}
for (const p of ["`+secret+`", "../client.json", "/client.json"]) {
  try { out.push(await wpmu.fs.read(p)); } catch (e) {}
}
await wpmu.fs.write("result.txt", "MINE " + out.join(","));
})();
`)
	tfLine(t, e, "/loadjs /home/waypoint/mine.js")
	// the script leaves what it saw in its own storage
	var seen string
	for end := time.Now().Add(10 * time.Second); seen == "" && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		found, _ := filepath.Glob(filepath.Join(sys, "js-storage", "*", "files", "result.txt"))
		for _, p := range found {
			b, _ := os.ReadFile(p)
			seen = string(b)
		}
		if seen == "" {
			found, _ = filepath.Glob(filepath.Join(sys, "js-storage", "*", "*", "files", "result.txt"))
			for _, p := range found {
				b, _ := os.ReadFile(p)
				seen = string(b)
			}
		}
	}
	for _, want := range []string{"refused /etc/x", "refused ../x", "refused " + secret} {
		if !strings.Contains(seen, want) {
			t.Errorf("no %q in %q", want, seen)
		}
	}
	if s := screen(t, e); strings.Contains(s+seen, "TOPSECRET") || !strings.Contains(seen, "MINE ") {
		t.Fatal(seen, s[max(len(s)-900, 0):])
	}
	for _, p := range []string{filepath.Join(sys, "etc", "x"), filepath.Join(sys, "x"), "/etc/x"} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s was written", p)
		}
	}
}
