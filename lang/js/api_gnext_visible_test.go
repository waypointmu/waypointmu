// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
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

// gnext.visible and gnext.on("visible") give a script what is in view, or null where nothing can tell.
func TestGNextVisible(t *testing.T) {
	g := newRig(t, nil)
	gm := gmcp.New(gmcp.Options{Client: "test", Version: "0", Sender: &gnTx{}})
	gc := gnext.New(gm, gnext.Options{Clock: g.clk})
	f := &visFake{}
	gc.SetLocal(f)
	g.rs.o.GNext = gc
	var loadErr error
	g.rs.World("w").Load(pkgOf("gn"), Package{Files: map[string]string{"main.js": `export function start(gnext) {
  wpmu.events.raise("start", gnext.visible() === null);
  gnext.on("visible", (v) => wpmu.events.raise("told", v.shown, v.screens[0], v.reads.View[0], gnext.visible().screens[0]));
}`}, Entry: "main.js"}, func(_ *Realm, err error) { loadErr = err })
	g.loop.RunUntilIdle()
	if loadErr != nil {
		t.Fatal(loadErr, g.logs)
	}
	f.tell(gnext.Visibility{Shown: true, Screens: []string{"ops"}, Reads: map[string][]string{"View": {"ops.title"}}})
	g.loop.RunUntilIdle()
	if r, ok := g.bus.find("start"); !ok || r.args[0] != true {
		t.Fatalf("at start %v %v", r, g.logs)
	}
	if r, ok := g.bus.find("told"); !ok || r.args[0] != true || r.args[1] != "ops" || r.args[2] != "ops.title" || r.args[3] != "ops" {
		t.Fatalf("told %v %v", r, g.logs)
	}
}
