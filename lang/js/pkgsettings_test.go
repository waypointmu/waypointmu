// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

var _ PkgSettings = (*mpkg.PackageSettings)(nil)

// TestJSPkgSettings: wpmu.pkg.settings over the package manager: values per world, sets within
// the schema, change events after the change (25 phase H).
func TestJSPkgSettings(t *testing.T) {
	m := mpkg.NewManager(mpkg.Options{DataDir: t.TempDir()})
	specs, err := pkg.ParseSettings(json.RawMessage(`[{"key": "size", "type": "int", "default": 3, "min": 1, "max": 9},
	  {"key": "style", "type": "choice", "choices": ["plain", "fancy"]}, {"key": "token", "type": "string", "secret": true}]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Library().Add(mpkg.NewCopy{ID: "mapper", Kind: mpkg.KindWPK, Version: mpkg.LibVersion{Version: "1", SHA256: "aa", Settings: specs},
		Fill: func(d string) error {
			_ = os.MkdirAll(d, 0o755)
			return os.WriteFile(filepath.Join(d, "main.js"), []byte("x"), 0o644)
		}}); err != nil {
		t.Fatal(err)
	}
	g := newRig(t, func(o *Options) {
		o.PkgSettings = func(world string, p perm.Principal) (PkgSettings, bool) {
			ps, ok := m.PackageSettings(world, p.ID)
			if !ok {
				return nil, false
			}
			return ps, true
		}
	})
	g.mustLoad("achaea", "mapper", `export function start() {
  const all = wpmu.pkg.settings();
  let bad = "";
  try { wpmu.pkg.settings.set("size", 12); } catch (e) { bad = String(e); }
  const set = wpmu.pkg.settings.set("style", "FANCY");
  wpmu.pkg.settings.set("token", "s3cret");
  const h = wpmu.pkg.settings.on((k, v) => wpmu.events.raise("changed", k, v));
  wpmu.events.raise("read", all.size, all.style, bad, set, wpmu.pkg.settings.get("token"), wpmu.pkg.settings.schema().length, h);
}`)
	r, ok := g.bus.find("read")
	if !ok {
		t.Fatalf("not read; logs %v", g.logs)
	}
	if r.args[0] != 3.0 || r.args[1] != "plain" || !strings.Contains(r.args[2].(string), "1 to 9") || r.args[3] != "fancy" ||
		r.args[4] != "s3cret" || r.args[5] != 3.0 {
		t.Errorf("read: %v", r.args)
	}
	// the user sets a value in the package's world: the package hears it after the change
	if _, err := m.SetSettingText("achaea", "mapper", "size", "7"); err != nil {
		t.Fatal(err)
	}
	if _, ok := g.bus.find("changed"); ok {
		t.Error("handler ran inside the change")
	}
	g.loop.RunUntilIdle()
	c, ok := g.bus.find("changed")
	if !ok || c.args[0] != "size" || c.args[1] != 7.0 {
		t.Fatalf("changed: %v %v; logs %v", c.args, ok, g.logs)
	}
	// per world: another world's values are its own
	if v, _, _ := m.Setting("nexus", "mapper", "size"); v != int64(3) {
		t.Errorf("nexus size %v", v)
	}
}

// TestJSPkgSettingsUnavailable: without Options.PkgSettings the calls throw.
func TestJSPkgSettingsUnavailable(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("achaea", "map", `export function start() {
  let e = "";
  try { wpmu.pkg.settings(); } catch (x) { e = String(x); }
  wpmu.events.raise("r", e);
}`)
	if r, ok := g.bus.find("r"); !ok || !strings.Contains(r.args[0].(string), "not available in this client") {
		t.Errorf("%v %v", r.args, ok)
	}
}

// TestJSPkgSettingsOpen: wpmu.pkg.settings.open() asks the client to pop up the settings dialog of the
// caller's own package, or on the one named; a script that is no package is told so.
func TestJSPkgSettingsOpen(t *testing.T) {
	var opened []string
	g := newRig(t, func(o *Options) {
		o.OpenPackageSettings = func(id string) error { opened = append(opened, id); return nil }
	})
	g.mustLoad("achaea", "mapper", `export function start() {
  const a = wpmu.pkg.settings.open();
  const b = wpmu.pkg.settings.open("mapper");
  wpmu.events.raise("r", a, b);
}`)
	if r, ok := g.bus.find("r"); !ok || r.args[0] != true || r.args[1] != true {
		t.Fatalf("r %v %v; logs %v", r.args, ok, g.logs)
	}
	if strings.Join(opened, ",") != "mapper,mapper" {
		t.Errorf("opened %v", opened)
	}
}
