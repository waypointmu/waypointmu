// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// RenameWorld moves a world's packages to its new name (the world was renamed, maybe while it is
// connected and its scripts run): its folder <data>/packages/<world>/ (index.json with the
// activations and their grants, runtime.lock.json, the packages' data and settings, .wpk files,
// the repository cache), its Mudlet folder (MudletHome, what scripts see as /profile), the
// worlds a global activation excludes or includes and an auto-add rule excludes (activations.json,
// library.json) and the hints given in it (hints.json), and the manager's own state (what is loaded into the running runtime, failed
// loads, the resolution). The world's runtime keeps running: the client renames its key too.
//
// A folder the new name had already (left by a deleted world of that name) is kept aside as
// <name>.replaced-<n>. A world whose package is being installed is refused. Call it on the loop.
func (m *Manager) RenameWorld(world, newName string) error {
	if world == "" || newName == "" || world == newName {
		return nil
	}
	if _, _, _, ok := ParseRelayWorld(world); ok {
		return fmt.Errorf("%s is an attached world: it is named by its address", world)
	}
	if _, _, _, ok := ParseRelayWorld(newName); ok {
		return fmt.Errorf("%s is not a world name", newName)
	}
	for k := range m.busy {
		if w, _, ok := strings.Cut(k, "\x00"); ok && strings.EqualFold(w, world) {
			return fmt.Errorf("a package is being installed in %s: rename it when that is done", world)
		}
	}
	if len(m.stdRecords()) > 0 {
		g, err := m.Std()
		if err != nil {
			return err
		}
		if err := g.RenameWorld(world, newName); err != nil {
			return fmt.Errorf("moving %s's packages: %w", world, err)
		}
		m.stdChanged()
		for k, lang := range m.stdLoaded {
			if w, id, _ := strings.Cut(k, "\x00"); w == world {
				delete(m.stdLoaded, k)
				m.stdLoaded[stdRunKey(newName, id)] = lang
			}
		}
		for k, run := range m.stdRuns {
			if w, id, _ := strings.Cut(k, "\x00"); w == world {
				delete(m.stdRuns, k)
				run.world, run.rec.World = newName, newName
				m.stdRuns[stdRunKey(newName, id)] = run
			}
		}
		for _, set := range []map[string]bool{m.selected, m.waiting} {
			for k := range set {
				if w, id, _ := strings.Cut(k, "\x00"); w == world {
					delete(set, k)
					set[stdRunKey(newName, id)] = true
				}
			}
		}
	}
	ok, nk := SafeWorld(world), SafeWorld(newName)
	oldHome, newHome := m.mudletHome(world), m.mudletHome(newName)
	if ok != nk {
		if err := moveDir(filepath.Join(m.o.DataDir, "packages", ok), filepath.Join(m.o.DataDir, "packages", nk)); err != nil {
			return fmt.Errorf("moving %s's packages: %w", world, err)
		}
	}
	if oldHome != newHome {
		if err := moveDir(oldHome, newHome); err != nil {
			return fmt.Errorf("moving %s's Mudlet folder: %w", world, err)
		}
	}

	// the manager's state
	if ix, has := m.idx[ok]; has {
		delete(m.idx, ok)
		for _, r := range ix.Packages {
			r.World = newName
			r.Data = m.DataDir(newName, r.Name)
			if r.legacy != "" && oldHome != newHome {
				r.legacy = rebase(r.legacy, oldHome, newHome)
				if r.Path != "" {
					r.Path = rebase(r.Path, oldHome, newHome)
				}
			}
		}
		m.idx[nk] = ix
		if ok != nk || oldHome != newHome {
			_ = m.save(newName) // the legacy paths it records moved
		}
	} else if ok != nk || oldHome != newHome {
		if d, err := readIndex(m.indexPath(newName)); err == nil && oldHome != newHome {
			changed := false
			for _, a := range d.Activations {
				if a.Data != "" {
					if nd := rebase(a.Data, oldHome, newHome); nd != a.Data {
						a.Data, changed = nd, true
					}
				}
			}
			if changed {
				_ = writeJSON(m.indexPath(newName), d)
			}
		}
	}
	if l, has := m.loaded[ok]; has {
		delete(m.loaded, ok)
		m.loaded[nk] = l
	}
	if c, has := m.repo[ok]; has {
		delete(m.repo, ok)
		m.repo[nk] = c
	}
	for k, err := range m.failed {
		if k.World == ok {
			delete(m.failed, k)
			m.failed[ActivationKey{World: nk, ID: k.ID}] = err
		}
	}
	delete(m.locks, ok)
	delete(m.locks, nk)
	m.settings = nil

	// the files that name it among others
	if ok == nk {
		return nil
	}
	var errs []error
	if m.acts.Exists() {
		errs = append(errs, m.acts.Mutate(func(f *activationsFile) error {
			for _, a := range f.Global {
				a.Excluded, a.Included = renameKey(a.Excluded, ok, nk), renameKey(a.Included, ok, nk)
			}
			for w, l := range f.Worlds {
				for _, a := range l {
					a.Excluded, a.Included = renameKey(a.Excluded, ok, nk), renameKey(a.Included, ok, nk)
				}
				if w == ok {
					delete(f.Worlds, w)
					f.Worlds[nk] = append(f.Worlds[nk], l...)
				}
			}
			return nil
		}))
	}
	if _, err := os.Stat(m.lib.Path()); err == nil {
		errs = append(errs, m.lib.mutate(func(f *libraryFile) error {
			for _, e := range f.Packages {
				if e.AutoAdd != nil {
					e.AutoAdd.Excluded = renameKey(e.AutoAdd.Excluded, ok, nk)
				}
				for _, v := range e.Versions {
					v.OriginWorlds = renameKey(v.OriginWorlds, ok, nk)
				}
			}
			return nil
		}))
	}
	if m.o.LibraryChanged != nil {
		m.o.LibraryChanged()
	}
	return errors.Join(errs...)
}

// renameKey replaces key old by nw in a list of SafeWorld keys (nil stays nil).
func renameKey(list []string, old, nw string) []string {
	if !hasKey(list, old) {
		return list
	}
	return addKey(dropKey(list, old), nw)
}

// rebase moves path from under dir old to under dir nw (paths elsewhere are returned as given).
func rebase(path, old, nw string) string {
	rel, err := filepath.Rel(old, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return filepath.Join(nw, rel)
}

// moveDir renames folder from to to. A missing from is nothing to move; an existing to is kept
// aside as to.replaced-<n> first.
func moveDir(from, to string) error {
	if _, err := os.Stat(from); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if _, err := os.Stat(to); err == nil {
		for n := 1; ; n++ {
			aside := fmt.Sprintf("%s.replaced-%d", to, n)
			if _, err := os.Stat(aside); errors.Is(err, fs.ErrNotExist) {
				if err := os.Rename(to, aside); err != nil {
					return err
				}
				break
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	return os.Rename(from, to)
}
