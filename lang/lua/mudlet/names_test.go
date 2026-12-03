// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"testing"
)

// TestMMCPStubs: the seven mmcp fields Mudlet 4.22 already had but the inventory missed answer
// with our clear "not supported" error instead of Lua's "attempt to call a nil value".
func TestMMCPStubs(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	for _, f := range []string{"accept", "deny", "peek", "request", "setDoNotDisturb", "startServer", "stopServer"} {
		run(t, rt, m, `ok, msg = pcall(mmcp.`+f+`, "x")`)
		msg := eval(t, rt, m, "msg").String()
		if eval(t, rt, m, "ok").String() != "false" || !strings.Contains(msg, "mmcp."+f) || !strings.Contains(msg, "WaypointMU") {
			t.Errorf("mmcp.%s: want the not-supported stub, got %q", f, msg)
		}
	}
}
