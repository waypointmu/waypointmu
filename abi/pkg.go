// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import "errors"

// PkgSettings is a package's own settings as the client gives them (pkg/mpkg's *PackageSettings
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

// wpmu.pkg.settings (docs/design/25-package-scope-activation.md 5.1, 6.2): the package's own
// settings, as its manifest declares them and the user sets them (/package settings, the Settings
// section). The engines give the caller's settings through Hosts.PkgSettings (an error for a
// script that is no package or a client without them).
func pkgSettingsOf(c Ctx) (PkgSettings, error) {
	f := c.Hosts().PkgSettings
	if f == nil {
		return nil, errors.New("package settings are not available in this client")
	}
	return f()
}

func init() {
	with := func(f func(c Ctx, ps PkgSettings, a Args) (any, error)) func(Ctx, Args) (any, error) {
		return func(c Ctx, a Args) (any, error) {
			ps, err := pkgSettingsOf(c)
			if err != nil {
				return nil, err
			}
			return f(c, ps, a)
		}
	}
	Register(
		&Entry{Path: "pkg.settings", Kind: Sync, Result: "object", LuaAliases: []string{"pkg.settings.all"},
			PermDoc: "none (a package's own)",
			Doc:     "Returns the package's settings as {key: value}, defaults filled in. The members get, set, reset, schema, on and off work on one setting or the whole.",
			Handler: with(func(_ Ctx, ps PkgSettings, _ Args) (any, error) { return ps.All() })},
		&Entry{Path: "pkg.settings.get", Kind: Sync, Params: []Param{{Name: "key", Type: "string"}}, Result: "any",
			PermDoc: "none (a package's own)",
			Doc:     "Returns the value of one setting.",
			Handler: with(func(_ Ctx, ps PkgSettings, a Args) (any, error) { return ps.Get(a.Str(0)) })},
		&Entry{Path: "pkg.settings.set", Kind: Sync, Params: []Param{{Name: "key", Type: "string"}, {Name: "value", Type: "any"}}, Result: "any", Effects: true,
			PermDoc: "none (a package's own)",
			Doc:     "Sets one setting (checked against the manifest's schema) and returns the value stored; an invalid value is an error. Values are booleans, numbers and strings (a colour is \"#rrggbb\").",
			Handler: with(func(_ Ctx, ps PkgSettings, a Args) (any, error) {
				switch a.at(1).(type) {
				case bool, float64, string:
				default:
					return nil, errors.New("pkg.settings.set: a boolean, number or string expected")
				}
				return ps.Set(a.Str(0), a.at(1))
			})},
		&Entry{Path: "pkg.settings.reset", Kind: Sync, Params: []Param{{Name: "key", Type: "string", Optional: true}}, Result: "", Effects: true,
			PermDoc: "none (a package's own)",
			Doc:     "Puts one setting (no key: every one) back to its default.",
			Handler: with(func(_ Ctx, ps PkgSettings, a Args) (any, error) { return nil, ps.Reset(a.Str(0)) })},
		&Entry{Path: "pkg.settings.schema", Kind: Sync, Result: "array",
			PermDoc: "none (a package's own)",
			Doc:     "Returns the manifest's schema: [{key, type, default, label, help, choices, min, max, secret, perWorld}].",
			Handler: with(func(_ Ctx, ps PkgSettings, _ Args) (any, error) { return ps.Schema() })},
		&Entry{Path: "pkg.settings.open", Kind: Sync, Params: []Param{{Name: "packageId", Type: "string", Optional: true, Doc: "The package whose settings to show; default: the calling package."}}, Result: "boolean", Effects: true,
			PermDoc: "none for the package's own; ui:client for another package's",
			Doc:     "Pops up the settings dialog of a package (default: the calling package) and returns true: the form of the settings its manifest declares, per world where they are, applied as they are changed; the dialog links to the package's page in the Package Manager.",
			Handler: func(c Ctx, a Args) (any, error) {
				h := c.Hosts()
				if h.OpenPkgSettings == nil {
					return nil, errors.New("the Package Manager is not available in this client")
				}
				own := ""
				if h.PkgID != nil {
					own = h.PkgID()
				}
				id := a.Str(0)
				if id == "" {
					id = own
				}
				if id == "" {
					return nil, errors.New("pkg.settings.open: a package id expected (this script is no package)")
				}
				if id != own {
					if err := c.Check("ui:client"); err != nil {
						return nil, err
					}
				}
				if err := h.OpenPkgSettings(id); err != nil {
					return nil, err
				}
				return true, nil
			}},
		&Entry{Path: "pkg.settings.on", Kind: Sync, Params: []Param{{Name: "fn", Type: "function"}}, Result: "number", Effects: true, Tier: Shaped, Shapes: []string{"callback", "handle"},
			PermDoc: "none (a package's own)",
			Doc:     "Calls fn(key, value) after each change, by the player or the package; returns a handle for pkg.settings.off.",
			Handler: with(func(c Ctx, ps PkgSettings, a Args) (any, error) {
				fn, ok := a.at(0).(Func)
				if !ok {
					return nil, errors.New("on(fn): fn must be a function")
				}
				cancel := ps.Watch(func(key string, value any) {
					// after the change, never inside it: a handler that sets a value does not re-enter
					c.Post(func() {
						if c.Active() {
							_, _ = fn.Call(key, value)
						}
					})
				})
				return c.Hold(cancel), nil
			})},
		&Entry{Path: "pkg.settings.off", Kind: Sync, Params: []Param{{Name: "handle", Type: "number"}}, Result: "boolean",
			PermDoc: "none (a package's own)",
			Doc:     "Stops a handler made with pkg.settings.on; true when there was one.",
			Handler: func(c Ctx, a Args) (any, error) { return c.Release(int(a.Num(0))), nil }},
	)
}
