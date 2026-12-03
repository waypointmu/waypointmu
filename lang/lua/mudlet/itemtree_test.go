// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"testing"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/vfs"
)

// The player's permanent items are saved with the profile (/profile/current) and come back in a
// new session; a package's are never written there.
func TestPermItemsPersist(t *testing.T) {
	var home vfs.FS
	rt, m, h := newTestLayerWith(t, false, func(o *Options, _ string) { home = o.Home })
	run(t, rt, m, `
	  assert(permAlias("PersistGroup", "", "", "") > 0)
	  assert(permAlias("PersistAlias", "PersistGroup", "^hi$", "x = 1") > 0)
	  assert(permTimer("PersistTimer", "", 2.5, "") > 0)
	  ok, path = saveProfile()
	`)
	if eval(t, rt, m, "ok") != glua.LTrue {
		t.Fatalf("saveProfile: %v", eval(t, rt, m, "path"))
	}
	p := glua.LVAsString(eval(t, rt, m, "path"))
	if !strings.HasPrefix(p, "/profile/current/") || !strings.HasSuffix(p, ".xml") {
		t.Fatalf("saved to %q", p)
	}
	_ = h

	rt2, m2, _ := newTestLayerWith(t, false, func(o *Options, _ string) { o.Home = home })
	if n := eval(t, rt2, m2, `exists("PersistAlias", "alias")`); n != glua.LNumber(1) {
		t.Fatalf("the alias did not come back: %v", n)
	}
	id := int(eval(t, rt2, m2, `findItems("PersistAlias", "alias")[1]`).(glua.LNumber))
	if got := glua.LVAsString(eval(t, rt2, m2, `ancestors(`+glua.LNumber(id).String()+`, "alias")[1].name`)); got != "PersistGroup" {
		t.Fatalf("parent %q", got)
	}
	it := m2.Items().Get(itemtree.KindTimer, int(eval(t, rt2, m2, `findItems("PersistTimer", "timer")[1]`).(glua.LNumber)))
	if it == nil || it.Interval != 2500*time.Millisecond || it.Active {
		t.Fatalf("timer came back as %+v", it)
	}
}

// Item ids are shared with the temporary items of the same kind, as one Mudlet unit numbers both.
func TestPermIDsShareTempSeries(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
	  a = tempTrigger("x", "")
	  b = permSubstringTrigger("p", "", {"y"}, "")
	  c = tempTrigger("z", "")
	`)
	a, b, c := eval(t, rt, m, "a"), eval(t, rt, m, "b"), eval(t, rt, m, "c")
	if b != a.(glua.LNumber)+1 || c != b.(glua.LNumber)+1 {
		t.Fatalf("ids %v %v %v", a, b, c)
	}
}

// A script cannot have the package manager read a file outside the Mudlet file area.
func TestInstallPackageStaysInTheSandbox(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	m.opts.Packages = nopPackages{}
	run(t, rt, m, `a, why = installPackage("/etc/passwd.xml")
	  b, why2 = installPackage("~/x.mpackage")
	  c, why3 = installPackage("")`)
	for _, v := range []string{"a", "b", "c"} {
		if eval(t, rt, m, v) != glua.LNil {
			t.Errorf("%s was not refused", v)
		}
	}
	if w := glua.LVAsString(eval(t, rt, m, "why")); !strings.Contains(w, "outside") {
		t.Errorf("why %q", w)
	}
}

// nopPackages is a package manager that must not be reached.
type nopPackages struct{ PackageHost }

func (nopPackages) Install(q mpkg.Request, _ mpkg.Done) { panic("reached the manager with " + q.Arg) }
func (nopPackages) Detach(string)                       {}
func (nopPackages) Attach(string, mpkg.Target)          {}
func (nopPackages) List(string) []mpkg.Record           { return nil }
