// SPDX-License-Identifier: GPL-3.0-or-later

//go:build wpmu_nodb

package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Open returns ErrNoDB: this build has no database.
func Open(path string) (DB, error) { return nil, ErrNoDB }

// OpenBusy returns ErrNoDB: this build has no database.
func OpenBusy(path string, busy time.Duration) (DB, error) { return nil, ErrNoDB }

// KVOf returns ErrNoDB: this build has no database.
func KVOf(db DB) (KV, error) { return nil, ErrNoDB }

// jsonKV keeps the key/value table in a JSON file, rewritten atomically on each change.
type jsonKV struct {
	path string
	m    map[string][]byte
}

// OpenKV opens the JSON-file key/value store in an owner's folder.
func OpenKV(dir string) (KV, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	k := &jsonKV{path: filepath.Join(dir, JSONFile), m: map[string][]byte{}}
	b, err := os.ReadFile(k.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, &k.m); err != nil {
			return nil, err
		}
	}
	return k, nil
}

func (k *jsonKV) save() error {
	b, err := json.Marshal(k.m)
	if err != nil {
		return err
	}
	tmp := k.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, k.path)
}

func (k *jsonKV) Get(key string) ([]byte, bool, error) {
	v, ok := k.m[key]
	if ok && v == nil {
		v = []byte{}
	}
	return v, ok, nil
}

func (k *jsonKV) Set(key string, v []byte) error {
	if v == nil {
		v = []byte{}
	}
	k.m[key] = append([]byte(nil), v...)
	return k.save()
}

func (k *jsonKV) Delete(key string) error {
	if _, ok := k.m[key]; !ok {
		return nil
	}
	delete(k.m, key)
	return k.save()
}

func (k *jsonKV) Keys(prefix string) ([]string, error) {
	var out []string
	for s := range k.m {
		if strings.HasPrefix(s, prefix) {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (k *jsonKV) Close() error { return nil }
