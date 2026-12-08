// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import "testing"

func TestNeedsPlayer(t *testing.T) {
	for _, a := range []string{"yes", "y", "no", "YES", "-w W yes", "grant x fs:read:/profile/y", "-w W grant x cap",
		"developer on", "developer ON", `developer "on"`, "source trust repo", "sources TRUST repo", "source add r https://x",
		"install x", "add x", "-w W install x", "link /some/folder", "enable x", "-e x", "update", "rollback x", "resume x",
		"scope x global", "autoadd x all", "needs x lua", "here", "everywhere"} {
		if !NeedsPlayer(a) {
			t.Errorf("%q is the player's", a)
		}
	}
	for _, a := range []string{"", "list", "-l", "info x", "developer off", "source", "source list", "source untrust repo",
		"revoke x cap", "grants", "search grant", "disable x", "-d x", "suspend x", "uninstall x", "reload x", "settings x"} {
		if NeedsPlayer(a) {
			t.Errorf("%q is open to scripts", a)
		}
	}
	if !NeedsPlayerRepo("install x") || NeedsPlayerRepo("search x") {
		t.Error("mudletrepo")
	}
	for a, want := range map[string]bool{"on x": true, "default x": true, "dev x /f": true, "dev x off": false,
		"off x": false, "list": false, "": false} {
		if NeedsPlayerExtensions(a) != want {
			t.Errorf("extensions %q: want %v", a, want)
		}
	}
}

func TestTypedLine(t *testing.T) {
	for _, c := range [][2]string{{"/package yes", "yes"}, {"  /pkg   yes ", "yes"}, {"/@package developer on", "developer on"}} {
		if !TypedLine(c[0], c[1], "package", "pkg") {
			t.Errorf("%q is %q typed", c[0], c[1])
		}
	}
	for _, c := range [][2]string{{"", "yes"}, {"/m", "yes"}, {"look", "yes"}, {"/eval /package yes", "yes"},
		{"/package no", "yes"}, {"/package yes%;/package developer on", "developer on"}, {"package yes", "yes"}} {
		if TypedLine(c[0], c[1], "package", "pkg") {
			t.Errorf("%q is not %q typed", c[0], c[1])
		}
	}
}
