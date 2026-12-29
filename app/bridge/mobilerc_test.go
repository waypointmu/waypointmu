// SPDX-License-Identifier: GPL-3.0-or-later

package bridge

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The program's own startup file runs before the player's, a safe start too, and the player's
// definitions win over it.
func TestSystemLoader(t *testing.T) {
	for _, safe := range []bool{false, true} {
		data, user, tree := t.TempDir(), t.TempDir(), t.TempDir()
		t.Setenv("HOME", user)
		t.Setenv("WPMU_HOME", data)
		t.Setenv("WPMU_SHIPPED", "")
		t.Chdir(user)
		if err := os.MkdirAll(filepath.Join(tree, "etc", "wpmu"), 0o700); err != nil {
			t.Fatal(err)
		}
		loader := "/eval /echo loader-ran %{wpmu_front}\n/def -i greet = /echo from-loader\n/def -i quit = /echo not-here\n"
		if err := os.WriteFile(filepath.Join(tree, "etc", "wpmu", "mobile.rc"), []byte(loader), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(user, ".mobile.wpmurc"), []byte("/def -i greet = /echo from-player\n/greet\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h := &heard{}
		b, err := StartWith(Options{DataDir: data, UserDir: user, SystemTree: tree, Version: "1.0.0", Platform: "ios", Device: "phone", SafeMode: safe},
			&keychain{m: map[string]string{}}, h)
		if err != nil {
			t.Fatal(err)
		}
		defer b.Close()
		defer func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if t.Failed() {
				t.Log(h.events)
			}
		}()
		eventually(t, "the loader's output", func() bool { return h.has("lines", "loader-ran mobile") })
		if !safe {
			eventually(t, "the player's macro", func() bool { return h.has("lines", "from-player") })
		}
		if h.has("lines", "from-loader") {
			t.Errorf("safe %v: the player's definition did not win", safe)
		}
	}
}

// The loader and packages the phone app ships: the start is clean, the jailed commands are refused to
// the player's file however they are asked for, and /log writes under ~/logs. It is read from the
// app's repository beside this one (make libs there stages the packages).
func TestShippedSystemTree(t *testing.T) {
	tree, err := filepath.Abs("../../../waypointmu-mobile/system")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tree, "etc", "wpmu", "mobile.rc")); err != nil {
		t.Skip("no waypointmu-mobile beside this checkout")
	}
	if got, _ := filepath.Glob(filepath.Join(tree, "usr/local/share/waypointmu/libs/*.mudcpk")); len(got) == 0 {
		t.Skip("the packages are not staged: make libs in waypointmu-mobile")
	}
	data, user := t.TempDir(), t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("WPMU_HOME", data)
	t.Setenv("WPMU_SHIPPED", "")
	t.Chdir(user)
	escapes := "/undef quit\n/quit\n/builtin sh true\n/sh true\n/quote -S /echo !id\n/setenv HOME\n" +
		"/wpmu_jail echo\n/restrict none\n/update\n/reboot\n/log bare.log\n/echo logged-line\n/log off\n/echo rc-done\n"
	if err := os.WriteFile(filepath.Join(user, ".mobile.wpmurc"), []byte(escapes), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &heard{}
	b, err := StartWith(Options{DataDir: data, UserDir: user, SystemTree: tree, Version: "1.0.0", Platform: "ios", Device: "phone"},
		&keychain{m: map[string]string{}}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	eventually(t, "the player's file", func() bool { return h.has("lines", "rc-done") })
	eventually(t, "boot", func() bool { return h.has("boot-ready", `"done":true`) })
	time.Sleep(3 * time.Second) // the packages are installed after start
	for _, want := range []string{"/quit is not available", "/sh is not available", "/update is not available", "/reboot is not available", "/setenv is not available"} {
		if !h.has("lines", want) {
			t.Errorf("no %q", want)
		}
	}
	if b, err := os.ReadFile(filepath.Join(user, "logs", "bare.log")); err != nil || !strings.Contains(string(b), "logged-line") {
		t.Errorf("the log: %q %v", b, err)
	}
	// the carried quick actions bar is up in a world
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			defer c.Close()
			_, _ = io.Copy(io.Discard, c)
		}
	}()
	call(t, b, "connect", map[string]any{"host": "127.0.0.1", "port": ln.Addr().(*net.TCPAddr).Port})
	eventually(t, "the quick actions bar", func() bool { return h.has("slots", "waypoint-quickbar") })
	// a bug report names every installed package, with no world in front too
	if got := string(call(t, b, "diagnostics", map[string]any{})); !strings.Contains(got, "waypoint-quickbar") {
		t.Errorf("diagnostics lists no packages: %.600s", got)
	}
	// cairn-tf needs tf-lib, which is not carried: everything that is carried must install
	if h.has("lines", "could not be installed") {
		t.Error("a carried library or package could not be installed")
	}
	if got, _ := filepath.Glob(filepath.Join(data, "*", "tf-lib*")); len(got) != 0 {
		t.Errorf("tf-lib is in the data folder: %v", got)
	}
}
