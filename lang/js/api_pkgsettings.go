// SPDX-License-Identifier: GPL-3.0-or-later

package js

import "errors"

// wpmu.pkg.settings (docs/design/25-package-scope-activation.md 5.1, 6.2; phase H): the package's
// own settings, as its manifest declares them and the user sets them (/package settings, the
// Settings section).
//
//	wpmu.pkg.settings()                  // -> {key: value, ...}, defaults filled in
//	wpmu.pkg.settings.get(key)           // -> the value
//	wpmu.pkg.settings.set(key, value)    // -> the value stored (checked against the schema; throws when refused)
//	wpmu.pkg.settings.reset(key?)        // back to the default (no key: every one)
//	wpmu.pkg.settings.schema()           // -> [{key, type, default, label, help, choices, min, max, secret, perWorld}]
//	wpmu.pkg.settings.on((key, value) => ...)  // -> handle; after each change, by the user or the package
//	wpmu.pkg.settings.off(handle)
//
// Where they come from is Options.PkgSettings; without it every call throws "package settings
// are not available in this client".
var pkgSettingsAPI = []APIEntry{
	{"pkg.settings", Sync, nil}, // before its members: the prelude hangs them on this function
	{"pkg.settings.get", Sync, []string{"key"}},
	{"pkg.settings.set", Sync, []string{"key", "value"}},
	{"pkg.settings.reset", Sync, []string{"key"}},
	{"pkg.settings.schema", Sync, nil},
	{"pkg.settings.on", Sync, []string{"fn"}},
	{"pkg.settings.off", Sync, []string{"handle"}},
}

// PkgSettings is a package's own settings as the client gives them (pkg/mpkg's
// *PackageSettings implements it).
type PkgSettings interface {
	All() (map[string]any, error)
	Get(key string) (any, error)
	Set(key string, v any) (any, error)
	Reset(key string) error
	Schema() ([]map[string]any, error)
	// Watch calls fn on the engine loop after a value changes; cancel stops it.
	Watch(fn func(key string, value any)) (cancel func())
}

var errNoPkgSettings = errors.New("package settings are not available in this client")

func (r *Realm) pkgSettings() (PkgSettings, error) {
	o := r.rt.rs.o
	if o.PkgSettings == nil {
		return nil, errNoPkgSettings
	}
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	ps, ok := o.PkgSettings(r.rt.world, p)
	if !ok || ps == nil {
		return nil, errors.New(r.id + " is not in the package library")
	}
	return ps, nil
}

func init() {
	API = append(API, pkgSettingsAPI...)
	with := func(f func(r *Realm, ps PkgSettings, a args) (any, error)) syncFn {
		return func(r *Realm, a args) (any, error) {
			ps, err := r.pkgSettings()
			if err != nil {
				return nil, err
			}
			return f(r, ps, a)
		}
	}
	fns := map[string]syncFn{
		"pkg.settings": with(func(_ *Realm, ps PkgSettings, _ args) (any, error) { return ps.All() }),
		"pkg.settings.get": with(func(_ *Realm, ps PkgSettings, a args) (any, error) {
			return ps.Get(a.str(0))
		}),
		"pkg.settings.set": with(func(_ *Realm, ps PkgSettings, a args) (any, error) {
			return ps.Set(a.str(0), a.any(1))
		}),
		"pkg.settings.reset": with(func(_ *Realm, ps PkgSettings, a args) (any, error) {
			return nil, ps.Reset(a.str(0))
		}),
		"pkg.settings.schema": with(func(_ *Realm, ps PkgSettings, _ args) (any, error) { return ps.Schema() }),
		"pkg.settings.on": with(func(r *Realm, ps PkgSettings, a args) (any, error) {
			cb, err := a.cb(0)
			if err != nil {
				return nil, errors.New("on(fn): fn must be a function")
			}
			o := r.rt.rs.o
			cancel := ps.Watch(func(key string, value any) {
				// after the change, never inside it: a handler that sets a value does not re-enter
				o.Loop.Post(o.Src, func() {
					if !r.closed {
						_, _ = r.fire(callHandler, "pkg.settings change", cb, key, value)
					}
				})
			})
			r.nextSub++
			h := r.nextSub
			r.subs[h] = cancel
			return h, nil
		}),
		"pkg.settings.off": func(r *Realm, a args) (any, error) {
			h := int(a.num(0))
			_, ok := r.subs[h]
			r.unsubscribe(h)
			return ok, nil
		},
	}
	for k, v := range fns {
		syncFns[k] = v
	}
}
