// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// visFake is local data that knows what is in view.
type visFake struct {
	now   gnext.Visibility
	known bool
	fns   []func(gnext.Visibility)
}

func (f *visFake) Publish(string, string, string, any) error { return nil }
func (f *visFake) Local(string, string, string) (any, bool)  { return nil, false }
func (f *visFake) OnLocal(string, string, string, func(any)) func() {
	return func() {}
}
func (f *visFake) Visible(string) (gnext.Visibility, bool) { return f.now, f.known }
func (f *visFake) OnVisible(_ string, fn func(gnext.Visibility)) func() {
	f.fns = append(f.fns, fn)
	i := len(f.fns) - 1
	return func() { f.fns[i] = nil }
}
func (f *visFake) tell(v gnext.Visibility) {
	f.now, f.known = v, true
	for _, fn := range f.fns {
		if fn != nil {
			fn(v)
		}
	}
}

// gnext:visible and gnext:on("visible") give a script what is in view, or nil where nothing can tell.
func TestGNextVisible(t *testing.T) {
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: &gnxTx{}})
	gc := gnext.New(gm, gnext.Options{})
	f := &visFake{}
	gc.SetLocal(f)
	r, h := newRT(t, Options{GNext: &GNextBinding{Client: gc}})
	if err := r.LoadString("gn", `function start(gnext)
  gnext:log("info", "at start " .. tostring(gnext:visible()))
  local h = gnext:on("visible", function(v)
    gnext:log("info", "told " .. tostring(v.shown) .. " " .. v.screens[1] .. " " .. v.reads.View[1] .. " " .. gnext:visible().screens[1])
    if v.screens[1] == "last" then gnext:off(off) end
  end)
  off = h
end`); err != nil {
		t.Fatal(err)
	}
	if err := r.StartPackage("gn", "w"); err != nil {
		t.Fatalf("start: %v; logs\n%s", err, h.logText())
	}
	v := gnext.Visibility{Shown: true, Screens: []string{"ops"}, Reads: map[string][]string{"View": {"ops.title"}}}
	f.tell(v)
	v.Screens = []string{"last"}
	f.tell(v)
	v.Screens = []string{"after"}
	f.tell(v)
	logs := h.logText()
	for _, want := range []string{"at start nil", "told true ops ops.title ops", "told true last"} {
		if !strings.Contains(logs, want) {
			t.Fatalf("missing %q:\n%s", want, logs)
		}
	}
	if strings.Contains(logs, "told true after") {
		t.Fatalf("told after off:\n%s", logs)
	}
}
