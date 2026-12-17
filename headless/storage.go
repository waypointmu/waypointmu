// SPDX-License-Identifier: GPL-3.0-or-later

package headless

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/vfs"
)

// pkgStores gives each JavaScript package its own files, key-value store and database under
// Options.StorageDir/<package>, so a check can prove kv and db natively. Empty StorageDir: none.
type pkgStores struct {
	dir   string
	busy  time.Duration // how long a statement waits for a database another process has locked (0: 5 s)
	files vfs.FS        // not nil: wpmu.fs of every package (Options.Files)
	mu    sync.Mutex
	by    map[string]js.Storage
}

func (s *pkgStores) get(p perm.Principal) (js.Storage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.by[p.ID]; ok {
		return st, nil
	}
	name, err := storageName(p.ID)
	if err != nil {
		return js.Storage{}, err
	}
	dir := filepath.Join(s.dir, name)
	if rel, err := filepath.Rel(s.dir, dir); err != nil || rel != name {
		return js.Storage{}, fmt.Errorf("headless: the package id %q does not name a folder under the storage folder", p.ID)
	}
	if err := os.MkdirAll(filepath.Join(dir, "files"), 0o700); err != nil {
		return js.Storage{}, err
	}
	f, err := vfs.NewDir(filepath.Join(dir, "files"), vfs.Options{})
	if err != nil {
		return js.Storage{}, err
	}
	busy := s.busy
	if busy <= 0 {
		busy = 5 * time.Second
	}
	// one connection for both: two runs on the same package wait for each other up to busy
	db, err := store.OpenBusy(store.DBPath(dir), busy)
	if err != nil {
		return js.Storage{}, err
	}
	kv, err := store.KVOf(db)
	if err != nil {
		db.Close()
		return js.Storage{}, err
	}
	if s.by == nil {
		s.by = map[string]js.Storage{}
	}
	var files vfs.FS = f
	if s.files != nil {
		files = s.files
	}
	st := js.Storage{FS: files, KV: kv, DB: db}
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

// storageName is the folder name of a package id under the storage folder. The encoding is
// one-to-one (every byte but letters, digits, "." and "-" becomes %XX), so "a/b" and "a_b" differ.
// An id that is empty, "." or "..", or has a control character, is refused.
func storageName(id string) (string, error) {
	bad := id == "" || id == "." || id == ".."
	for _, r := range id {
		bad = bad || r < 0x20 || r == 0x7f
	}
	if bad {
		return "", fmt.Errorf("headless: %q is not a package id that can have storage", id)
	}
	var b []byte
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' {
			b = append(b, c)
		} else {
			b = append(b, fmt.Sprintf("%%%02X", c)...)
		}
	}
	return string(b), nil
}
