// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/waypointmu/waypointmu/ledger"
	"github.com/waypointmu/waypointmu/vfs"
)

// The per-world view of a Mudlet package (docs/design/25 1.4): a world runs an installed Mudlet
// package from its library copy (Record.Path, read-only), and its scripts see /profile/<name>/ as
// a copy-on-write view (vfs.Overlay) whose writes go to the world's data folder (Record.Data,
// <data>/packages/<world>/data/<name>/). Before the library each world had its own copy in
// MudletHome(world)/packages/<name>/; migrateLegacyData turns such a folder into the view's
// writes, keeping exactly the files that differ from the library copy (written by the package)
// and recording the library's files the folder no longer has as whiteouts, so nothing the
// package wrote or deleted is lost. The old folder is kept, renamed *.pre-library.

// OpenView opens the view a world's scripts see as /profile/<name>/ for an activation: the
// overlay over the library copy for an installed Mudlet package; its own folder for a linked one
// or one still running from its old folder; nil for a .xml module (it has no folder).
func OpenView(r Record) (vfs.FS, error) {
	if r.Path == "" || strings.HasSuffix(strings.ToLower(r.Path), ".xml") {
		return nil, nil
	}
	if r.Kind == KindMudlet && !r.Linked && r.legacy == "" && r.Data != "" {
		return vfs.NewOverlay(r.Path, r.Data, vfs.Options{})
	}
	return vfs.NewDir(r.Path, vfs.Options{})
}

// migrateLegacy moves the old per-world folders of a world's Mudlet packages into their views
// (once; under the migration lock, so the other client does not do it at the same time). A
// package whose folder cannot be moved keeps running from it and is tried again next start.
func (m *Manager) migrateLegacy(world string, ix *worldIndex) {
	if ix.migErr != nil {
		return
	}
	var todo []*Record
	for _, r := range ix.Packages {
		if r.legacy != "" && r.Kind == KindMudlet && !r.Linked {
			todo = append(todo, r)
		}
	}
	if len(todo) == 0 {
		return
	}
	unlock, err := ledger.LockFile(migrateLockPath(m.o.DataDir))
	if err != nil {
		m.logf(world, "%% packages: moving %s's package folders into the library view: %v; they run from their old folders", world, err)
		return
	}
	defer unlock()
	changed := false
	for _, r := range todo {
		if err := m.migrateLegacyData(world, r); err != nil {
			m.logf(world, "%% packages: %s keeps running from %s: moving it into the library view failed (%v); tried again next start", r.Name, r.legacy, err)
			continue
		}
		changed = true
	}
	if changed {
		if err := writeJSON(m.indexPath(world), toDisk(ix)); err != nil {
			m.logf(world, "%% packages: saving %s's package list: %v", world, err)
		}
	}
}

// migrateLegacyData moves one package's old folder into its view (see the file comment).
func (m *Manager) migrateLegacyData(world string, r *Record) error {
	e, ok := m.lib.Entry(r.Name)
	if !ok {
		return fmt.Errorf("it is not in the library")
	}
	v := e.Version(r.LibKey)
	if v == nil || v.Linked {
		return fmt.Errorf("its library version %q is missing", r.LibKey)
	}
	old := r.legacy
	data := m.DataDir(world, r.Name)
	if st, err := os.Stat(old); errors.Is(err, fs.ErrNotExist) {
		// nothing kept there (the other client moved it, or it was never made)
		if err := os.MkdirAll(data, 0o700); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if !st.IsDir() {
		return fmt.Errorf("%s is not a folder", old)
	} else {
		kept, gone, err := seedOverlay(v.Path, old, data)
		if err != nil {
			return err
		}
		m.logf(world, "%% packages: %s in %s now runs from the library copy; what it wrote (%d files kept, %d deleted) is its data in %s", r.Name, world, kept, gone, data)
		m.retireLegacy(world, r.Name, old)
	}
	r.Path, r.Data, r.legacy = v.Path, data, ""
	return nil
}

// retireLegacy renames a package's old per-world folder *.pre-library (never deleting it).
func (m *Manager) retireLegacy(world, name, old string) {
	if _, err := os.Stat(old); err != nil {
		return
	}
	dst := old + PreLibrary
	for i := 2; fileExists(dst); i++ {
		dst = fmt.Sprintf("%s%s-%d", old, PreLibrary, i)
	}
	if err := os.Rename(old, dst); err != nil {
		m.logf(world, "%% packages: %s's old folder %s could not be renamed to %s: %v", name, old, dst, err)
		return
	}
	m.logf(world, "%% packages: %s's old folder is kept as %s", name, dst)
}

// seedOverlay makes upper the writes of a view over lower that shows what the folder from holds:
// files of from that lower lacks or holds otherwise are copied into upper, folders lower lacks are
// made, and what lower holds but from does not is whited out. It reports the files kept and the
// entries whited out. Symbolic links and other special files in from are skipped, and so are
// names the overlay keeps for itself (".wh.*").
func seedOverlay(lower, from, upper string) (kept, gone int, err error) {
	ov, err := vfs.NewOverlay(lower, upper, vfs.Options{MaxFile: 1 << 40, MaxRead: 1 << 40})
	if err != nil {
		return 0, 0, err
	}
	defer ov.Close()
	reserved := func(rel string) bool {
		for _, el := range strings.Split(rel, "/") {
			if strings.HasPrefix(el, vfs.WhiteoutPrefix) {
				return true
			}
		}
		return false
	}
	err = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if reserved(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		lp := filepath.Join(lower, filepath.FromSlash(rel))
		lst, lerr := os.Lstat(lp)
		switch {
		case d.IsDir():
			if lerr == nil && lst.IsDir() {
				return nil
			}
			if lerr == nil {
				if err := ov.RemoveAll(rel); err != nil {
					return err
				}
			}
			if err := ov.Mkdir(rel); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			return nil
		case !d.Type().IsRegular():
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if lerr == nil && lst.Mode().IsRegular() {
			if lb, err := os.ReadFile(lp); err == nil && bytes.Equal(lb, b) {
				return nil
			}
		}
		if lerr == nil && lst.IsDir() {
			if err := ov.RemoveAll(rel); err != nil {
				return err
			}
		}
		kept++
		return ov.WriteFile(rel, b)
	})
	if err != nil {
		return kept, gone, err
	}
	err = filepath.WalkDir(lower, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(lower, p)
		if rel == "." {
			return nil
		}
		if fst, err := os.Lstat(filepath.Join(from, rel)); err == nil {
			if d.IsDir() && !fst.IsDir() {
				return filepath.SkipDir // replaced by a file: whited out above
			}
			return nil
		}
		gone++
		if err := ov.RemoveAll(filepath.ToSlash(rel)); err != nil {
			return err
		}
		if d.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
	return kept, gone, err
}

// ResetData is "reset this world's data" (25 1.4, 5.1): a package's data in world goes (for an
// installed Mudlet package, the view's writes and whiteouts, so it sees its own files again), and
// the package runs again when it was running.
func (m *Manager) ResetData(world, name string) (string, error) {
	if IsStdID(name) {
		return m.stdResetData(world, name)
	}
	r, err := m.need(world, name)
	if err != nil {
		return "", err
	}
	if ix := m.index(world); ix.migErr != nil {
		return "", fmt.Errorf("%s's package list could not be moved to the library (%v), so it is read-only until that is fixed", world, ix.migErr)
	}
	t := m.target(world)
	wasLoaded := t != nil && m.isLoaded(world, r.Name)
	if wasLoaded {
		m.unload(t, *r, false)
		m.markLoaded(world, r.Name, false)
	}
	if r.Data == "" {
		r.Data = m.DataDir(world, r.Name)
	}
	if err := removeTree(r.Data); err != nil {
		return "", fmt.Errorf("removing %s's data in %s: %w", r.Name, world, err)
	}
	if r.legacy != "" {
		// still running from its old folder: that folder is set aside, the view starts clean
		m.retireLegacy(world, r.Name, r.legacy)
		if e, ok := m.lib.Entry(r.Name); ok {
			if v := e.Version(r.LibKey); v != nil {
				r.Path, r.legacy = v.Path, ""
				_ = m.save(world)
			}
		}
	}
	m.ensureData(r)
	msg := fmt.Sprintf("%% %s's data in %s was reset.", r.Name, world)
	if wasLoaded {
		if err := m.load(world, t, *r, false); err != nil {
			return msg, err
		}
		msg = fmt.Sprintf("%% %s's data in %s was reset and it runs again from its own files.", r.Name, world)
	}
	return msg, nil
}

// ---------------------------------------------------------------- module sync

// SetModuleSync is Mudlet's enableModuleSync / disableModuleSync for a linked module in a world.
func (m *Manager) SetModuleSync(world, name string, on bool) error {
	r := m.index(world).find(name)
	if r == nil || !r.Linked || r.Kind != KindMudlet {
		return fmt.Errorf("module doesn't exist")
	}
	if r.ModuleSync == on {
		return nil
	}
	r.ModuleSync = on
	return m.save(world)
}

// ModuleSync is Mudlet's getModuleSync.
func (m *Manager) ModuleSync(world, name string) (bool, error) {
	r := m.index(world).find(name)
	if r == nil || !r.Linked || r.Kind != KindMudlet {
		return false, fmt.Errorf("module doesn't exist")
	}
	return r.ModuleSync, nil
}

// ModuleFile is the file a linked module's items are saved back to: the .xml it is, or the
// package document in its folder.
func ModuleFile(r Record) (string, error) {
	if strings.HasSuffix(strings.ToLower(r.Path), ".xml") {
		return r.Path, nil
	}
	a, err := ReadFolder(r.Path)
	if err != nil {
		return "", err
	}
	names := a.DocNames()
	if len(names) == 0 {
		return "", fmt.Errorf("%s holds no package document", r.Path)
	}
	return filepath.Join(r.Path, filepath.FromSlash(names[0])), nil
}

// SaveModule saves a world's edits of a linked module back to its file, as Mudlet does for a
// module with sync on, and loads it again in every other world that runs it with sync on (one
// file shared by several worlds, 25 1.4). A module with sync off is not written: its edits stay
// in the world. doc is the module's items as a Mudlet package document.
func (m *Manager) SaveModule(world, name string, doc []byte) error {
	r := m.index(world).find(name)
	if r == nil || !r.Linked || r.Kind != KindMudlet {
		return fmt.Errorf("module doesn't exist")
	}
	if !r.ModuleSync {
		return nil
	}
	file, err := ModuleFile(*r)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(file); err == nil && bytes.Equal(old, doc) {
		return nil
	}
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, doc, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	for _, k := range m.worldKeys() {
		if k == SafeWorld(world) {
			continue
		}
		ix, ok := m.idx[k]
		if !ok {
			continue // not running: it reads the file when it starts
		}
		o := ix.find(name)
		if o == nil || !o.Linked || !o.ModuleSync || !o.Enabled || !samePath(o.Path, r.Path) || !m.isLoaded(o.World, o.Name) {
			continue
		}
		if _, err := m.Reload(o.World, o.Name); err != nil {
			m.logf(o.World, "%% module %s: loading the synced file again: %v", o.Name, err)
		}
	}
	return nil
}

func samePath(a, b string) bool {
	return filepath.Clean(a) == filepath.Clean(b)
}
