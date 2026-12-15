package js

import (
	"testing"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/store"
)

type memKV struct{ m map[string][]byte }

func (k *memKV) Get(key string) ([]byte, bool, error) { v, ok := k.m[key]; return v, ok, nil }
func (k *memKV) Set(key string, v []byte) error       { k.m[key] = v; return nil }
func (k *memKV) Delete(key string) error              { delete(k.m, key); return nil }
func (k *memKV) Keys(string) ([]string, error)        { return nil, nil }
func (k *memKV) Close() error                         { return nil }

func TestStoresRemove(t *testing.T) {
	p := perm.Principal{Kind: perm.WorldPkg, World: "w", ID: "pkg"}
	s := NewStores(t.TempDir())
	if err := s.Remove(p); err != nil {
		t.Fatal(err) // nothing stored is no error
	}
	if _, err := s.Open(p); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(p); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.open[s.Dir(p)]; ok {
		t.Fatal("still open after Remove")
	}
}

func TestStoresOpenKVHook(t *testing.T) {
	if _, err := store.Open(store.DBPath(t.TempDir())); err == nil {
		t.Skip("this build has a database; the hook is for wpmu_nodb")
	}
	s := NewStores(t.TempDir())
	got := ""
	s.OpenKV = func(dir string) (store.KV, error) { got = dir; return &memKV{m: map[string][]byte{}}, nil }
	p := perm.Principal{Kind: perm.WorldPkg, World: "w", ID: "pkg"}
	st, err := s.Open(p)
	if err != nil || st.KV == nil || got != s.Dir(p) {
		t.Fatalf("hook not used: %v %q", err, got)
	}
}
