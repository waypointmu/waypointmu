// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"sort"
	"strings"

	"github.com/waypointmu/waypointmu/vfs"
)

// vfsKV keeps the key/value table in one JSON file on a vfs.FS, rewritten in full on each change.
// It is the browser build's store (OPFS) and a uniform store for any client that already has a
// vfs.FS: per-owner, content is small (settings, grants, package state), so a full rewrite is
// cheaper than a second storage engine.
type vfsKV struct {
	fs   vfs.FS
	name string
	m    map[string][]byte
}

// OpenKVFS opens a JSON-file key/value store on fs (name is relative to its root). A missing file
// is an empty store; a file that does not parse is an error. It is loop-owned like the other
// stores, so it needs no lock.
func OpenKVFS(f vfs.FS, name string) (KV, error) {
	k := &vfsKV{fs: f, name: name, m: map[string][]byte{}}
	b, err := f.ReadFile(name)
	switch {
	case err == nil:
		if len(b) > 0 {
			if err := json.Unmarshal(b, &k.m); err != nil {
				return nil, err
			}
		}
	case errors.Is(err, fs.ErrNotExist):
		// empty store
	default:
		return nil, err
	}
	return k, nil
}

func (k *vfsKV) Get(key string) ([]byte, bool, error) {
	v, ok := k.m[key]
	if ok && v == nil {
		v = []byte{}
	}
	return v, ok, nil
}

func (k *vfsKV) Set(key string, v []byte) error {
	if v == nil {
		v = []byte{}
	}
	k.m[key] = append([]byte(nil), v...)
	return k.save()
}

func (k *vfsKV) Delete(key string) error {
	if _, ok := k.m[key]; !ok {
		return nil
	}
	delete(k.m, key)
	return k.save()
}

func (k *vfsKV) Keys(prefix string) ([]string, error) {
	var out []string
	for s := range k.m {
		if strings.HasPrefix(s, prefix) {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (k *vfsKV) Close() error { return nil }

func (k *vfsKV) save() error {
	b, err := json.Marshal(k.m)
	if err != nil {
		return err
	}
	return k.fs.WriteFile(k.name, b)
}
