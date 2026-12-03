// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

func TestCacheHitMissMismatchEviction(t *testing.T) {
	root := t.TempDir()
	clk := core.NewFakeClock(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC))
	c := NewCache(root, clk)
	src := SourceHash("export const x = 1")
	if _, ok := c.Get(src); ok {
		t.Fatal("empty cache hit")
	}
	if err := c.Put(src, []byte("bytecode")); err != nil {
		t.Fatal(err)
	}
	if bc, ok := c.Get(src); !ok || string(bc) != "bytecode" {
		t.Fatalf("hit %q %v", bc, ok)
	}
	if _, ok := c.Get(SourceHash("other")); ok {
		t.Fatal("hit for another source")
	}

	// A file from another build (a different fingerprint in the header) is a miss and is removed.
	other := &Cache{Root: root, Clock: clk, fp: Fingerprint{Engine: "x", EngineVersion: "v0"}}
	enc, err := other.encode(src, []byte("old"))
	if err != nil {
		t.Fatal(err)
	}
	p := c.path(src)
	if err := os.WriteFile(p, enc, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Get(src); ok {
		t.Fatal("mismatched fingerprint hit")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("stale file not removed")
	}

	// Header round trip.
	if err := c.Put(src, []byte("bc")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	h, _, err := ReadHeader(b)
	if err != nil || h.Format != CacheFormat || h.Fingerprint != c.Fingerprint().String() || h.Source != src {
		t.Fatalf("header %+v %v", h, err)
	}

	// Two generations: the other one is evicted only after Keep without use.
	if err := other.Touch(); err != nil {
		t.Fatal(err)
	}
	if gone, _ := c.Evict(); len(gone) != 0 {
		t.Fatalf("fresh generation evicted: %v", gone)
	}
	clk.Advance(31 * 24 * time.Hour)
	if err := c.Touch(); err != nil {
		t.Fatal(err)
	}
	gone, err := c.Evict()
	if err != nil || len(gone) != 1 || gone[0] != other.fp.Folder() {
		t.Fatalf("evicted %v %v", gone, err)
	}
	if _, err := os.Stat(filepath.Join(root, c.fp.Folder())); err != nil {
		t.Fatal("own generation removed")
	}
}

func TestFingerprintIncludesAPIVersion(t *testing.T) {
	f := Fingerprint{Engine: "e", EngineVersion: "1"}
	if s := f.String(); !contains(s, "api=") || !contains(s, "fmt=") {
		t.Fatalf("fingerprint %q", s)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
