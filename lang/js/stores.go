// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/store"
	"github.com/itsnotyoutoday/waypointmu/vfs"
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
		kv, err := store.OpenKV(dir)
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
