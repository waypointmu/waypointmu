// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/ledger"
)

// <data>/packages/activations.json (docs/design/25 1.3): the activations that are not one
// world's: global (client scope) activations with their excluded worlds, and activations under a
// world key. Until the owner answers D2, the only world key is "*" ("every world"), used for
// world-scoped extensions and packages so they keep running in every world unless a world is
// excluded; there is no user-facing control that makes one. A world's own activations are in its index.json (store.go).
//
// The extension switches of today's extensions.json map onto this file (ExtSwitches): a global
// extension's switch is its global activation's state, a world's "off" is an exclusion, and a
// world's "on" while the global switch is off is an inclusion (the extension runs in that world
// only; 25 1.5 "a global activation that excludes every other world", stored so that new worlds
// stay excluded too).

// EveryWorld is the world key of an activation for every world.
const EveryWorld = "*"

// Activation states stored on disk. The runtime states of 25 1.2 (running, waiting, failed,
// breached, stopped, excluded) are computed (Manager.ActivationState).
const (
	StateActive   = "active"   // runs where it is activated
	StateInactive = "inactive" // deactivated (in a world: its data there is kept)
)

// SharedActivation is a global or every-world activation.
type SharedActivation struct {
	ID string `json:"id"`
	// Version is the library version key it runs ("" the newest, or the client's own copy for
	// extensions the clients run themselves).
	Version string `json:"version,omitempty"`
	State   string `json:"state"`
	// Excluded are worlds (SafeWorld keys) it may not act on; Included worlds it runs in while
	// its State is inactive.
	Excluded  []string  `json:"excluded,omitempty"`
	Included  []string  `json:"included,omitempty"`
	Activated time.Time `json:"activated,omitempty"`
}

// On reports whether the activation acts on world ("" asks about the activation itself).
func (a *SharedActivation) On(world string) bool {
	if world != "" {
		k := SafeWorld(world)
		if hasKey(a.Excluded, k) {
			return false
		}
		if hasKey(a.Included, k) {
			return true
		}
	}
	return a.State == StateActive
}

type activationsFile struct {
	Schema int                            `json:"schema"`
	Global []*SharedActivation            `json:"global"`
	Worlds map[string][]*SharedActivation `json:"worlds,omitempty"`
}

// find returns the activation of id under world ("" global, EveryWorld).
func (f *activationsFile) find(world, id string) *SharedActivation {
	var l []*SharedActivation
	if world == "" {
		l = f.Global
	} else {
		l = f.Worlds[world]
	}
	for _, a := range l {
		if strings.EqualFold(a.ID, id) {
			return a
		}
	}
	return nil
}

// put returns id's activation under world, making it (inactive) when missing.
func (f *activationsFile) put(world, id string) *SharedActivation {
	if a := f.find(world, id); a != nil {
		return a
	}
	a := &SharedActivation{ID: id, State: StateInactive}
	if world == "" {
		f.Global = append(f.Global, a)
	} else {
		if f.Worlds == nil {
			f.Worlds = map[string][]*SharedActivation{}
		}
		f.Worlds[world] = append(f.Worlds[world], a)
	}
	return a
}

// drop removes id's activation under world.
func (f *activationsFile) drop(world, id string) {
	keep := func(l []*SharedActivation) []*SharedActivation {
		out := l[:0]
		for _, a := range l {
			if !strings.EqualFold(a.ID, id) {
				out = append(out, a)
			}
		}
		return out
	}
	if world == "" {
		f.Global = keep(f.Global)
		return
	}
	f.Worlds[world] = keep(f.Worlds[world])
	if len(f.Worlds[world]) == 0 {
		delete(f.Worlds, world)
	}
}

// Activations is activations.json.
type Activations struct {
	path string
}

// OpenActivations returns the activations file of a data folder.
func OpenActivations(dataDir string) *Activations {
	return &Activations{path: activationsPath(dataDir)}
}

func activationsPath(dataDir string) string {
	return filepath.Join(dataDir, "packages", "activations.json")
}

func (a *Activations) read() activationsFile {
	f := activationsFile{Schema: 1}
	if b, err := os.ReadFile(a.path); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	if f.Worlds == nil {
		f.Worlds = map[string][]*SharedActivation{}
	}
	return f
}

// Exists reports whether the file is there.
func (a *Activations) Exists() bool {
	_, err := os.Stat(a.path)
	return err == nil
}

// Get returns id's activation under world ("" global, EveryWorld).
func (a *Activations) Get(world, id string) (SharedActivation, bool) {
	f := a.read()
	if x := f.find(world, id); x != nil {
		return *x, true
	}
	return SharedActivation{}, false
}

// List returns the activations under world ("" global, EveryWorld).
func (a *Activations) List(world string) []SharedActivation {
	f := a.read()
	l := f.Global
	if world != "" {
		l = f.Worlds[world]
	}
	var out []SharedActivation
	for _, x := range l {
		out = append(out, *x)
	}
	return out
}

// Mutate changes the file under its lock (read again first).
func (a *Activations) Mutate(fn func(f *activationsFile) error) error {
	unlock, err := ledger.LockFile(a.path)
	if err != nil {
		return err
	}
	defer unlock()
	f := a.read()
	if err := fn(&f); err != nil {
		return err
	}
	f.Schema = 1
	for k, l := range f.Worlds {
		if len(l) == 0 {
			delete(f.Worlds, k)
		}
	}
	if f.Global == nil {
		f.Global = []*SharedActivation{}
	}
	return writeJSON(a.path, f)
}
