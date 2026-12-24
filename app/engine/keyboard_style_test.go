// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// libsRepo finds a checkout of waypointmu-libs next to this one (squat/ or the input-fixes worktrees), or skips.
func libsRepo(t *testing.T) string {
	t.Helper()
	for _, p := range []string{
		os.Getenv("WAYPOINTMU_LIBS"),
		"../../../waypointmu-libs",
		"../../../../waypointmu-libs",
		"../../../squat/waypointmu-libs",
	} {
		if p != "" && fileExists(filepath.Join(p, "cairn-tf", "files", "cairn-kbstyle.tf")) {
			return p
		}
	}
	t.Skip("no waypointmu-libs checkout with cairn-kbstyle.tf (set WAYPOINTMU_LIBS)")
	return ""
}

// startKeyboard boots the client with the real cairn-tf and tf-lib files of a libs checkout and reports the bound keys.
func startKeyboard(t *testing.T, pre string) (*Engine, *recorder) {
	t.Helper()
	libs := libsRepo(t)
	dev := t.TempDir()
	dst := filepath.Join(dev, "cairn-tf")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(libs, "cairn-tf", "files")
	ents, _ := os.ReadDir(src)
	for _, f := range ents {
		b, _ := os.ReadFile(filepath.Join(src, f.Name()))
		if err := os.WriteFile(filepath.Join(dst, f.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("WPMU_SCRIPTLIBS", dev)
	t.Setenv("TFLIBDIR", filepath.Join(libs, "tf-lib", "files"))
	home := t.TempDir()
	if strings.HasPrefix(pre, "old:HOME=") { // the engine sets HOME to the home it is given
		home = filepath.Join(home, pre[len("old:HOME="):])
		_ = os.MkdirAll(home, 0o755)
	}
	r := &recorder{}
	e, err := New(Options{Emit: r, Version: "test", Home: home, DataDir: filepath.Join(home, ".wpmu"), NoRC: true, TFLib: filepath.Join(libs, "tf-lib", "files"), HTTP: offlineHTTP()})
	if err != nil {
		t.Fatal(err)
	}
	if pre == "old" { // an engine without %wpmu_os: the file reads the environment
		_ = e.Do(func() { e.in.SetVar("wpmu_os", ""); e.in.SetVar("OS", "") })
	} else if strings.HasPrefix(pre, "old:") {
		kv := strings.SplitN(pre[4:], "=", 2)
		_ = e.Do(func() {
			e.in.SetVar("wpmu_os", "")
			e.in.SetVar("OS", "")
			if kv[0] == "OS" {
				e.in.SetVar("OS", kv[1])
			}
		})
	} else if pre != "" {
		_ = e.Do(func() { e.in.SetVar("wpmu_os", pre) })
	}
	e.Start()
	t.Cleanup(e.Close)
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(25 * time.Millisecond) {
		for _, q := range e.PendingQuestions() {
			_ = e.AnswerQuestion(q.ID, false) // a library offer: not now
		}
		var done bool
		_ = e.Do(func() { done = e.in.Var("keyboard_profile") != "" })
		if done {
			break
		}
	}
	if len(e.KeyBindings()) == 0 {
		t.Fatalf("nothing is bound: tf-lib did not load (%v)", r.named("echo"))
	}
	return e, r
}

func boundKeys(e *Engine) map[string]bool {
	m := map[string]bool{}
	for _, k := range e.KeyBindings() {
		m[k] = true
	}
	return m
}

// On a PC (Windows, Linux) the client leaves ^A, ^F and ^Y to the window; the other emacs keys stay
// TinyFugue's, and a /bind of the player's own wins. On a Mac nothing comes off.
func TestKeyboardStyleByOS(t *testing.T) {
	for _, c := range []struct{ os, profile string }{{"windows", "pc"}, {"linux", "pc"}, {"darwin", "mac"}} {
		t.Run(c.os, func(t *testing.T) {
			e, r := startKeyboard(t, c.os)
			var profile string
			_ = e.Do(func() { profile = e.in.Var("keyboard_profile") })
			if profile != c.profile {
				t.Fatalf("the profile is %q, want %q", profile, c.profile)
			}
			k := boundKeys(e)
			if c.profile == "pc" {
				for _, free := range []string{"\x01", "\x06", "\x19"} {
					if k[free] {
						t.Fatalf("%q is still bound to TinyFugue on a PC", free)
					}
				}
				for _, kept := range []string{"\x05", "\x0b", "\x15", "\x17"} {
					if !k[kept] {
						t.Fatalf("%q is not bound: only the colliding keys come off", kept)
					}
				}
				e.Exec("", "/bind ^A = /echo mine")
				if !boundKeys(e)["\x01"] {
					t.Fatal("a /bind of the player's own did not take")
				}
			} else if !k["\x01"] {
				t.Fatal("^A is not bound on a Mac: it stays the start of the line")
			}
			eventually(t, r, "the window hears keyboard_profile", func() bool {
				for _, ev := range tfvarEvents(r) {
					if ev == [2]string{"keyboard_profile", c.profile} {
						return true
					}
				}
				return false
			})
		})
	}
}

func TestKeyboardStyleCommandSwitches(t *testing.T) {
	e, _ := startKeyboard(t, "")
	e.Exec("", "/keyboard pc")
	if boundKeys(e)["\x01"] {
		t.Fatal("/keyboard pc left ^A bound")
	}
	e.Exec("", "/keyboard tf")
	if !boundKeys(e)["\x01"] {
		t.Fatal("/keyboard tf did not give ^A back")
	}
	e.Exec("", "/keyboard mac")
	if !boundKeys(e)["\x01"] {
		t.Fatal("/keyboard mac took ^A")
	}
}

// In a browser no emacs Ctrl letter is bound at all.
func TestKeyboardStyleWebBindsNoCtrlLetters(t *testing.T) {
	e, _ := startKeyboard(t, "js")
	e.Exec("", "/keyboard auto")
	k := boundKeys(e)
	for _, c := range []string{"\x01", "\x02", "\x04", "\x05", "\x06", "\x0b", "\x0e", "\x10", "\x14", "\x15", "\x17", "\x19"} {
		if k[c] {
			t.Fatalf("%q is bound in the browser style", c)
		}
	}
}

// An engine older than 0.4.9 has no %wpmu_os: Windows and Mac are told apart by the environment, and when it
// says nothing the stock bindings stay and nothing errors.
func TestKeyboardStyleOldEngine(t *testing.T) {
	for _, c := range []struct {
		pre, profile string
		aFree        bool
	}{
		{"old:OS=Windows_NT", "pc", true}, {"old:HOME=/Users/x", "mac", false}, {"old:HOME=/home/x", "pc", true}, {"old", "tf", false},
	} {
		e, r := startKeyboard(t, c.pre)
		var profile string
		_ = e.Do(func() { profile = e.in.Var("keyboard_profile") })
		if profile != c.profile || boundKeys(e)["\x01"] == c.aFree {
			t.Fatalf("%s: profile %q, ^A bound %v", c.pre, profile, boundKeys(e)["\x01"])
		}
		for _, l := range r.named("echo") {
			if strings.Contains(strings.ToLower(fmt.Sprint(l)), "error") {
				t.Fatalf("%s: %s", c.pre, l)
			}
		}
	}
}

// The client starts without a single error or warning line in every style: /unbind of a key tf-lib does not bind
// (^W, ^Y in some versions) printed "UNBIND: No binding for ^Y" at every start on Windows.
func TestKeyboardStyleStartsSilent(t *testing.T) {
	for _, pre := range []string{"windows", "darwin", "linux", "js", "old:OS=Windows_NT", "old"} {
		t.Run(pre, func(t *testing.T) {
			e, r := startKeyboard(t, pre)
			for _, style := range []string{"pc", "mac", "tf", "web", "auto"} {
				e.Exec("", "/keyboard "+style)
			}
			time.Sleep(200 * time.Millisecond)
			r.mu.Lock()
			defer r.mu.Unlock()
			for _, l := range r.text {
				low := strings.ToLower(l)
				if strings.Contains(low, "no binding") || strings.Contains(low, "unbind") || strings.Contains(low, "error") || strings.Contains(low, "warning") {
					t.Fatalf("%s: a startup line says %q", pre, l)
				}
			}
		})
	}
}
