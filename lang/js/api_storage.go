// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/store"
)

// A package's own storage (docs/design/09-cmcp-0.3.md 4.3 and part 5): the standard localStorage
// (strings, synchronous, browser semantics) and wpmu.store (async, JSON values), both private to the
// package in its world, kept in its key/value store (store: SQLite on the desktop, browser storage
// in the web build), kept across reconnects and restarts.
//
// localStorage is served from a copy the realm holds (loaded once, on first use), never a round trip
// per call: writes update the copy at once and are written behind on the store's worker. This is
// doc 15's rule for the browser build, where the engine runs in a worker and a synchronous call
// cannot wait for storage.

// lsPrefix keeps localStorage's keys apart from wpmu.store's in the package's key/value store.
const lsPrefix = "\x00ls:"

// DefaultLocalStorageQuota is a package's localStorage quota in one world (keys and values, UTF-8).
const DefaultLocalStorageQuota = 5 << 20

var storageAPI = []APIEntry{
	{"store.get", Async, []string{"key"}},
	{"store.set", Async, []string{"key", "value"}},
	{"store.delete", Async, []string{"key"}},
	{"store.keys", Async, []string{"prefix"}},
	{"store._ls.load", Sync, nil},
	{"store._ls.set", Sync, []string{"key", "value"}},
	{"store._ls.remove", Sync, []string{"key"}},
	{"store._ls.clear", Sync, nil},
}

// localStore is a realm's localStorage copy.
type localStore struct {
	items map[string]string
	size  int
}

func init() {
	API = append(API, storageAPI...)
	for _, n := range []string{"get", "set", "delete"} {
		asyncFns["store."+n] = asyncFns["store.kv."+n]
	}
	asyncFns["store.keys"] = func(r *Realm, a args, done func(any, error)) {
		asyncFns["store.kv.keys"](r, a, func(v any, err error) {
			ks, _ := v.([]string)
			out := make([]string, 0, len(ks))
			for _, k := range ks {
				if !strings.HasPrefix(k, lsPrefix) {
					out = append(out, k)
				}
			}
			done(out, err)
		})
	}
	// the localStorage copy: kept in the realm, written behind
	syncFns["store._ls.load"] = func(r *Realm, _ args) (any, error) {
		ls, err := r.localStore()
		if err != nil {
			return nil, err
		}
		return ls.items, nil
	}
	syncFns["store._ls.set"] = func(r *Realm, a args) (any, error) {
		ls, err := r.localStore()
		if err != nil {
			return nil, err
		}
		k, v := a.str(0), a.str(1)
		old, had := ls.items[k]
		n := ls.size + len(v) - len(old)
		if !had {
			n += len(k)
		}
		if n > r.lsQuota() {
			return false, nil // the prelude throws QuotaExceededError
		}
		ls.items[k], ls.size = v, n
		r.lsWrite(k, &v)
		return true, nil
	}
	syncFns["store._ls.remove"] = func(r *Realm, a args) (any, error) {
		ls, err := r.localStore()
		if err != nil {
			return nil, err
		}
		k := a.str(0)
		if old, ok := ls.items[k]; ok {
			ls.size -= len(k) + len(old)
			delete(ls.items, k)
			r.lsWrite(k, nil)
		}
		return nil, nil
	}
	syncFns["store._ls.clear"] = func(r *Realm, _ args) (any, error) {
		ls, err := r.localStore()
		if err != nil {
			return nil, err
		}
		for k := range ls.items {
			r.lsWrite(k, nil)
		}
		ls.items, ls.size = map[string]string{}, 0
		return nil, nil
	}
}

func (r *Realm) lsQuota() int {
	if f := r.rt.rs.o.LocalStorageQuota; f != nil {
		if q := f(r.rt.world); q > 0 {
			return q
		}
	}
	return DefaultLocalStorageQuota
}

// localStore loads the realm's localStorage copy on first use.
func (r *Realm) localStore() (*localStore, error) {
	if r.ls != nil {
		return r.ls, nil
	}
	s, err := r.storage()
	if err == nil && s.KV == nil {
		err = errors.New("key/value store is not available")
	}
	if err != nil {
		return nil, err
	}
	ls := &localStore{items: map[string]string{}}
	keys, err := s.KV.Keys(lsPrefix)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		b, ok, err := s.KV.Get(k)
		if err != nil || !ok {
			continue
		}
		var v string
		if json.Unmarshal(b, &v) != nil {
			v = string(b)
		}
		name := strings.TrimPrefix(k, lsPrefix)
		ls.items[name] = v
		ls.size += len(name) + len(v)
	}
	r.ls = ls
	return ls, nil
}

// lsWrite stores one change behind the copy (v nil deletes).
func (r *Realm) lsWrite(k string, v *string) {
	s, err := r.storage()
	if err != nil || s.KV == nil {
		return
	}
	as := store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}
	report := func(err error) {
		if err != nil {
			r.rt.rs.logf("warn", r.id, "localStorage: %v", err)
		}
	}
	if v == nil {
		as.Delete(s.KV, lsPrefix+k, report)
		return
	}
	b, _ := json.Marshal(*v)
	as.Set(s.KV, lsPrefix+k, b, report)
}

// localStoragePrelude installs globalThis.localStorage over the copy (Storage interface: getItem,
// setItem, removeItem, clear, key, length). No sessionStorage: a package's memory is per connection.
const localStoragePrelude = `
{ let items = null;
  const load = () => { if (items === null) { items = new Map(Object.entries(wpmu.store._ls.load() || {})); } return items; };
  const quota = () => { const e = new Error("localStorage quota exceeded"); e.name = "QuotaExceededError"; return e; };
  const ls = {
    getItem(k) { const v = load().get(String(k)); return v === undefined ? null : v; },
    setItem(k, v) { k = String(k); v = String(v); load(); if (!wpmu.store._ls.set(k, v)) throw quota(); items.set(k, v); },
    removeItem(k) { k = String(k); load(); wpmu.store._ls.remove(k); items.delete(k); },
    clear() { load(); wpmu.store._ls.clear(); items.clear(); },
    key(i) { const ks = [...load().keys()].sort(); return i >= 0 && i < ks.length ? ks[i] : null; },
    get length() { return load().size; },
  };
  Object.defineProperty(globalThis, "localStorage", { value: Object.freeze(ls), writable: false, enumerable: false });
}
`
