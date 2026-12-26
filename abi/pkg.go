// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"
	"strings"
)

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
			Doc:     "Pops up the settings dialog of a package (default: the calling package) and returns true: a form (dialog.form) of the settings its manifest declares, applied as they are changed, with Reset to defaults and a link to the package's page in the Package Manager. Returns true at once; the dialog stays open until the player closes it.",
			Handler: func(c Ctx, a Args) (any, error) {
				h := c.Hosts()
				if h.Form == nil || c.Front() == "tui" {
					return nil, errors.New("dialogs are not available in this client")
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
				var ps PkgSettings
				var err error
				if id == own {
					ps, err = pkgSettingsOf(c)
				} else {
					if err = c.Check("ui:client"); err != nil {
						return nil, err
					}
					if h.PkgSettingsOf == nil {
						return nil, errors.New("package settings are not available in this client")
					}
					ps, err = h.PkgSettingsOf(id)
				}
				if err != nil {
					return nil, err
				}
				o, err := PackageSettingsForm(id, ps, h.OpenPkgManager)
				if err != nil {
					return nil, err
				}
				o.World, o.Owner = c.World(), strings.TrimPrefix(c.Owner(), "pkg:")
				if err := h.Form.Open(o); err != nil && !errors.Is(err, ErrFormOpen) {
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
		&Entry{Path: "pkg.on", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}, {Name: "fn", Type: "function"}}, Result: "number", Tier: Shaped, Shapes: []string{"callback", "handle"},
			PermDoc: "none (a package's own)",
			Doc:     "Calls fn(...args) when a script of this same package raises the name with pkg.raise; returns a handle for pkg.off. No other package can listen or raise there.",
			Handler: func(c Ctx, a Args) (any, error) {
				fn, ok := a.at(1).(Func)
				if !ok {
					return nil, errors.New("pkg.on(name, fn): fn must be a function")
				}
				bus, ch, err := channelOf(c)
				if err != nil {
					return nil, err
				}
				return c.Hold(ch.Listen(bus, a.Str(0), func(ev ...any) { _, _ = fn.Call(ev...) })), nil
			}},
		&Entry{Path: "pkg.off", Kind: Sync, Params: []Param{{Name: "handle", Type: "number"}}, Result: "",
			PermDoc: "none (a package's own)",
			Doc:     "Stops a handler made with pkg.on.",
			Handler: func(c Ctx, a Args) (any, error) { c.Release(int(a.Num(0))); return nil, nil }},
		&Entry{Path: "pkg.raise", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}, {Name: "...args", Type: "any", Optional: true}}, Result: "", Effects: true,
			PermDoc: "none (a package's own)",
			Doc:     "Raises an event for this package's own scripts, its entry and its also scripts, in either language: every pkg.on handler of that name runs with the arguments before this returns. While a package with also scripts is starting, a raise nobody listens for yet (and later ones of that name) is held, up to 64 events and 1 MiB, and delivered in order when all its scripts have started; after that nothing is kept.",
			Handler: func(c Ctx, a Args) (any, error) {
				bus, ch, err := channelOf(c)
				if err != nil {
					return nil, err
				}
				var rest []any
				if len(a) > 1 {
					if rest, err = eventArgs(a[1:]); err != nil {
						return nil, fmt.Errorf("pkg.raise: %w", err)
					}
				}
				if err := ch.Raise(bus, a.Str(0), rest); err != nil {
					return nil, fmt.Errorf("pkg.raise: %w", err)
				}
				return nil, nil
			}},
	)
}

// ErrFormOpen: a form with that id is already open for the owner (wpmu.pkg.settings.open leaves it be).
var ErrFormOpen = errors.New("that form is already open")

// PackageSettingsForm is the form of package id's settings: one field per manifest setting, applied to
// ps as each changes, with Reset to defaults and (when open is not nil) a link to the Package Manager.
func PackageSettingsForm(id string, ps PkgSettings, open func(id string) error) (FormOpen, error) {
	schema, err := ps.Schema()
	if err != nil {
		return FormOpen{}, err
	}
	all, err := ps.All()
	if err != nil {
		return FormOpen{}, err
	}
	var fields []any
	kinds := map[string]string{}
	for _, s := range schema {
		key, _ := s["key"].(string)
		if key == "" {
			continue
		}
		typ, _ := s["type"].(string)
		f := map[string]any{"id": key, "label": key, "value": all[key]}
		if l, _ := s["label"].(string); l != "" {
			f["label"] = l
		}
		if h, _ := s["help"].(string); h != "" {
			f["help"] = h
		}
		switch typ {
		case "bool", "boolean":
			f["kind"] = "check"
		case "int", "integer", "float", "number":
			f["kind"] = "number"
			if v, ok := all[key].(int64); ok {
				f["value"] = float64(v)
			}
			for _, k := range []string{"min", "max"} {
				if n, ok := toFloat(s[k]); ok {
					f[k] = n
				}
			}
			// a bounded whole number is a slider
			lo, okLo := f["min"].(float64)
			hi, okHi := f["max"].(float64)
			if (typ == "int" || typ == "integer") && okLo && okHi && hi > lo && hi-lo <= 200 {
				f["kind"] = "range"
			}
		case "choice", "enum":
			f["kind"] = "choice"
			if ch, ok := s["choices"].([]string); ok {
				opts := make([]any, len(ch))
				for i, c := range ch {
					opts[i] = c
				}
				f["options"] = opts
			} else if ch, ok := s["choices"].([]any); ok {
				f["options"] = ch
			}
			if v, ok := all[key]; ok {
				f["value"] = fmt.Sprint(v)
			}
		case "colour", "color":
			f["kind"] = "color"
		default:
			f["kind"] = "text"
			if sec, _ := s["secret"].(bool); sec {
				f["kind"] = "password"
			}
			if v, ok := all[key]; ok && v != nil {
				f["value"] = fmt.Sprint(v)
			}
		}
		kinds[key] = fmt.Sprint(f["kind"]) + "/" + typ
		fields = append(fields, f)
	}
	buttons := []any{map[string]any{"id": "reset", "label": "Reset to defaults", "keepOpen": true}}
	if open != nil {
		buttons = append(buttons, map[string]any{"id": "manager", "label": "Open in Package Manager", "keepOpen": true})
	}
	buttons = append(buttons, map[string]any{"id": "done", "label": "Done", "default": true, "cancel": true})
	spec, values, err := NormalizeForm(map[string]any{"title": id + " settings", "fields": fields, "buttons": buttons,
		"description": "Changes apply as you make them.", "live": true, "package": id})
	if err != nil {
		return FormOpen{}, err
	}
	spec["id"] = "pkg-settings:" + id
	refresh := func() map[string]any {
		cur, err := ps.All()
		if err != nil {
			return nil
		}
		vals := map[string]any{}
		for k := range kinds {
			v := cur[k]
			if n, ok := v.(int64); ok {
				v = float64(n)
			} else if strings.HasPrefix(kinds[k], "choice") || strings.HasPrefix(kinds[k], "text") || strings.HasPrefix(kinds[k], "password") {
				if v != nil {
					v = fmt.Sprint(v)
				}
			}
			vals[k] = v
		}
		return vals
	}
	return FormOpen{Spec: spec, Values: values,
		OnChange: func(vals map[string]any, field string) map[string]any {
			switch field {
			case "reset":
				if err := ps.Reset(""); err != nil {
					return map[string]any{"message": err.Error()}
				}
				return map[string]any{"values": refresh(), "message": "Every setting is back to its default."}
			case "manager":
				if open != nil {
					_ = open(id)
				}
				return nil
			}
			if _, ok := kinds[field]; !ok {
				return nil
			}
			v := vals[field]
			switch v.(type) {
			case bool, float64, string:
			default:
				return map[string]any{"errors": map[string]any{field: "not a value this setting takes"}}
			}
			if _, err := ps.Set(field, v); err != nil {
				return map[string]any{"errors": map[string]any{field: err.Error()}, "values": map[string]any{field: refresh()[field]}}
			}
			return map[string]any{"errors": map[string]any{field: ""}}
		}}, nil
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}
