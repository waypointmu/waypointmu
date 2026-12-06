// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/gmcp"
)

type supportRec struct{ sent []string }

func (s *supportRec) SendGMCP(_ string, payload []byte) error {
	s.sent = append(s.sent, string(payload))
	return nil
}

// wpmu.gmcp.supportReport(pkg, items) sends GNext.Support.Report with the items it is given.
func TestJSSupportReportSendsItems(t *testing.T) {
	snd := &supportRec{}
	st := gmcp.New(gmcp.Options{Sender: snd})
	if err := st.Enable("s1"); err != nil {
		t.Fatal(err)
	}
	g := newRig(t, func(o *Options) { o.GMCP = st; o.Session = func(string) string { return "s1" } })
	g.mustLoad("w", "sup", `export function start() {
  wpmu.gmcp.supportReport("example-vitals", [{ kind: "widget", name: "radar", reason: "unsupported_widget" }]);
}`)
	var reports []string
	for _, m := range snd.sent {
		if strings.HasPrefix(m, "GNext.Support.Report ") {
			reports = append(reports, m)
		}
	}
	if len(reports) != 1 || !strings.Contains(reports[0], `"name":"radar"`) || !strings.Contains(reports[0], `"package":"example-vitals"`) {
		t.Fatalf("sent: %q", snd.sent)
	}
}

// The paths the library calls exist on the JS realm under these exact names.
func TestJSElementAndSupportPaths(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "paths", `export function start() {
  const want = { "wpmu.ui.el.bind": wpmu.ui.el.bind, "wpmu.ui.el.setState": wpmu.ui.el.setState,
    "wpmu.ui.el.set": wpmu.ui.el.set, "wpmu.gmcp.supportReport": wpmu.gmcp.supportReport };
  for (const k of Object.keys(want)) if (typeof want[k] !== "function") throw new Error("missing " + k);
}`)
}

// A package callback that throws is reported as a script_error support report, once per callback per
// minute: a timer that fails on every tick sends one report, and another one a minute later.
func TestJSScriptErrorReportedOncePerMinute(t *testing.T) {
	snd := &supportRec{}
	st := gmcp.New(gmcp.Options{Sender: snd})
	if err := st.Enable("s1"); err != nil {
		t.Fatal(err)
	}
	g := newRig(t, func(o *Options) { o.GMCP = st; o.Session = func(string) string { return "s1" } })
	g.mustLoad("w", "bad", `export function start() {
  wpmu.timer.every(10, () => { throw new Error("boom"); });
}`)
	scriptErrors := func() int {
		n := 0
		for _, m := range snd.sent {
			if strings.HasPrefix(m, "GNext.Support.Report ") && strings.Contains(m, `"reason":"script_error"`) &&
				strings.Contains(m, `"name":"bad"`) && strings.Contains(m, `"package":"bad"`) && strings.Contains(m, `"kind":"package"`) {
				n++
			}
		}
		return n
	}
	tick := func(n int) {
		for i := 0; i < n; i++ {
			g.clk.Advance(10 * time.Millisecond)
			g.loop.RunUntilIdle()
		}
	}
	tick(10)
	if n := scriptErrors(); n != 1 {
		t.Fatalf("%d script_error reports for ten failing ticks, want 1; sent %q", n, snd.sent)
	}
	g.clk.Advance(time.Minute)
	g.loop.RunUntilIdle()
	tick(1)
	if n := scriptErrors(); n != 2 {
		t.Fatalf("%d script_error reports after a minute, want 2; sent %q", n, snd.sent)
	}
}
