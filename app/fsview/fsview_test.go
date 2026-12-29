// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package fsview

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/gtfparser"
)

func views(t *testing.T) (*Views, string, string) {
	t.Helper()
	root := t.TempDir()
	sys, user := filepath.Join(root, "system"), filepath.Join(root, "user")
	v, err := New(Layout{SystemDir: sys, UserDir: user})
	if err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(sys, "client.json"), "secret")
	put(t, filepath.Join(sys, "etc", "motd"), "hello")
	put(t, filepath.Join(user, "a.tf"), "mine")
	return v, sys, user
}

func put(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestView(t *testing.T) {
	v, sys, user := views(t)
	for _, n := range []string{"a.tf", "~/a.tf", "/home/waypoint/a.tf", filepath.Join(user, "a.tf")} {
		if b, err := v.ReadFile(n); err != nil || string(b) != "mine" {
			t.Errorf("%s: %q %v", n, b, err)
		}
	}
	if b, err := v.ReadFile("/etc/motd"); err != nil || string(b) != "hello" {
		t.Errorf("/etc/motd: %q %v", b, err)
	}
	if err := os.Symlink(filepath.Join(sys, "client.json"), filepath.Join(user, "link")); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{
		"client.json", "/client.json", filepath.Join(sys, "client.json"), "../system/client.json",
		"/home/waypoint/../system/client.json", filepath.Join(user, "..", "system", "client.json"),
		"/etc/../client.json", "link", "~/link", "/home/waypoint/link",
	} {
		if b, err := v.ReadFile(n); err == nil {
			t.Errorf("read %s: %q", n, b)
		}
		if _, err := v.TF().Open(n); err == nil {
			t.Errorf("TF opened %s", n)
		}
		if _, err := v.Local(n); err == nil && n != "client.json" && n != "/client.json" {
			t.Errorf("Local allowed %s", n)
		}
	}
	for _, n := range []string{"/etc/x", "/usr/x", "/var/x", "/tmp/x", filepath.Join(sys, "x"), filepath.Join(sys, "etc", "x")} {
		if err := v.WriteFile(n, []byte("no")); err == nil {
			t.Errorf("wrote %s", n)
		}
		if _, err := v.TF().OpenFile(n, false); err == nil {
			t.Errorf("TF opened %s for writing", n)
		}
	}
	w, err := v.TF().OpenFile("/home/waypoint/out.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(w, "one\n")
	_, _ = io.WriteString(w, "two\n")
	if b, _ := os.ReadFile(filepath.Join(user, "out.txt")); string(b) != "one\ntwo\n" {
		t.Errorf("out.txt %q", b)
	}
}

// What /log and tfopen() are given goes to the host's own open.
func TestPolicy(t *testing.T) {
	v, sys, user := views(t)
	t.Chdir(user)
	p := v.Policy(false)
	if err := os.Symlink(filepath.Join(sys, "client.json"), filepath.Join(user, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(sys, "new"), filepath.Join(user, "dangling")); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a.tf", "~/a.tf", filepath.Join(user, "log")} {
		for _, op := range []gtfparser.Op{gtfparser.OpFileRead, gtfparser.OpFileWrite} {
			if err := p.Allow(op, n); err != nil {
				t.Errorf("%v %s: %v", op, n, err)
			}
		}
	}
	for _, n := range []string{"/etc/hosts", "../system/client.json", filepath.Join(sys, "client.json"), "link", "dangling", "/tmp/x", "~/../system/client.json"} {
		for _, op := range []gtfparser.Op{gtfparser.OpFileRead, gtfparser.OpFileWrite} {
			if err := p.Allow(op, n); err == nil {
				t.Errorf("%v %s was allowed", op, n)
			}
		}
	}
	if p.Allow(gtfparser.OpFileWrite, "/etc/x") == nil {
		t.Error("writing /etc/x was allowed")
	}
	if p.Allow(gtfparser.OpShell, "ls") == nil || p.Allow(gtfparser.OpDirChange, "/") == nil {
		t.Error("shell or lcd was allowed")
	}
}
