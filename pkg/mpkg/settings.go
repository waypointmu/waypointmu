// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/pkg"
)

// Package settings (docs/design/25 5.1 "Package settings", phase H). A package's manifest
// declares its settings (pkg.SettingSpec: typed, with defaults, labels, help, bounds, choices,
// secret); the schema is checked at install and kept on its library version (LibVersion.
// Settings; an extension's extension.json is read when its version has none). The values are the
// user's, stored beside the package's per-world data and never in the library copy:
//
//	world package          <data>/packages/<world>/data/<id>.settings.json
//	client-wide package    <data>/packages/global/<id>.settings.json
//	                       (a perWorld setting of a client-wide package: the world's file)
//
// Only values the user (or the package) set are stored; the rest read as their defaults. A value
// a later version's schema no longer accepts reads as the default and stays in the file. The
// package reads and changes its own values through wpmu.pkg.settings (Lua and JS), the user
// through /package settings and the Settings section (Settings, a view with secrets masked).
// A Mudlet package has no schema: it keeps its settings itself (25 5.1).

// NoSettingsNote is what the Settings section and /package settings say of a Mudlet package.
const NoSettingsNote = "This package keeps its settings itself (its files)."

// SettingField is one setting as the Settings section shows it.
type SettingField struct {
	pkg.SettingSpec
	// Value is the value in force (the default when IsSet is false); nil for a secret.
	Value any `json:"value,omitempty"`
	// IsSet: a value is stored (not the default).
	IsSet bool `json:"isSet"`
	// World is where the value is kept: the world, "" client-wide.
	World string `json:"world,omitempty"`
}

// SettingsView is what a GUI needs to draw a package's Settings section, and what ext.head's
// settings read answers: the schema with the values in force. Secrets are masked (Value nil).
type SettingsView struct {
	ID     string         `json:"id"`
	Kind   string         `json:"kind"`
	Scope  string         `json:"scope"`
	World  string         `json:"world,omitempty"` // the world asked about ("" client-wide)
	Fields []SettingField `json:"fields"`
	// Note replaces the fields when there are none: a Mudlet package keeps its settings itself;
	// a package that declares none says so.
	Note string `json:"note,omitempty"`
}

// SettingChange is a value that changed (set or reset); World is where it is kept ("" client-wide).
type SettingChange struct {
	World, ID, Key string
	Value          any // the value now in force
	Secret         bool
}

type settingsFile struct {
	Schema int            `json:"schema"`
	Values map[string]any `json:"values"`
}

type settingsCache struct {
	values map[string]any
	mod    time.Time
	size   int64
}

type settingWatch struct {
	id int
	fn func(SettingChange)
}

// settingsPath is where a package's values in place are kept (place "" client-wide).
func (m *Manager) settingsPath(place, id string) string {
	if place == "" {
		return filepath.Join(m.o.DataDir, "packages", "global", id+".settings.json")
	}
	return filepath.Join(m.o.DataDir, "packages", SafeWorld(place), "data", id+".settings.json")
}

// settingsSchema is a package's schema as a world runs it: the world's version, else the newest.
func (m *Manager) settingsSchema(world, id string) (LibEntry, []pkg.SettingSpec, error) {
	e, ok := m.libEntry(id)
	if !ok {
		return e, nil, fmt.Errorf("no package %q in the library (/package -l)", id)
	}
	if e.Kind == KindStd {
		specs, err := m.stdSpecs(world, e.ID)
		if err == nil {
			err = pkg.CheckSettings(specs)
		}
		if err != nil {
			return e, nil, fmt.Errorf("%s: %w", e.ID, err)
		}
		return e, specs, nil
	}
	var v *LibVersion
	if world != "" {
		if r, ok := m.Get(world, e.ID); ok && r.LibKey != "" {
			v = e.Version(r.LibKey)
		}
	}
	if v == nil && e.Pinned != "" {
		v = e.Version(e.Pinned)
	}
	if v == nil {
		v = e.Newest()
	}
	if v == nil {
		return e, nil, nil
	}
	specs := append([]pkg.SettingSpec(nil), v.Settings...)
	if len(specs) == 0 && e.Kind == KindExtension {
		if man, ok := ReadExtManifest(v.Path); ok {
			var err error
			if specs, err = pkg.ParseSettings(man.Settings); err != nil {
				return e, nil, fmt.Errorf("%s: %w", e.ID, err)
			}
		}
	}
	// stored as JSON: numbers come back as float64, so the defaults are typed again
	if err := pkg.CheckSettings(specs); err != nil {
		return e, nil, fmt.Errorf("%s: %w", e.ID, err)
	}
	return e, specs, nil
}

// place is where a setting's value is kept: "" for a client-wide package's (not perWorld), else
// the world.
func settingPlace(e LibEntry, s pkg.SettingSpec, world string) (string, error) {
	if e.Scope == ScopeGlobal && !s.PerWorld {
		return "", nil
	}
	if world == "" {
		return "", fmt.Errorf("%s's setting %s is kept per world: which world? (-w <world>)", e.ID, s.Key)
	}
	return world, nil
}

func findSpec(specs []pkg.SettingSpec, key string) (pkg.SettingSpec, bool) {
	for _, s := range specs {
		if strings.EqualFold(s.Key, key) {
			return s, true
		}
	}
	return pkg.SettingSpec{}, false
}

// stored reads the values kept at a path (cached while the file does not change).
func (m *Manager) stored(p string) map[string]any {
	st, err := os.Stat(p)
	if err != nil {
		delete(m.settings, p)
		return nil
	}
	if c, ok := m.settings[p]; ok && c.mod.Equal(st.ModTime()) && c.size == st.Size() {
		return c.values
	}
	var f settingsFile
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	if m.settings == nil {
		m.settings = map[string]*settingsCache{}
	}
	m.settings[p] = &settingsCache{values: f.Values, mod: st.ModTime(), size: st.Size()}
	return f.Values
}

func (m *Manager) writeStored(p string, values map[string]any) error {
	if len(values) == 0 {
		delete(m.settings, p)
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	if err := writeJSON(p, settingsFile{Schema: 1, Values: values}); err != nil {
		return err
	}
	_ = os.Chmod(p, 0o600) // secrets may be among them
	delete(m.settings, p)
	return nil
}

// value is a setting's value in force and whether one is stored.
func (m *Manager) value(e LibEntry, s pkg.SettingSpec, world string) (any, bool, error) {
	place, err := settingPlace(e, s, world)
	if err != nil {
		return s.Default, false, err
	}
	if e.Kind == KindStd {
		return m.stdValue(s, e.ID, world)
	}
	if raw, ok := m.stored(m.settingsPath(place, e.ID))[s.Key]; ok {
		if v, err := s.Coerce(raw); err == nil {
			return v, true, nil
		}
	}
	return s.Default, false, nil
}

// Settings is a package's Settings section in a world ("" for a client-wide package's own
// values): its schema with the values in force, secrets masked.
func (m *Manager) Settings(world, id string) (SettingsView, error) {
	world = m.canon(world)
	e, specs, err := m.settingsSchema(world, id)
	if err != nil {
		return SettingsView{}, err
	}
	view := SettingsView{ID: e.ID, Kind: e.Kind, Scope: e.Scope, World: world, Fields: []SettingField{}}
	switch {
	case e.Kind == KindMudlet:
		view.Note = NoSettingsNote
		return view, nil
	case len(specs) == 0:
		view.Note = "This package declares no settings."
		return view, nil
	}
	for _, s := range specs {
		f := SettingField{SettingSpec: s}
		place, perr := settingPlace(e, s, world)
		f.World = place
		if perr == nil {
			f.Value, f.IsSet, _ = m.value(e, s, world)
		} else {
			f.Value = s.Default // per world, asked client-wide: the default
		}
		if s.Secret {
			f.Value, f.SettingSpec.Default = nil, nil
		}
		view.Fields = append(view.Fields, f)
	}
	return view, nil
}

// SettingValues are a package's values in force in a world, secrets included: what the package
// itself reads (wpmu.pkg.settings()). Settings kept per world are left out when world is "".
func (m *Manager) SettingValues(world, id string) (map[string]any, error) {
	e, specs, err := m.settingsSchema(world, id)
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	for _, s := range specs {
		if v, _, err := m.value(e, s, world); err == nil {
			out[s.Key] = v
		}
	}
	return out, nil
}

// Setting is one value in force, with its declaration.
func (m *Manager) Setting(world, id, key string) (any, pkg.SettingSpec, error) {
	e, specs, err := m.settingsSchema(world, id)
	if err != nil {
		return nil, pkg.SettingSpec{}, err
	}
	s, ok := findSpec(specs, key)
	if !ok {
		return nil, s, m.noSetting(e, specs, key)
	}
	v, _, err := m.value(e, s, world)
	return v, s, err
}

func (m *Manager) noSetting(e LibEntry, specs []pkg.SettingSpec, key string) error {
	if e.Kind == KindMudlet {
		return fmt.Errorf("%s is a Mudlet package: it keeps its settings itself", e.ID)
	}
	if len(specs) == 0 {
		return fmt.Errorf("%s declares no settings", e.ID)
	}
	keys := make([]string, 0, len(specs))
	for _, s := range specs {
		keys = append(keys, s.Key)
	}
	return fmt.Errorf("%s has no setting %q (%s)", e.ID, key, strings.Join(keys, ", "))
}

// SetSetting sets a value within the declared schema (a script's value, or JSON's) and returns
// the value stored.
func (m *Manager) SetSetting(world, id, key string, v any) (any, error) {
	return m.setSetting(world, id, key, func(s pkg.SettingSpec) (any, error) { return s.Coerce(v) })
}

// SetSettingText sets a value as the user typed it (/package settings).
func (m *Manager) SetSettingText(world, id, key, text string) (any, error) {
	return m.setSetting(world, id, key, func(s pkg.SettingSpec) (any, error) { return s.Parse(text) })
}

func (m *Manager) setSetting(world, id, key string, conv func(pkg.SettingSpec) (any, error)) (any, error) {
	e, specs, err := m.settingsSchema(world, id)
	if err != nil {
		return nil, err
	}
	s, ok := findSpec(specs, key)
	if !ok {
		return nil, m.noSetting(e, specs, key)
	}
	v, err := conv(s)
	if err != nil {
		return nil, err
	}
	place, err := settingPlace(e, s, world)
	if err != nil {
		return nil, err
	}
	if e.Kind == KindStd {
		if err := m.stdStore(world, e.ID, s.Key, v); err != nil {
			return nil, fmt.Errorf("saving %s's settings: %w", e.ID, err)
		}
	} else {
		p := m.settingsPath(place, e.ID)
		values := map[string]any{}
		for k, x := range m.stored(p) {
			values[k] = x
		}
		values[s.Key] = v
		if err := m.writeStored(p, values); err != nil {
			return nil, fmt.Errorf("saving %s's settings: %w", e.ID, err)
		}
	}
	m.settingChanged(SettingChange{World: place, ID: e.ID, Key: s.Key, Value: v, Secret: s.Secret})
	return v, nil
}

// ResetSettings puts settings back to their defaults (no keys: every one in the world, and the
// client-wide ones of a client-wide package).
func (m *Manager) ResetSettings(world, id string, keys ...string) error {
	e, specs, err := m.settingsSchema(world, id)
	if err != nil {
		return err
	}
	var which []pkg.SettingSpec
	if len(keys) == 0 {
		for _, s := range specs {
			if _, err := settingPlace(e, s, world); err == nil {
				which = append(which, s)
			}
		}
	}
	for _, k := range keys {
		s, ok := findSpec(specs, k)
		if !ok {
			return m.noSetting(e, specs, k)
		}
		which = append(which, s)
	}
	var changes []SettingChange
	byPath := map[string]map[string]any{}
	for _, s := range which {
		place, err := settingPlace(e, s, world)
		if err != nil {
			return err
		}
		if e.Kind == KindStd {
			_, set, err := m.stdValue(s, e.ID, world)
			if err != nil {
				return err
			}
			if set {
				if err := m.stdStore(world, e.ID, s.Key, nil); err != nil {
					return err
				}
				changes = append(changes, SettingChange{World: place, ID: e.ID, Key: s.Key, Value: s.Default, Secret: s.Secret})
			}
			continue
		}
		p := m.settingsPath(place, e.ID)
		values, ok := byPath[p]
		if !ok {
			values = map[string]any{}
			for k, x := range m.stored(p) {
				values[k] = x
			}
			byPath[p] = values
		}
		if _, had := values[s.Key]; had {
			delete(values, s.Key)
			changes = append(changes, SettingChange{World: place, ID: e.ID, Key: s.Key, Value: s.Default, Secret: s.Secret})
		}
	}
	paths := make([]string, 0, len(byPath))
	for p := range byPath {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if err := m.writeStored(p, byPath[p]); err != nil {
			return fmt.Errorf("saving %s's settings: %w", e.ID, err)
		}
	}
	for _, c := range changes {
		m.settingChanged(c)
	}
	return nil
}

// OnSettingChange calls fn (on the loop) after every change of a package's settings value, by
// the user or by the package; cancel stops it.
func (m *Manager) OnSettingChange(fn func(SettingChange)) (cancel func()) {
	m.watchN++
	id := m.watchN
	m.watches = append(m.watches, settingWatch{id: id, fn: fn})
	return func() {
		for i, w := range m.watches {
			if w.id == id {
				m.watches = append(m.watches[:i:i], m.watches[i+1:]...)
				return
			}
		}
	}
}

func (m *Manager) settingChanged(c SettingChange) {
	for _, w := range append([]settingWatch(nil), m.watches...) {
		w.fn(c)
	}
}

// ---------------------------------------------------------------- a package's own settings

// PackageSettings is a package's own settings in a world, as its scripts reach them
// (wpmu.pkg.settings in Lua and JS): the values in force, secrets included, and changes within
// the declared schema. The language bindings take it through their own interfaces (lang/lua
// PkgSettings, lang/js PkgSettings), which it satisfies.
type PackageSettings struct {
	m     *Manager
	world string
	id    string
}

// PackageSettings is owner's settings in world. owner is a package's runtime owner ("pkg:<id>")
// or its id; ok is false when it is no package in the library.
func (m *Manager) PackageSettings(world, owner string) (*PackageSettings, bool) {
	id := strings.TrimPrefix(owner, "pkg:")
	e, ok := m.libEntry(id)
	if !ok || id == "" {
		return nil, false
	}
	return &PackageSettings{m: m, world: world, id: e.ID}, true
}

// ID is the package.
func (h *PackageSettings) ID() string { return h.id }

// All are the values in force, by key.
func (h *PackageSettings) All() (map[string]any, error) { return h.m.SettingValues(h.world, h.id) }

// Get is one value in force.
func (h *PackageSettings) Get(key string) (any, error) {
	v, _, err := h.m.Setting(h.world, h.id, key)
	return v, err
}

// Set changes a value within the schema and returns the value stored.
func (h *PackageSettings) Set(key string, v any) (any, error) {
	return h.m.SetSetting(h.world, h.id, key, v)
}

// Reset puts a value back to its default ("" every value).
func (h *PackageSettings) Reset(key string) error {
	if key == "" {
		return h.m.ResetSettings(h.world, h.id)
	}
	return h.m.ResetSettings(h.world, h.id, key)
}

// Schema is the declared settings as plain values (key, type, default, label, help, choices,
// min, max, secret, perWorld).
func (h *PackageSettings) Schema() ([]map[string]any, error) {
	_, specs, err := h.m.settingsSchema(h.world, h.id)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, 0, len(specs))
	for _, s := range specs {
		d := map[string]any{"key": s.Key, "type": s.Type, "default": s.Default, "label": s.Title(), "help": s.Help,
			"secret": s.Secret, "perWorld": s.PerWorld}
		if len(s.Choices) > 0 {
			d["choices"] = append([]string(nil), s.Choices...)
		}
		if s.Min != nil {
			d["min"] = *s.Min
		}
		if s.Max != nil {
			d["max"] = *s.Max
		}
		out = append(out, d)
	}
	return out, nil
}

// Watch calls fn(key, value) after a value of this package changes where this world reads it
// (its own world's values, and a client-wide package's client-wide ones).
func (h *PackageSettings) Watch(fn func(key string, value any)) (cancel func()) {
	return h.m.OnSettingChange(func(c SettingChange) {
		if c.ID != h.id || (c.World != "" && SafeWorld(c.World) != SafeWorld(h.world)) {
			return
		}
		fn(c.Key, c.Value)
	})
}
