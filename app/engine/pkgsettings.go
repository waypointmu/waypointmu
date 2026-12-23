// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// pkgsettings.go: package settings (waypointmu docs/design/25, 5.1 "As built (phase H)"). A
// package's declared settings are read by its scripts (wpmu.pkg.settings in Lua and JS, over the
// package manager) and set by the player in the Package Manager's Settings section or with
// /package settings. Secrets are never shown or sent to the window, and a /package settings line
// that sets one is not kept in the input history.

import (
	"errors"
	"strings"

	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// PkgSettings implements lua.PkgSettingsHost for native Lua: a package's own settings in its world
// (the Mudlet layer answers for Mudlet mode itself).
func (h luaHost) PkgSettings(world, owner string) (lua.PkgSettings, bool) {
	if world == "" {
		world = h.w
	}
	ps, ok := h.e.pkgManager().PackageSettings(world, owner)
	if !ok || ps == nil {
		return nil, false
	}
	return ps, true
}

// jsPkgSettings is js.Options.PkgSettings: a package realm's own settings ("pkg:<id>").
func (e *Engine) jsPkgSettings(world string, p perm.Principal) (js.PkgSettings, bool) {
	if p.Kind == perm.User || p.ID == "" {
		return nil, false
	}
	ps, ok := e.pkgManager().PackageSettings(world, "pkg:"+p.ID)
	if !ok || ps == nil {
		return nil, false
	}
	return ps, true
}

// PackageSettings is a package's Settings section in world ("" its client-wide values): the
// schema with the values in force, secrets masked (mpkg.Manager.Settings).
func (e *Engine) PackageSettings(world, id string) (mpkg.SettingsView, error) {
	world = e.actWorld(world)
	var v mpkg.SettingsView
	var err error
	_ = e.Do(func() { v, err = e.pkgManager().Settings(world, id) })
	if v.Fields == nil {
		v.Fields = []mpkg.SettingField{}
	}
	return v, err
}

// SetPackageSetting sets one value as the player typed it (checked against the schema). The answer
// is the Settings section again: a secret's value is never sent back.
func (e *Engine) SetPackageSetting(world, id, key, text string) (mpkg.SettingsView, error) {
	var err error
	_ = e.Do(func() { _, err = e.pkgManager().SetSettingText(world, id, key, text) })
	if err != nil {
		return mpkg.SettingsView{}, err
	}
	return e.PackageSettings(world, id)
}

// ResetPackageSettings puts settings back to their defaults (no keys: every one).
func (e *Engine) ResetPackageSettings(world, id string, keys []string) (mpkg.SettingsView, error) {
	var err error
	_ = e.Do(func() { err = e.pkgManager().ResetSettings(world, id, keys...) })
	if err != nil {
		return mpkg.SettingsView{}, err
	}
	return e.PackageSettings(world, id)
}

// SetsSecretSetting reports whether text, typed in world, is a /package settings line that sets a
// secret: it must not enter the input history.
func (e *Engine) SetsSecretSetting(world, text string) bool {
	var secret bool
	_ = e.Do(func() { secret = e.setsSecretSetting(world, text) })
	return secret
}

func (e *Engine) setsSecretSetting(world, text string) bool {
	f := strings.Fields(strings.TrimSpace(text))
	if len(f) < 3 || !(strings.EqualFold(f[0], "/package") || strings.EqualFold(f[0], "/pkg")) ||
		!strings.EqualFold(f[1], "settings") {
		return false
	}
	var id string
	var rest []string
	for i := 2; i < len(f); i++ {
		switch {
		case f[i] == "-g":
			world = ""
		case f[i] == "-w" && i+1 < len(f):
			i++
			world = f[i]
		case strings.HasPrefix(f[i], "-w") && len(f[i]) > 2:
			world = f[i][2:]
		case id == "":
			id = f[i]
		default:
			rest = append(rest, f[i])
		}
	}
	if id == "" || len(rest) == 0 || strings.EqualFold(rest[0], "reset") {
		return false
	}
	var keys []string
	if strings.Contains(rest[0], "=") {
		for _, kv := range rest {
			if k, _, ok := strings.Cut(kv, "="); ok {
				keys = append(keys, k)
			}
		}
	} else if len(rest) >= 2 {
		keys = []string{rest[0]}
	}
	if len(keys) == 0 {
		return false
	}
	m := e.pkgManager()
	secrets := map[string]bool{}
	for _, w := range []string{world, ""} {
		if v, err := m.Settings(w, id); err == nil {
			for _, fl := range v.Fields {
				if fl.Secret {
					secrets[strings.ToLower(fl.Key)] = true
				}
			}
		}
	}
	for _, k := range keys {
		if secrets[strings.ToLower(k)] {
			return true
		}
	}
	return false
}

// OpenPackageSettings asks the window to open the Package Manager on package id's Settings section
// (wpmu.pkg.settings.open; the dialog event of name "packages" with the package and section).
func (e *Engine) OpenPackageSettings(id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("a package id expected")
	}
	e.emitOnce("", "dialog", map[string]any{"name": "packages", "args": id, "section": "settings"})
	return nil
}

// OpenPackageSettings is wpmu.pkg.settings.open for native Lua.
func (h luaHost) OpenPackageSettings(id string) error { return h.e.OpenPackageSettings(id) }
