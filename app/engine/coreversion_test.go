// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

func TestReleaseOf(t *testing.T) {
	for _, c := range []struct{ stamp, module, want string }{
		{"v0.4.18", "", "0.4.18"},
		{"v0.4.18-93-g8e72d94", "", "0.4.18-dev"},
		{"v0.5.0-rc.1-2-gabcdef0-dirty", "", "0.5.0-rc.1-dev"},
		{"", "v0.4.17", "0.4.17"},
		{"", "(devel)", lastRelease + "-dev"},
		{"", "", lastRelease + "-dev"},
		{"", "v0.4.19-0.20261228194838-d718d050588a", lastRelease + "-dev"},
	} {
		if got := releaseOf(c.stamp, c.module); got != c.want {
			t.Errorf("releaseOf(%q, %q) = %q, want %q", c.stamp, c.module, got, c.want)
		}
	}
}

// lastRelease is not behind the newest tag of this checkout.
func TestLastReleaseIsCurrent(t *testing.T) {
	out, err := exec.Command("git", "tag", "--list", "v*.*.*").Output()
	if err != nil || len(out) == 0 {
		t.Skip("no tags here")
	}
	num := func(v string) (n int) {
		for _, p := range strings.SplitN(v, ".", 3) {
			i, _ := strconv.Atoi(p)
			n = n*10000 + i
		}
		return n
	}
	for _, tag := range strings.Fields(string(out)) {
		if v := strings.TrimPrefix(tag, "v"); !strings.Contains(v, "-") && num(v) > num(lastRelease) {
			t.Fatalf("tag %s: set lastRelease in coreversion.go", tag)
		}
	}
}
