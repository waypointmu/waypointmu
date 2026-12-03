// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Package kinds.
const (
	KindMudlet = "mudlet" // .mpackage, .zip or .xml (Mudlet's formats)
	KindWPK    = "wpk"    // our signed .wpk world packages
)

// Origins: where an installed package came from.
const (
	OriginFile     = "file"        // a file on this machine (also drag and drop)
	OriginURL      = "url"         // a URL the player gave
	OriginRepo     = "mudlet-repo" // Mudlet's public package repository
	OriginRegistry = "registry"    // the WaypointMU registry (signed)
	OriginGame     = "game"        // a game's Client.GUI offer
	OriginScript   = "script"      // installPackage() from a script
	OriginLink     = "link"        // a folder or .xml run in place
)

// Record is one installed or linked package of a world.
type Record struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Linked  bool   `json:"linked,omitempty"`
	Path    string `json:"path"`   // the folder it runs from (linked: the player's folder or .xml)
	Source  string `json:"source"` // the file, URL or repository entry it was installed from
	Origin  string `json:"origin"`
	SHA256  string `json:"sha256,omitempty"` // of what was installed (an archive, a .wpk)
	Version string `json:"version,omitempty"`
	Signer  string `json:"signer,omitempty"` // .wpk: the registry key that signed it
	Lang    string `json:"lang,omitempty"`   // .wpk: lua, js or tf
	Entry   string `json:"entry,omitempty"`  // .wpk: the file to run
	Enabled bool   `json:"enabled"`
	// Info is config.lua's fields (Mudlet) or the .wpk manifest's (title, licence...).
	Info      map[string]string `json:"info,omitempty"`
	Installed time.Time         `json:"installed"`
	// Grants are the file capabilities beyond its own folder the player gave it
	// (fs:read:/profile/x, fs:write:/profile/x; 06 "Permissions").
	Grants []string `json:"grants,omitempty"`
	// Priority is a module's priority (Mudlet's setModulePriority), 0 unless set.
	Priority int `json:"priority,omitempty"`
}

// Owner is the name everything the package makes is owned by in the world's runtime.
func (r Record) Owner() string { return OwnerOf(r.Name) }

// OwnerOf is the runtime owner of a package's items, scripts and windows.
func OwnerOf(name string) string { return "pkg:" + name }

// Title is the package's title, else its name.
func (r Record) Title() string {
	if t := strings.TrimSpace(r.Info["title"]); t != "" {
		return t
	}
	return r.Name
}

// worldIndex is one world's packages.
type worldIndex struct {
	Schema   int       `json:"schema"`
	Packages []*Record `json:"packages"`
	// Declined are game offers (url + version) the player refused, so a game cannot nag.
	Declined []string `json:"declined,omitempty"`
	// PushNoticed: the "this game offers a Mudlet interface" notice was shown.
	PushNoticed bool `json:"push_noticed,omitempty"`
}

func (ix *worldIndex) find(name string) *Record {
	for _, r := range ix.Packages {
		if strings.EqualFold(r.Name, name) {
			return r
		}
	}
	return nil
}

func (ix *worldIndex) remove(name string) {
	out := ix.Packages[:0]
	for _, r := range ix.Packages {
		if !strings.EqualFold(r.Name, name) {
			out = append(out, r)
		}
	}
	ix.Packages = out
}

func (ix *worldIndex) put(r *Record) {
	ix.remove(r.Name)
	ix.Packages = append(ix.Packages, r)
	sort.SliceStable(ix.Packages, func(i, j int) bool { return ix.Packages[i].Installed.Before(ix.Packages[j].Installed) })
}

// SafeWorld is a world's folder name: lower case letters, digits, - _ and ., others as _ (the
// same mapping wpmu uses for ~/.wpmu/mudlet/<world>).
func SafeWorld(world string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		}
		return '_'
	}, world)
	if safe == "" || strings.Trim(safe, ".") == "" {
		safe = "_"
	}
	return safe
}

func (m *Manager) indexPath(world string) string {
	return filepath.Join(m.o.DataDir, "packages", SafeWorld(world), "index.json")
}

func (m *Manager) index(world string) *worldIndex {
	key := SafeWorld(world)
	if ix, ok := m.idx[key]; ok {
		return ix
	}
	ix := &worldIndex{Schema: 1}
	if b, err := os.ReadFile(m.indexPath(world)); err == nil {
		if err := json.Unmarshal(b, ix); err != nil {
			m.logf(world, "%% packages: %s is unreadable (%v); starting an empty list", m.indexPath(world), err)
			ix = &worldIndex{Schema: 1}
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		m.logf(world, "%% packages: %v", err)
	}
	m.idx[key] = ix
	return ix
}

func (m *Manager) save(world string) error {
	ix := m.index(world)
	b, err := json.MarshalIndent(ix, "", "  ")
	if err != nil {
		return err
	}
	p := m.indexPath(world)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// mudletDir is where an installed Mudlet package's files go: <world's Mudlet home>/packages/<name>.
func (m *Manager) mudletDir(world, name string) string {
	return filepath.Join(m.mudletHome(world), "packages", name)
}

// wpkDir is where an installed .wpk's files go: <data>/packages/<world>/wpk/<id>.
func (m *Manager) wpkDir(world, id string) string {
	return filepath.Join(m.o.DataDir, "packages", SafeWorld(world), "wpk", id)
}

func (m *Manager) mudletHome(world string) string {
	if m.o.MudletHome != nil {
		return m.o.MudletHome(world)
	}
	return filepath.Join(m.o.DataDir, "mudlet", SafeWorld(world))
}
