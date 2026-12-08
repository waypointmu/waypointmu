// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"testing"

	"github.com/waypointmu/gmcpkg/gmcpplus"
)

func TestTriggersNeedListen(t *testing.T) {
	p := &pack{set: gmcpplus.Set{GMCP: &gmcpplus.GMCP{Listen: []string{"Space.Event.*"}}}}
	for in, want := range map[string]string{
		"show|gmcp:Space.Event.Hit":     "show|gmcp:Space.Event.Hit",
		"gmcp:Space.Event.*":            "gmcp:Space.Event.*",
		"gmcp:Crew.Event.Hurt":          "",
		"gmcp:Crew.Event.Hurt | change": "change",
	} {
		if got := declaredTriggers(p, in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
