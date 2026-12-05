// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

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
