// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestDirCodeStoreRoundTripAndModes(t *testing.T) {
	root := t.TempDir()
	s := newDirCodeStore(root, 0)
	if _, ok := s.Get("abc123"); ok {
		t.Fatal("hit in an empty store")
	}
	s.Put("abc123", []byte("code"))
	b, ok := s.Get("abc123")
	if !ok || string(b) != "code" {
		t.Fatalf("get %q %v", b, ok)
	}
	// Overwrite replaces.
	s.Put("abc123", []byte("code2"))
	if b, _ := s.Get("abc123"); string(b) != "code2" {
		t.Fatalf("overwrite: %q", b)
	}
	p := filepath.Join(root, "jscode", "abc123.qjc")
	if runtime.GOOS != "windows" {
		st, err := os.Stat(p)
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("file %v %v", st, err)
		}
		d, _ := os.Stat(filepath.Join(root, "jscode"))
		if d.Mode().Perm() != 0o700 {
			t.Fatalf("dir mode %v", d.Mode())
		}
	}
	// No temporary files are left behind.
	ents, _ := os.ReadDir(filepath.Join(root, "jscode"))
	if len(ents) != 1 {
		t.Fatalf("entries %v", ents)
	}
}

func TestDirCodeStoreRejectsUnsafeKeysAndEmptyFiles(t *testing.T) {
	root := t.TempDir()
	s := newDirCodeStore(root, 0)
	for _, k := range []string{"", "../x", "dev/a/b", `a\b`, "a.b", "x\x00y"} {
		s.Put(k, []byte("x"))
		if _, ok := s.Get(k); ok {
			t.Fatalf("key %q accepted", k)
		}
	}
	if ents, _ := os.ReadDir(filepath.Join(root, "jscode")); len(ents) != 0 {
		t.Fatalf("files written for unsafe keys: %v", ents)
	}
	// An empty or unreadable entry is a miss, not an error.
	os.MkdirAll(filepath.Join(root, "jscode"), 0o700)
	os.WriteFile(filepath.Join(root, "jscode", "empty.qjc"), nil, 0o600)
	if _, ok := s.Get("empty"); ok {
		t.Fatal("empty file hit")
	}
	os.Mkdir(filepath.Join(root, "jscode", "dir.qjc"), 0o700)
	if _, ok := s.Get("dir"); ok {
		t.Fatal("directory hit")
	}
}

func TestDirCodeStorePrunesLeastRecentlyUsed(t *testing.T) {
	root := t.TempDir()
	s := newDirCodeStore(root, 1000)
	blob := bytes.Repeat([]byte{7}, 300)
	base := time.Now().Add(-10 * time.Hour)
	for i := 0; i < 3; i++ { // 900 bytes: within the cap
		s.Put(fmt.Sprintf("k%d", i), blob)
		os.Chtimes(filepath.Join(root, "jscode", fmt.Sprintf("k%d.qjc", i)), base.Add(time.Duration(i)*time.Hour), base.Add(time.Duration(i)*time.Hour))
	}
	if n := s.Prune(); n != 0 {
		t.Fatalf("pruned %d within the cap", n)
	}
	// A hit refreshes k0 (the oldest), so k1 becomes the least recently used.
	if _, ok := s.Get("k0"); !ok {
		t.Fatal("k0 missing")
	}
	s.Put("k3", blob) // 1200 bytes: over the cap
	if n := s.Prune(); n != 1 {
		t.Fatalf("pruned %d, want 1", n)
	}
	for k, want := range map[string]bool{"k0": true, "k1": false, "k2": true, "k3": true} {
		if _, ok := s.Get(k); ok != want {
			t.Fatalf("%s present=%v want %v", k, ok, want)
		}
	}
	// A file bigger than the whole cap is not stored.
	s.Put("big", bytes.Repeat([]byte{1}, 2000))
	if _, ok := s.Get("big"); ok {
		t.Fatal("oversized entry stored")
	}
}

func TestDirCodeStorePrunesEveryNPutsAndStaleTemps(t *testing.T) {
	root := t.TempDir()
	s := newDirCodeStore(root, 100)
	dir := filepath.Join(root, "jscode")
	os.MkdirAll(dir, 0o700)
	old := filepath.Join(dir, ".tmp-crashed")
	os.WriteFile(old, []byte("half"), 0o600)
	os.Chtimes(old, time.Now().Add(-3*time.Hour), time.Now().Add(-3*time.Hour))
	fresh := filepath.Join(dir, ".tmp-live")
	os.WriteFile(fresh, []byte("half"), 0o600)
	for i := 0; i < codePruneEvery; i++ {
		s.Put(fmt.Sprintf("p%02d", i), bytes.Repeat([]byte{1}, 10))
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("crashed writer's temp file kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("a live writer's temp file removed")
	}
	var total int64
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if filepath.Ext(e.Name()) == codeExt {
			i, _ := e.Info()
			total += i.Size()
		}
	}
	if total > 100 {
		t.Fatalf("store holds %d bytes over a cap of 100", total)
	}
}

func TestDirCodeStoreConcurrentPuts(t *testing.T) {
	root := t.TempDir()
	s := newDirCodeStore(root, 0)
	a := bytes.Repeat([]byte("A"), 64<<10)
	b := bytes.Repeat([]byte("B"), 64<<10)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				if i%2 == 0 {
					s.Put("same", a) // many writers of one key
				} else {
					s.Put("same", b)
				}
				s.Put(fmt.Sprintf("own%d", i), a)
				if got, ok := s.Get("same"); ok && !bytes.Equal(got, a) && !bytes.Equal(got, b) {
					t.Errorf("torn read: %d bytes", len(got))
					return
				}
			}
		}(i)
	}
	wg.Wait()
	got, ok := s.Get("same")
	if !ok || (!bytes.Equal(got, a) && !bytes.Equal(got, b)) {
		t.Fatalf("final value torn: %d bytes ok=%v", len(got), ok)
	}
	ents, _ := os.ReadDir(filepath.Join(root, "jscode"))
	for _, e := range ents {
		if filepath.Ext(e.Name()) != codeExt {
			t.Fatalf("leftover %s", e.Name())
		}
	}
	if len(ents) != 17 {
		t.Fatalf("%d files, want 17", len(ents))
	}
}

func TestCacheEvictKeepsCodeStore(t *testing.T) {
	root := t.TempDir()
	c := NewCache(root, nil)
	s := newDirCodeStore(root, 0)
	s.Put("keep", []byte("x"))
	c.Touch()
	c.Keep = time.Nanosecond
	time.Sleep(2 * time.Millisecond)
	if _, err := c.Evict(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("keep"); !ok {
		t.Fatal("Cache.Evict removed the code store")
	}
}
