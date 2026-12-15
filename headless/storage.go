// SPDX-License-Identifier: GPL-3.0-or-later

package headless

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/vfs"
)

// pkgStores gives each JavaScript package its own files, key-value store and database under
// Options.StorageDir/<package>, so a check can prove kv and db natively. Empty StorageDir: none.
type pkgStores struct {
	dir string
	mu  sync.Mutex
	by  map[string]js.Storage
}

func (s *pkgStores) get(p perm.Principal) (js.Storage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.by[p.ID]; ok {
		return st, nil
	}
	dir := filepath.Join(s.dir, strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(p.ID))
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o700); err != nil {
		return js.Storage{}, err
	}
	f, err := vfs.NewDir(filepath.Join(dir, "files"), vfs.Options{})
	if err != nil {
		return js.Storage{}, err
	}
	kv, err := store.OpenKV(dir)
	if err != nil {
		return js.Storage{}, err
	}
	db, err := store.Open(store.DBPath(dir))
	if err != nil {
		return js.Storage{}, err
	}
	if s.by == nil {
		s.by = map[string]js.Storage{}
	}
	st := js.Storage{FS: f, KV: kv, DB: db}
	s.by[p.ID] = st
	return st, nil
}

func (s *pkgStores) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.by {
		st.DB.Close()
	}
	s.by = nil
}
