// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/abi"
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

type fakeForms struct {
	opened  []abi.FormOpen
	updates []map[string]any
	closed  []string
}

func (f *fakeForms) Open(o abi.FormOpen) error {
	f.opened = append(f.opened, o)
	return nil
}
func (f *fakeForms) Update(owner, id string, u map[string]any) error {
	f.updates = append(f.updates, u)
	return nil
}
func (f *fakeForms) Close(owner, id string) error { f.closed = append(f.closed, id); return nil }

// TestJSDialogForm: wpmu.dialog.form validates the spec, hears changes through onChange (and may answer
// errors), answers {button, values, cancelled} when the dialog closes, and update/close reach the host.
func TestJSDialogForm(t *testing.T) {
	ff := &fakeForms{}
	g := newRig(t, func(o *Options) { o.Form = ff })
	g.mustLoad("achaea", "mapper", `export function start() {
  wpmu.dialog.form({ id: "f", title: "T", fields: [
    { id: "name", kind: "text", label: "Name", value: "x", required: true },
    { id: "n", kind: "number", min: 1, max: 5, value: 2 },
    { id: "mode", kind: "choice", options: ["a", "b"] }],
    onChange: (v, f) => { wpmu.events.raise("chg", f, v.name); return { errors: { name: "bad" } }; } })
    .then((r) => wpmu.events.raise("res", r.button, r.values.name, r.cancelled));
  wpmu.dialog.form.update("f", { message: "m" });
  wpmu.dialog.form.close("f");
  let bad = "";
  wpmu.dialog.form({ fields: [{ id: "a", kind: "nope" }] }).catch((e) => { bad = String(e); wpmu.events.raise("bad", bad); });
}`)
	if len(ff.opened) != 1 {
		t.Fatalf("opened %d; logs %v", len(ff.opened), g.logs)
	}
	o := ff.opened[0]
	if o.Owner != "mapper" || o.Spec["title"] != "T" || o.Values["name"] != "x" || o.Values["n"] != 2.0 || o.Values["mode"] != "a" || o.Spec["live"] != true {
		t.Errorf("open %+v", o)
	}
	if len(o.Spec["buttons"].([]any)) != 2 {
		t.Errorf("default buttons: %v", o.Spec["buttons"])
	}
	if r := o.OnChange(map[string]any{"name": "yy"}, "name"); r["errors"] == nil {
		t.Errorf("onChange answer %v", r)
	}
	g.loop.RunUntilIdle()
	if c, ok := g.bus.find("chg"); !ok || c.args[0] != "name" || c.args[1] != "yy" {
		t.Errorf("chg %v %v", c.args, ok)
	}
	if len(ff.updates) != 1 || ff.updates[0]["message"] != "m" || len(ff.closed) != 1 || ff.closed[0] != "f" {
		t.Errorf("updates %v closed %v", ff.updates, ff.closed)
	}
	o.Done(abi.FormResult{Button: "ok", Values: map[string]any{"name": "zz"}})
	g.loop.RunUntilIdle()
	if r, ok := g.bus.find("res"); !ok || r.args[0] != "ok" || r.args[1] != "zz" || r.args[2] != false {
		t.Errorf("res %v %v; logs %v", r.args, ok, g.logs)
	}
	if b, ok := g.bus.find("bad"); !ok || !strings.Contains(b.args[0].(string), "kind") {
		t.Errorf("bad spec: %v %v", b.args, ok)
	}
}

// TestJSDialogFormUnavailable: a client without form dialogs says so.
func TestJSDialogFormUnavailable(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("achaea", "map", `export function start() {
  wpmu.dialog.form({ title: "x" }).catch((e) => wpmu.events.raise("r", String(e)));
}`)
	g.loop.RunUntilIdle()
	if r, ok := g.bus.find("r"); !ok || !strings.Contains(r.args[0].(string), "not available") {
		t.Errorf("%v %v", r.args, ok)
	}
}

// TestJSPkgSettingsOpen: wpmu.pkg.settings.open() pops up a form of the settings the manifest
// declares, applied as they change; Reset puts the defaults back.
func TestJSPkgSettingsOpen(t *testing.T) {
	m := mpkg.NewManager(mpkg.Options{DataDir: t.TempDir()})
	specs, err := pkg.ParseSettings(json.RawMessage(`[{"key": "size", "type": "int", "default": 3, "min": 1, "max": 9, "label": "Size"},
	  {"key": "style", "type": "choice", "choices": ["plain", "fancy"], "default": "plain"}, {"key": "on", "type": "bool", "default": true}]`))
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
	ff := &fakeForms{}
	var manager []string
	g := newRig(t, func(o *Options) {
		o.Form = ff
		o.OpenPackageManager = func(id string) error { manager = append(manager, id); return nil }
		o.PkgSettings = func(world string, p perm.Principal) (PkgSettings, bool) {
			ps, ok := m.PackageSettings(world, p.ID)
			if !ok {
				return nil, false
			}
			return ps, true
		}
	})
	g.mustLoad("achaea", "mapper", `export function start() {
  wpmu.events.raise("r", wpmu.pkg.settings.open());
  wpmu.events.raise("r2", wpmu.pkg.settings.open("mapper"));
}`)
	if r, ok := g.bus.find("r"); !ok || r.args[0] != true {
		t.Fatalf("r %v %v; logs %v", r.args, ok, g.logs)
	}
	if len(ff.opened) != 2 {
		t.Fatalf("opened %d", len(ff.opened))
	}
	o := ff.opened[0]
	if o.Spec["title"] != "mapper settings" || o.Values["size"] != 3.0 || o.Values["style"] != "plain" || o.Values["on"] != true {
		t.Fatalf("form %+v %v", o.Spec, o.Values)
	}
	// a change applies at once; an out-of-range one is refused with a message on the field
	_ = o.OnChange(map[string]any{"size": 7.0}, "size")
	if v, _, _ := m.Setting("achaea", "mapper", "size"); v != int64(7) {
		t.Errorf("size after change: %v", v)
	}
	if r := o.OnChange(map[string]any{"size": 12.0}, "size"); r["errors"].(map[string]any)["size"] == "" {
		t.Errorf("12: %v", r)
	}
	// Reset to defaults, and the link to the Package Manager
	r := o.OnChange(map[string]any{}, "reset")
	if r["values"].(map[string]any)["size"] != 3.0 {
		t.Errorf("reset: %v", r)
	}
	_ = o.OnChange(map[string]any{}, "manager")
	if len(manager) != 1 || manager[0] != "mapper" {
		t.Errorf("manager %v", manager)
	}
}
