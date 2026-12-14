// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package store

import (
	"testing"

	"github.com/waypointmu/waypointmu/vfs"
)

func TestKVFS(t *testing.T) {
	m := vfs.NewMem(vfs.Options{})

	kv, err := OpenKVFS(m, "store.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := kv.Get("a"); err != nil || ok {
		t.Fatalf("empty get: %v %v", ok, err)
	}
	if err := kv.Set("a", []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := kv.Set("b", []byte("2")); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := kv.Get("a"); err != nil || !ok || string(v) != "1" {
		t.Fatalf("get a: %q %v %v", v, ok, err)
	}

	// reopened from the persisted file
	kv2, err := OpenKVFS(m, "store.json")
	if err != nil {
		t.Fatal(err)
	}
	if v, ok, _ := kv2.Get("b"); !ok || string(v) != "2" {
		t.Fatalf("reopen b: %q %v", v, ok)
	}

	keys, err := kv2.Keys("")
	if err != nil || len(keys) != 2 || keys[0] != "a" || keys[1] != "b" {
		t.Fatalf("keys: %v %v", keys, err)
	}
	if keys, _ := kv2.Keys("a"); len(keys) != 1 || keys[0] != "a" {
		t.Fatalf("prefix keys: %v", keys)
	}

	if err := kv2.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := kv2.Get("a"); ok {
		t.Fatal("a not deleted")
	}
}
