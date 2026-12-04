// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"sort"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// wpmu.pkg.settings (docs/design/25-package-scope-activation.md 5.1, 6.2; phase H): a package's
// own settings, as its manifest declares them and the user sets them (/package settings, the
// Settings section). Only a package has them; a script that is not one gets nil and a reason.
//
//	values        = wpmu.pkg.settings()               -- {key = value, ...}, defaults filled in
//	value [, err] = wpmu.pkg.settings.get(key)
//	value [, err] = wpmu.pkg.settings.set(key, value)  -- checked against the schema; the value stored
//	ok [, err]    = wpmu.pkg.settings.reset([key])     -- back to the default (no key: every one)
//	list          = wpmu.pkg.settings.schema()         -- {{key, type, default, label, help, choices, min, max, secret, perWorld}, ...}
//	id            = wpmu.pkg.settings.on(function(key, value) ... end)  -- after each change, by the user or itself
//	ok            = wpmu.pkg.settings.off(id)
//
// Values are booleans, numbers and strings (a colour is "#rrggbb"). A secret is the package's to
// read; it is never shown to the user in lists.

// PkgSettings is a package's own settings as the host gives them (pkg/mpkg's *PackageSettings
// implements it).
type PkgSettings interface {
	All() (map[string]any, error)
	Get(key string) (any, error)
	Set(key string, v any) (any, error)
	Reset(key string) error
	Schema() ([]map[string]any, error)
	// Watch calls fn on the engine loop after a value changes; cancel stops it.
	Watch(fn func(key string, value any)) (cancel func())
}

// PkgSettingsHost is the optional part of the Host (or of an Extension, such as the Mudlet
// layer) behind wpmu.pkg.settings. owner is the package's runtime owner, "pkg:<id>".
type PkgSettingsHost interface {
	PkgSettings(world, owner string) (PkgSettings, bool)
}

type pkgWatch struct {
	id     int
	owner  string
	cancel func()
}

// removePkgWatches stops owner's handlers ("" every script's).
func (r *Runtime) removePkgWatches(owner string) {
	kept := r.pkgWatches[:0]
	for _, w := range r.pkgWatches {
		if owner != "" && w.owner != owner {
			kept = append(kept, w)
			continue
		}
		w.cancel()
	}
	r.pkgWatches = kept
}

func (r *Runtime) pkgSettingsHost() PkgSettingsHost {
	if h, ok := r.host.(PkgSettingsHost); ok {
		return h
	}
	for _, e := range r.exts {
		if h, ok := e.(PkgSettingsHost); ok {
			return h
		}
	}
	return nil
}

// pkgOwner is the package a call acts for: the script's own environment when it is a package's,
// else the owner of the running call (a package running in a shared environment, as Mudlet-mode
// packages do); "" when it is no package.
func (r *Runtime) pkgOwner(so *scriptEnv) string {
	if strings.HasPrefix(so.name, "pkg:") {
		return so.name
	}
	if strings.HasPrefix(r.cur.owner, "pkg:") {
		return r.cur.owner
	}
	return ""
}

// pkgTable is wpmu.pkg.
func (r *Runtime) pkgTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 1)
	t.RawSetString("settings", r.pkgSettingsTable(L, so))
	return t
}

func (r *Runtime) pkgSettingsTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 7)
	fail := func(L *glua.LState, msg string) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(msg))
		return 2
	}
	// with runs f with the calling package's settings
	with := func(f func(L *glua.LState, ps PkgSettings, owner string) int) *glua.LFunction {
		return L.NewFunction(func(L *glua.LState) int {
			owner := r.pkgOwner(so)
			if owner == "" {
				return fail(L, "wpmu.pkg.settings is for packages: this script is not one")
			}
			h := r.pkgSettingsHost()
			if h == nil {
				return fail(L, "package settings are not available in this client")
			}
			ps, ok := h.PkgSettings(r.cur.world, owner)
			if !ok || ps == nil {
				return fail(L, strings.TrimPrefix(owner, "pkg:")+" is not in the package library")
			}
			return f(L, ps, owner)
		})
	}
	all := with(func(L *glua.LState, ps PkgSettings, _ string) int {
		vs, err := ps.All()
		if err != nil {
			return fail(L, err.Error())
		}
		out := L.CreateTable(0, len(vs))
		keys := make([]string, 0, len(vs))
		for k := range vs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out.RawSetString(k, toLua(L, vs[k]))
		}
		L.Push(out)
		return 1
	})
	t.RawSetString("all", all)
	t.RawSetString("get", with(func(L *glua.LState, ps PkgSettings, _ string) int {
		v, err := ps.Get(L.CheckString(1))
		if err != nil {
			return fail(L, err.Error())
		}
		L.Push(toLua(L, v))
		return 1
	}))
	t.RawSetString("set", with(func(L *glua.LState, ps PkgSettings, _ string) int {
		key := L.CheckString(1)
		var v any
		switch x := L.CheckAny(2).(type) {
		case glua.LBool:
			v = bool(x)
		case glua.LNumber:
			v = float64(x)
		case glua.LString:
			v = string(x)
		default:
			L.ArgError(2, "boolean, number or string expected")
		}
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		got, err := ps.Set(key, v)
		if err != nil {
			return fail(L, err.Error())
		}
		L.Push(toLua(L, got))
		return 1
	}))
	t.RawSetString("reset", with(func(L *glua.LState, ps PkgSettings, _ string) int {
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		if err := ps.Reset(L.OptString(1, "")); err != nil {
			return fail(L, err.Error())
		}
		L.Push(glua.LTrue)
		return 1
	}))
	t.RawSetString("schema", with(func(L *glua.LState, ps PkgSettings, _ string) int {
		specs, err := ps.Schema()
		if err != nil {
			return fail(L, err.Error())
		}
		out := L.CreateTable(len(specs), 0)
		for _, s := range specs {
			out.Append(toLua(L, s))
		}
		L.Push(out)
		return 1
	}))
	t.RawSetString("on", with(func(L *glua.LState, ps PkgSettings, owner string) int {
		fn := L.CheckFunction(1)
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		world, gen := r.cur.world, r.gen
		cancel := ps.Watch(func(key string, value any) {
			// after the change, never inside it: a handler that sets a value does not re-enter
			r.host.Schedule(0, func() {
				if r.gen != gen || r.closed {
					return
				}
				_, _ = r.Call(CallHandler, owner, world, fn, glua.LString(key), toLua(r.L, value))
			})
		})
		r.pkgWatchN++
		r.pkgWatches = append(r.pkgWatches, pkgWatch{id: r.pkgWatchN, owner: owner, cancel: cancel})
		L.Push(glua.LNumber(r.pkgWatchN))
		return 1
	}))
	t.RawSetString("off", L.NewFunction(func(L *glua.LState) int {
		id := L.CheckInt(1)
		owner := r.pkgOwner(so)
		for i, w := range r.pkgWatches {
			if w.id == id && w.owner == owner {
				w.cancel()
				r.pkgWatches = append(r.pkgWatches[:i:i], r.pkgWatches[i+1:]...)
				L.Push(glua.LTrue)
				return 1
			}
		}
		L.Push(glua.LFalse)
		return 1
	}))
	// wpmu.pkg.settings() is all() (all reads no arguments, so the table passed first is ignored)
	mt := L.CreateTable(0, 1)
	mt.RawSetString("__call", all)
	L.SetMetatable(t, mt)
	return t
}
