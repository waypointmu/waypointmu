// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/abi"
)

// fakePkgSettings is one package's settings: room_size (int, 1..9) and secret token.
type fakePkgSettings struct {
	vals    map[string]any
	watches map[int]func(string, any)
	n       int
}

func (f *fakePkgSettings) All() (map[string]any, error) {
	out := map[string]any{}
	for k, v := range f.vals {
		out[k] = v
	}
	return out, nil
}
func (f *fakePkgSettings) Get(k string) (any, error) {
	v, ok := f.vals[k]
	if !ok {
		return nil, errors.New("no setting " + k)
	}
	return v, nil
}
func (f *fakePkgSettings) Set(k string, v any) (any, error) {
	if _, ok := f.vals[k]; !ok {
		return nil, errors.New("no setting " + k)
	}
	if k == "room_size" {
		n, ok := v.(float64)
		if !ok || n < 1 || n > 9 {
			return nil, errors.New("room_size is 1 to 9")
		}
		v = int64(n)
	}
	f.vals[k] = v
	for _, w := range f.watches {
		w(k, v)
	}
	return v, nil
}
func (f *fakePkgSettings) Reset(k string) error { return nil }
func (f *fakePkgSettings) Schema() ([]map[string]any, error) {
	return []map[string]any{{"key": "room_size", "type": "int", "min": 1.0, "max": 9.0}, {"key": "token", "type": "string", "secret": true}}, nil
}
func (f *fakePkgSettings) Watch(fn func(string, any)) func() {
	f.n++
	id := f.n
	f.watches[id] = fn
	return func() { delete(f.watches, id) }
}

type pkgSettingsFakeHost struct {
	*fakeHost
	ps    *fakePkgSettings
	asked []string
}

func (h *pkgSettingsFakeHost) PkgSettings(world, owner string) (PkgSettings, bool) {
	h.asked = append(h.asked, world+"|"+owner)
	if owner != "pkg:mapper" {
		return nil, false
	}
	return h.ps, true
}

// TestLuaPkgSettings: wpmu.pkg.settings reads the package's own values, sets within the schema,
// hears changes after they happen, and is refused to scripts that are no package.
func TestLuaPkgSettings(t *testing.T) {
	base := newFakeHost()
	h := &pkgSettingsFakeHost{fakeHost: base, ps: &fakePkgSettings{vals: map[string]any{"room_size": int64(3), "token": "s3cret"}, watches: map[int]func(string, any){}}}
	rt := New(h, Options{Clock: base})
	base.rt = rt
	t.Cleanup(rt.Close)
	if err := rt.LoadString("pkg:mapper", `
		local s = wpmu.pkg.settings()
		wpmu.var.set("size", tostring(s.room_size))
		wpmu.var.set("token", wpmu.pkg.settings.get("token"))
		local ok, err = wpmu.pkg.settings.set("room_size", 12)
		wpmu.var.set("bad", tostring(ok) .. " " .. tostring(err))
		wpmu.var.set("set", tostring(wpmu.pkg.settings.set("room_size", 5)))
		wpmu.var.set("schema", wpmu.pkg.settings.schema()[1].key)
		heard = ""
		id = wpmu.pkg.settings.on(function(k, v) heard = heard .. k .. "=" .. tostring(v) .. ";" ; wpmu.var.set("heard", heard) end)
	`); err != nil {
		t.Fatal(err)
	}
	got := func(k string) string {
		return strings.Trim(rt.Inspect("", `wpmu.var.get("`+k+`")`).Values[0].Text, `"`)
	}
	if got("size") != "3" || got("token") != "s3cret" || got("set") != "5" || got("schema") != "room_size" {
		t.Errorf("size %s token %s set %s schema %s", got("size"), got("token"), got("set"), got("schema"))
	}
	if !strings.Contains(got("bad"), "nil room_size is 1 to 9") {
		t.Errorf("bad set: %s", got("bad"))
	}
	// the user changes a value: the handler runs after the change
	_, _ = h.ps.Set("room_size", 7.0)
	if got("heard") == "room_size=7;" {
		t.Error("handler ran inside the change")
	}
	base.advance(time.Millisecond)
	if got("heard") != "room_size=7;" {
		t.Errorf("heard: %q", got("heard"))
	}
	// unloading the package stops its handlers
	rt.Unload("pkg:mapper")
	if len(h.ps.watches) != 0 {
		t.Errorf("watches after unload: %d", len(h.ps.watches))
	}
	// a script that is no package gets nil and why
	if err := rt.LoadString("mine", `
		local v, err = wpmu.pkg.settings()
		wpmu.var.set("mine", tostring(v) .. " " .. tostring(err))
	`); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got("mine"), "nil wpmu.pkg.settings is for packages") {
		t.Errorf("non-package: %s", got("mine"))
	}
}

// TestLuaPkgSettingsUnavailable: without a host for it, packages hear why.
func TestLuaPkgSettingsUnavailable(t *testing.T) {
	base := newFakeHost()
	rt := New(base, Options{Clock: base})
	base.rt = rt
	t.Cleanup(rt.Close)
	if err := rt.LoadString("pkg:mapper", `
		local v, err = wpmu.pkg.settings.get("x")
		wpmu.var.set("r", tostring(v) .. " " .. tostring(err))
	`); err != nil {
		t.Fatal(err)
	}
	if r := rt.Inspect("", `wpmu.var.get("r")`).Values[0].Text; !strings.Contains(r, "not available in this client") {
		t.Errorf("%s", r)
	}
}

type luaFakeForms struct {
	opened  []abi.FormOpen
	updates []map[string]any
	closed  []string
}

func (f *luaFakeForms) Open(o abi.FormOpen) error { f.opened = append(f.opened, o); return nil }
func (f *luaFakeForms) Update(owner, id string, u map[string]any) error {
	f.updates = append(f.updates, u)
	return nil
}
func (f *luaFakeForms) Close(owner, id string) error { f.closed = append(f.closed, id); return nil }

type openFakeHost struct {
	*pkgSettingsFakeHost
	forms   *luaFakeForms
	manager []string
}

func (h *openFakeHost) Forms() abi.FormHost { return h.forms }
func (h *openFakeHost) OpenPackageManager(id string) error {
	h.manager = append(h.manager, id)
	return nil
}

func newOpenRig(t *testing.T) (*openFakeHost, *Runtime, *fakeHost) {
	base := newFakeHost()
	h := &openFakeHost{pkgSettingsFakeHost: &pkgSettingsFakeHost{fakeHost: base,
		ps: &fakePkgSettings{vals: map[string]any{"room_size": int64(3), "token": "s3cret"}, watches: map[int]func(string, any){}}}, forms: &luaFakeForms{}}
	rt := New(h, Options{Clock: base})
	base.rt = rt
	t.Cleanup(rt.Close)
	return h, rt, base
}

// TestLuaPkgSettingsOpen: wpmu.pkg.settings.open pops up a form of the caller's own package by default,
// one named when given, and says so for a script that is no package.
func TestLuaPkgSettingsOpen(t *testing.T) {
	h, rt, _ := newOpenRig(t)
	if err := rt.LoadString("pkg:mapper", `
		wpmu.pkg.settings.open()
		wpmu.pkg.settings.open("mapper")
	`); err != nil {
		t.Fatal(err)
	}
	if len(h.forms.opened) != 2 || h.forms.opened[0].Spec["title"] != "mapper settings" {
		t.Fatalf("opened %+v", h.forms.opened)
	}
	o := h.forms.opened[0]
	if o.Values["room_size"] != 3.0 {
		t.Errorf("values %v", o.Values)
	}
	_ = o.OnChange(map[string]any{"room_size": 6.0}, "room_size")
	if h.ps.vals["room_size"] != int64(6) {
		t.Errorf("applied %v", h.ps.vals)
	}
	if r := o.OnChange(map[string]any{"room_size": 12.0}, "room_size"); r["errors"] == nil {
		t.Errorf("12: %v", r)
	}
	_ = o.OnChange(nil, "manager")
	if len(h.manager) != 1 || h.manager[0] != "mapper" {
		t.Errorf("manager %v", h.manager)
	}
	if err := rt.LoadString("mine", `
		local v, err = wpmu.pkg.settings.open()
		wpmu.var.set("mine", tostring(v) .. " " .. tostring(err))
	`); err != nil {
		t.Fatal(err)
	}
	if r := rt.Inspect("", `wpmu.var.get("mine")`).Values[0].Text; !strings.Contains(r, "no package") {
		t.Errorf("non-package: %s", r)
	}
}

// TestLuaDialogForm: wpmu.dialog.form(spec, fn) calls fn({button, values, cancelled}) when the dialog
// closes; onChange runs while it is open; a bad spec is an error.
func TestLuaDialogForm(t *testing.T) {
	h, rt, base := newOpenRig(t)
	if err := rt.LoadString("pkg:mapper", `
		wpmu.dialog.form({ id = "f", title = "T", fields = {
			{ id = "name", kind = "text", value = "x" }, { id = "on", kind = "check" } },
			onChange = function(v, f) wpmu.var.set("chg", f .. "=" .. tostring(v.name)) return { message = "hi" } end },
			function(r) wpmu.var.set("res", r.button .. ":" .. r.values.name .. ":" .. tostring(r.cancelled)) end)
		wpmu.dialog.form.update("f", { message = "m" })
		local r, err = wpmu.dialog.form({ fields = { { id = "a", kind = "nope" } } }, function() end)
		wpmu.var.set("bad", tostring(r) .. " " .. tostring(err))
	`); err != nil {
		t.Fatal(err)
	}
	if len(h.forms.opened) != 1 || len(h.forms.updates) != 1 {
		t.Fatalf("opened %d updates %d", len(h.forms.opened), len(h.forms.updates))
	}
	o := h.forms.opened[0]
	if r := o.OnChange(map[string]any{"name": "yy"}, "name"); r["message"] != "hi" {
		t.Errorf("onChange %v", r)
	}
	o.Done(abi.FormResult{Button: "ok", Values: map[string]any{"name": "zz"}})
	base.advance(time.Millisecond)
	base.advance(time.Millisecond)
	got := func(k string) string {
		return strings.Trim(rt.Inspect("", `wpmu.var.get("`+k+`")`).Values[0].Text, `"`)
	}
	if got("chg") != "name=yy" || got("res") != "ok:zz:false" || !strings.Contains(got("bad"), "kind") {
		t.Errorf("chg %q res %q bad %q", got("chg"), got("res"), got("bad"))
	}
}
