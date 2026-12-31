// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"testing"

	"github.com/waypointmu/gmcpkg"
)

func TestDesktopOnly(t *testing.T) {
	screen := gmcpkg.EnginePlatform + "/ui:screen"
	for _, c := range []struct {
		kind string
		perm []string
		want bool
	}{
		{"extension", []string{"send", screen}, true},
		{"extension", []string{"send", gmcpkg.EnginePlatform + "/ui:bar"}, false},
		{"world", []string{screen}, false},
		{"extension", nil, false},
	} {
		if got := desktopOnly(c.kind, c.perm); got != c.want {
			t.Errorf("desktopOnly(%s, %v) = %v, want %v", c.kind, c.perm, got, c.want)
		}
	}
}
