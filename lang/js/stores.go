// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/vfs"
)

// Stores gives each package its private storage in each world (docs/design/09-cmcp-0.3.md, "A
// package's storage"): a folder under Root, one per principal and world,
//
//	<Root>/<world>/<kind>-<id>/
//	    files/          wpmu.fs
//	    store.sqlite    wpmu.store, localStorage, wpmu.store.db (store.json in a wpmu_nodb build)
//
// Every name is escaped, so no package or world name can reach outside its own folder. A
// principal's storage is opened on first use and kept open until Close. Options.Storage is
// Stores.Open.
type Stores struct {
	Root string
	// OpenKV, when set, opens a package's key/value table in a build with no database (wpmu_nodb) in
	// place of store.OpenKV's JSON file, so a host can keep it on its own storage and limit its size.
	// dir is the package's folder. Nil: store.OpenKV.
	OpenKV func(dir string) (store.KV, error)

	mu     sync.Mutex
	open   map[string]*openStore
	closed bool
}

type openStore struct {
	s  Storage
	db store.DB // nil in a wpmu_nodb build
	kv store.KV // closed separately when there is no db
}

// NewStores returns the storage of every package under root.
func NewStores(root string) *Stores { return &Stores{Root: root, open: map[string]*openStore{}} }

// Dir is the folder that holds p's storage.
func (s *Stores) Dir(p perm.Principal) string {
	return filepath.Join(s.Root, escapeName(p.World), kindName(p.Kind)+"-"+escapeName(p.ID))
}

// Open returns p's storage, opening it on first use.
func (s *Stores) Open(p perm.Principal) (Storage, error) {
	if s == nil || s.Root == "" {
		return Storage{}, errors.New("storage is not available")
	}
	dir := s.Dir(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return Storage{}, errors.New("storage is closed")
	}
	if o, ok := s.open[dir]; ok {
		return o.s, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Storage{}, fmt.Errorf("storage: %w", err)
	}
	o := &openStore{}
	if db, err := store.Open(store.DBPath(dir)); err == nil {
		kv, err := store.KVOf(db)
		if err != nil {
			db.Close()
			return Storage{}, fmt.Errorf("storage: %w", err)
		}
		o.db, o.s.DB, o.s.KV = db, db, kv
	} else if errors.Is(err, store.ErrNoDB) {
		open := store.OpenKV
		if s.OpenKV != nil {
			open = s.OpenKV
		}
		kv, err := open(dir)
		if err != nil {
			return Storage{}, fmt.Errorf("storage: %w", err)
		}
		o.kv, o.s.KV = kv, kv
	} else {
		return Storage{}, fmt.Errorf("storage: %w", err)
	}
	fsys, err := vfs.NewDir(filepath.Join(dir, "files"), vfs.Options{Create: true})
	if err != nil {
		o.close()
		return Storage{}, fmt.Errorf("storage: %w", err)
	}
	o.s.FS = fsys
	s.open[dir] = o
	return o.s, nil
}

// Remove closes p's open storage and deletes its folder: what the package kept is gone. A package
// that never stored anything is not an error.
func (s *Stores) Remove(p perm.Principal) error {
	if s == nil || s.Root == "" || p.ID == "" {
		return nil
	}
	dir := s.Dir(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	if o, ok := s.open[dir]; ok {
		errs = append(errs, o.close())
		delete(s.open, dir)
	}
	return errors.Join(append(errs, os.RemoveAll(dir))...)
}

// RenameWorld moves a world's package storage to the world's new name: the world's open stores
// are closed (the next call opens them again, at the new place) and its folder renamed. A folder
// the new name had already (a deleted world's) is kept aside as <folder>.replaced-<n>.
func (s *Stores) RenameWorld(world, newName string) error {
	if s == nil || s.Root == "" || world == "" || newName == "" || world == newName {
		return nil
	}
	from := filepath.Join(s.Root, escapeName(world))
	to := filepath.Join(s.Root, escapeName(newName))
	s.mu.Lock()
	defer s.mu.Unlock()
	var errs []error
	for k, o := range s.open {
		if filepath.Dir(k) == from {
			errs = append(errs, o.close())
			delete(s.open, k)
		}
	}
	if from == to {
		return errors.Join(errs...)
	}
	if _, err := os.Stat(from); err != nil {
		if os.IsNotExist(err) {
			return errors.Join(errs...)
		}
		return errors.Join(append(errs, err)...)
	}
	if _, err := os.Stat(to); err == nil {
		for n := 1; ; n++ {
			aside := fmt.Sprintf("%s.replaced-%d", to, n)
			if _, err := os.Stat(aside); os.IsNotExist(err) {
				if err := os.Rename(to, aside); err != nil {
					return errors.Join(append(errs, err)...)
				}
				break
			}
		}
	}
	return errors.Join(append(errs, os.Rename(from, to))...)
}

// Close closes every store opened; Open fails afterwards.
func (s *Stores) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	var errs []error
	for k, o := range s.open {
		errs = append(errs, o.close())
		delete(s.open, k)
	}
	return errors.Join(errs...)
}

func (o *openStore) close() error {
	var errs []error
	if c, ok := o.s.FS.(interface{ Close() error }); ok {
		errs = append(errs, c.Close())
	}
	if o.kv != nil {
		errs = append(errs, o.kv.Close())
	}
	if o.db != nil {
		errs = append(errs, o.db.Close())
	}
	return errors.Join(errs...)
}

func kindName(k perm.Kind) string {
	switch k {
	case perm.User:
		return "user"
	case perm.WorldPkg:
		return "pkg"
	case perm.Extension:
		return "ext"
	case perm.Game:
		return "game"
	}
	return fmt.Sprintf("kind%d", int(k))
}

// escapeName makes a world or package name one safe folder name: letters, digits, '-' and '_'
// stay, every other byte becomes %XX (so "." and ".." cannot occur, and the mapping is one to
// one); "" is "_".
func escapeName(s string) string {
	if s == "" {
		return "_"
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}
