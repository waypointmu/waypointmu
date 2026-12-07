// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/pkg"
)

// Client extensions (cmcp-0.2, wpmu-ui and any extension in the library folders) are switched on
// or off globally and per world, and may be loaded from a development folder instead of the
// installed copy. The switches live in <data>/extensions.json, shared by both clients; the
// clients start and stop the extensions themselves (ExtHost).

// ExtInfo describes one extension for /extensions and the Extensions page.
type ExtInfo struct {
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Dir         string   `json:"dir"`    // where it is loaded from
	Source      string   `json:"source"` // "library folder", "~/.wpmu/libs", "development folder"
	Signed      bool     `json:"signed"` // a registry-signed release (libs.lock)
	Signer      string   `json:"signer,omitempty"`
	Dev         bool     `json:"dev"`
	Running     bool     `json:"running"` // in the world asked about
	Grants      []string `json:"grants"`  // permissions it holds in that world
	Enabled     bool     `json:"enabled"` // in that world (its override, else the global switch)
	Global      bool     `json:"global"`  // the global switch
	Override    *bool    `json:"override,omitempty"`
	Note        string   `json:"note,omitempty"` // e.g. "CMCP is off in this world"
}

// ExtHost is a client's side of the extensions.
type ExtHost interface {
	Extensions(world string) []ExtInfo
	// ReloadExtension stops and starts an extension in a world (a development folder's edits).
	ReloadExtension(world, id string) error
	// ExtensionSwitched applies a switch now: start or stop the extension in the world ("" all).
	ExtensionSwitched(world, id string, on bool)
}

// ExtSwitches are the on/off switches and development folders. Since the library (docs/design/25
// 1.5) they are stored as activations (activations.json: a global activation per extension, an
// every-world one for world-scoped built-ins such as cmcp-0.2, a world's "off" as an exclusion and
// a world's "on" over a global "off" as an inclusion) and development folders as linked library
// entries; the maps below are the same view of them as before, and extensions.json is migrated
// once (MigrateExtensions).
type ExtSwitches struct {
	dataDir string
	Global  map[string]bool            `json:"global"`
	Worlds  map[string]map[string]bool `json:"worlds"`
	DevDir  map[string]string          `json:"dev,omitempty"`
}

// LoadExtSwitches reads the switches of a data folder (none: everything on), migrating
// extensions.json first when it is still there.
func LoadExtSwitches(dataDir string) *ExtSwitches {
	_ = MigrateExtensions(dataDir)
	s := &ExtSwitches{dataDir: dataDir, Global: map[string]bool{}, Worlds: map[string]map[string]bool{}, DevDir: map[string]string{}}
	acts := OpenActivations(dataDir)
	for _, place := range []string{"", EveryWorld} {
		for _, a := range acts.List(place) {
			s.Global[a.ID] = a.State == StateActive
			for _, w := range a.Excluded {
				s.world(w)[a.ID] = false
			}
			for _, w := range a.Included {
				s.world(w)[a.ID] = true
			}
		}
	}
	for _, e := range OpenLibrary(dataDir).Entries() {
		if e.Kind != KindExtension {
			continue
		}
		for _, v := range e.Versions {
			if v.Linked {
				s.DevDir[e.ID] = v.Path
			}
		}
	}
	return s
}

func (s *ExtSwitches) world(k string) map[string]bool {
	if s.Worlds[k] == nil {
		s.Worlds[k] = map[string]bool{}
	}
	return s.Worlds[k]
}

// save writes id's switches as its activation (other activations are left as they are).
func (s *ExtSwitches) save(id string) error {
	lib := OpenLibrary(s.dataDir)
	return OpenActivations(s.dataDir).Mutate(func(f *activationsFile) error {
		place := extensionPlace(lib, id)
		a := f.find(place, id)
		if a == nil {
			a = f.put(place, id)
			if a.Activated.IsZero() {
				a.Activated = time.Now().UTC()
			}
		}
		a.State = StateActive
		if !s.GlobalOn(id) {
			a.State = StateInactive
		}
		a.Excluded, a.Included = nil, nil
		for w, sw := range s.Worlds {
			if v, ok := sw[id]; ok {
				if v {
					a.Included = addKey(a.Included, w)
				} else {
					a.Excluded = addKey(a.Excluded, w)
				}
			}
		}
		sort.Strings(a.Excluded)
		sort.Strings(a.Included)
		return nil
	})
}

// Enabled reports whether an extension runs in a world: the world's override, else the global
// switch, else on (off for a package the user activates, such as cmcp-0.2: cmcppkg.go).
func (s *ExtSwitches) Enabled(world, id string) bool {
	if w, ok := s.Worlds[SafeWorld(world)]; ok && world != "" {
		if v, ok := w[id]; ok {
			return v
		}
	}
	return s.GlobalOn(id)
}

// GlobalOn is the global switch (on unless turned off; off until activated for a package the
// user activates, ActivatedByUser).
func (s *ExtSwitches) GlobalOn(id string) bool {
	if v, ok := s.Global[id]; ok {
		return v
	}
	return !ActivatedByUser(id)
}

// Override is a world's own switch, nil when it follows the global one.
func (s *ExtSwitches) Override(world, id string) *bool {
	if w, ok := s.Worlds[SafeWorld(world)]; ok {
		if v, ok := w[id]; ok {
			return &v
		}
	}
	return nil
}

// Set switches an extension for a world ("" all worlds).
func (s *ExtSwitches) Set(world, id string, on bool) error {
	if world == "" {
		s.Global[id] = on
	} else {
		s.world(SafeWorld(world))[id] = on
	}
	return s.save(id)
}

// Clear removes a world's override (it follows the global switch again).
func (s *ExtSwitches) Clear(world, id string) error {
	delete(s.Worlds[SafeWorld(world)], id)
	return s.save(id)
}

// Dev is the development folder an extension loads from ("" the installed copy).
// Dev is the folder an extension loads from, in developer mode only.
func (s *ExtSwitches) Dev(id string) string {
	if !pkg.Developer(s.dataDir) {
		return ""
	}
	return s.DevDir[id]
}

// SetDev loads an extension from a folder ("" back to the installed copy): a linked library
// entry of kind extension.
func (s *ExtSwitches) SetDev(id, dir string) error {
	if dir != "" && !pkg.Developer(s.dataDir) {
		return errors.New("loading an extension from a folder needs developer mode (/package developer on)")
	}
	// the new folder is checked before the old link goes, so a refused one changes nothing
	var abs string
	if dir != "" {
		var err error
		if abs, err = filepath.Abs(expandHome(dir)); err != nil {
			return err
		}
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			return fmt.Errorf("%s is not a folder", dir)
		}
		if err := CheckExtManifest(id, abs); err != nil {
			return err
		}
	}
	lib := OpenLibrary(s.dataDir)
	if old := s.DevDir[id]; old != "" || dir == "" {
		if e, ok := lib.Entry(id); ok && e.Kind == KindExtension {
			for _, v := range e.Versions {
				if v.Linked {
					if err := lib.RemoveVersion(id, v.Key); err != nil {
						return err
					}
				}
			}
		}
		delete(s.DevDir, id)
	}
	if dir == "" {
		return nil
	}
	if _, err := lib.AddLinked(id, KindExtension, abs, LibVersion{Origin: OriginLink, Source: abs, Installed: time.Now().UTC()}); err != nil {
		return err
	}
	s.DevDir[id] = abs
	return nil
}

// ExtensionsUsage is /extensions' help line.
const ExtensionsUsage = "% /extensions [list] | on|off <id> [-g] | default <id> | reload <id> | dev <id> <folder> | dev <id> off"

// ExtensionsCommand runs "/extensions <args>" for world; out shows one line.
func ExtensionsCommand(s *ExtSwitches, h ExtHost, world, args string, out func(string)) {
	f := strings.Fields(args)
	global := false
	var rest []string
	for _, a := range f {
		if a == "-g" {
			global = true
			continue
		}
		rest = append(rest, a)
	}
	sub := ""
	if len(rest) > 0 {
		sub = strings.ToLower(rest[0])
	}
	need := func(n int) bool {
		if len(rest) < n {
			out(ExtensionsUsage)
			return false
		}
		return true
	}
	scope := world
	if global || world == "" {
		scope = ""
	}
	where := "in " + world
	if scope == "" {
		where = "in every world"
	}
	switch sub {
	case "", "list", "ls":
		exts := h.Extensions(world)
		sort.Slice(exts, func(i, j int) bool { return exts[i].ID < exts[j].ID })
		if len(exts) == 0 {
			out("% No extensions are installed.")
			return
		}
		out(fmt.Sprintf("%% Extensions (%s):", nz(world, "no world")))
		for _, e := range exts {
			state := "off"
			if e.Enabled {
				state = "on"
			}
			if e.Running {
				state += ", running"
			}
			sig := "unsigned"
			if e.Signed {
				sig = "signed " + e.Signer
			}
			if e.Dev {
				sig = "DEVELOPMENT (unsigned)"
			}
			out(fmt.Sprintf("%%   %-12s %-9s %-14s %s; %s", e.ID, nz(e.Version, "-"), state, sig, e.Dir))
			if e.Description != "" {
				out("%     " + firstLine(e.Description))
			}
			if len(e.Grants) > 0 {
				out("%     grants: " + strings.Join(e.Grants, ", "))
			}
			if e.Note != "" {
				out("%     " + e.Note)
			}
		}
	case "on", "enable", "off", "disable":
		if !need(2) {
			return
		}
		on := sub == "on" || sub == "enable"
		id := rest[1]
		if err := s.Set(scope, id, on); err != nil {
			out("% /extensions: " + err.Error())
			return
		}
		h.ExtensionSwitched(scope, id, on)
		word := "off"
		if on {
			word = "on"
		}
		msg := fmt.Sprintf("%% %s is %s %s.", id, word, where)
		if id == "cmcp-0.2" && !on {
			msg += " No CMCP screen there until it is on again."
		}
		out(msg)
	case "default":
		if !need(2) || world == "" {
			return
		}
		if err := s.Clear(world, rest[1]); err != nil {
			out("% /extensions: " + err.Error())
			return
		}
		h.ExtensionSwitched(world, rest[1], s.Enabled(world, rest[1]))
		out(fmt.Sprintf("%% %s follows the global switch in %s.", rest[1], world))
	case "reload":
		if !need(2) {
			return
		}
		if err := h.ReloadExtension(world, rest[1]); err != nil {
			out("% /extensions: " + err.Error())
			return
		}
		out(fmt.Sprintf("%% %s reloaded.", rest[1]))
	case "dev":
		if !need(3) {
			return
		}
		dir := strings.Join(rest[2:], " ")
		if strings.EqualFold(dir, "off") {
			dir = ""
		}
		if err := s.SetDev(rest[1], dir); err != nil {
			out("% /extensions: " + err.Error())
			return
		}
		if dir == "" {
			out(fmt.Sprintf("%% %s loads from its installed copy again; /extensions reload %s", rest[1], rest[1]))
		} else {
			out(fmt.Sprintf("%% %s now loads from %s: a DEVELOPMENT copy, unsigned and unchecked. /extensions reload %s picks up edits.", rest[1], s.Dev(rest[1]), rest[1]))
		}
	default:
		out(ExtensionsUsage)
	}
}

// ExtManifest is what the clients read of an extension's extension.json: its description and the
// permissions it declares (06 "Permissions"; ui:focus among them, 19 §5.3).
type ExtManifest struct {
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Kind        string   `json:"kind"`
	Title       string   `json:"title"`
	Summary     string   `json:"summary"`
	Permissions []string `json:"permissions"`
	// Settings are its declared settings (pkg.ParseSettings; 25 phase H).
	Settings json.RawMessage `json:"settings,omitempty"`
	// Scope is where it may run (25 2.1): an extension defaults to global; "world" or a list
	// naming world lets the user run a jailed copy per world instead.
	Scope pkg.Scopes `json:"scope,omitempty"`
	// Needs.Libs are the script libraries it depends on (25 4.5: wpmu-ui is installed only as
	// such a dependency); installing it with /package install installs them too.
	Needs struct {
		Libs []string `json:"libs,omitempty"`
	} `json:"needs"`
}

// Scopes are the scopes the extension may take, the default first ("global" when it says
// nothing). An invalid value counts as the default.
func (m ExtManifest) Scopes() []string {
	if m.Scope.Check() != nil {
		return []string{ScopeGlobal}
	}
	return m.Scope.Norm(ScopeGlobal)
}

// Declares reports whether the manifest lists permission c (say "ui:focus").
func (m ExtManifest) Declares(c string) bool {
	for _, p := range m.Permissions {
		if strings.TrimSpace(p) == c {
			return true
		}
	}
	return false
}

// ReadExtManifest reads extension.json in dir or, for a waypointmu-libs checkout's <id>/files,
// in its parent. An installed release has one only when the library ships extension.json among
// its files (the .wpk's own manifest.json is not kept); without one it declares nothing, so it
// cannot take the focus.
func ReadExtManifest(dir string) (ExtManifest, bool) {
	var m ExtManifest
	if dir == "" {
		return m, false
	}
	for _, d := range []string{dir, filepath.Dir(dir)} {
		b, err := os.ReadFile(filepath.Join(d, "extension.json"))
		if err != nil {
			continue
		}
		if json.Unmarshal(b, &m) == nil {
			return m, true
		}
	}
	return m, false
}
