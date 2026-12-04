// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

// ExtSwitches are the on/off switches and development folders.
type ExtSwitches struct {
	path   string
	Global map[string]bool            `json:"global"`
	Worlds map[string]map[string]bool `json:"worlds"`
	DevDir map[string]string          `json:"dev,omitempty"`
}

// LoadExtSwitches reads <dataDir>/extensions.json (missing: everything on).
func LoadExtSwitches(dataDir string) *ExtSwitches {
	s := &ExtSwitches{path: filepath.Join(dataDir, "extensions.json")}
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, s)
	} else if !errors.Is(err, fs.ErrNotExist) {
		_ = err
	}
	if s.Global == nil {
		s.Global = map[string]bool{}
	}
	if s.Worlds == nil {
		s.Worlds = map[string]map[string]bool{}
	}
	if s.DevDir == nil {
		s.DevDir = map[string]string{}
	}
	return s
}

func (s *ExtSwitches) save() error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Enabled reports whether an extension runs in a world: the world's override, else the global
// switch, else on.
func (s *ExtSwitches) Enabled(world, id string) bool {
	if w, ok := s.Worlds[SafeWorld(world)]; ok && world != "" {
		if v, ok := w[id]; ok {
			return v
		}
	}
	if v, ok := s.Global[id]; ok {
		return v
	}
	return true
}

// GlobalOn is the global switch (on unless turned off).
func (s *ExtSwitches) GlobalOn(id string) bool {
	if v, ok := s.Global[id]; ok {
		return v
	}
	return true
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
		k := SafeWorld(world)
		if s.Worlds[k] == nil {
			s.Worlds[k] = map[string]bool{}
		}
		s.Worlds[k][id] = on
	}
	return s.save()
}

// Clear removes a world's override (it follows the global switch again).
func (s *ExtSwitches) Clear(world, id string) error {
	delete(s.Worlds[SafeWorld(world)], id)
	return s.save()
}

// Dev is the development folder an extension loads from ("" the installed copy).
func (s *ExtSwitches) Dev(id string) string { return s.DevDir[id] }

// SetDev loads an extension from a folder ("" back to the installed copy).
func (s *ExtSwitches) SetDev(id, dir string) error {
	if dir == "" {
		delete(s.DevDir, id)
	} else {
		abs, err := filepath.Abs(expandHome(dir))
		if err != nil {
			return err
		}
		if st, err := os.Stat(abs); err != nil || !st.IsDir() {
			return fmt.Errorf("%s is not a folder", dir)
		}
		s.DevDir[id] = abs
	}
	return s.save()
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
