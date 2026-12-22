// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"strings"
)

// DefaultLocalStorageQuota is a package's localStorage quota in one world (keys and values, UTF-8).
const DefaultLocalStorageQuota = 5 << 20

// wpmu.store._ls backs the standard localStorage of a JS package (the engine's prelude installs
// globalThis.localStorage over these four calls): strings, synchronous, browser semantics, kept
// in the package's key/value store under lsPrefix. It is served from a copy the caller holds
// (loaded once, on first use), never a round trip per call: writes update the copy at once and are
// written behind on the store's worker (doc 15's rule for the browser build, where the engine
// runs in a worker and a synchronous call cannot wait for storage).
type localStore struct {
	items map[string]string
	size  int
}

func lsOf(c Ctx) (*localStore, error) {
	st := c.State()
	if ls, ok := st["localStore"].(*localStore); ok {
		return ls, nil
	}
	kv, err := kvOf(c)
	if err != nil {
		return nil, err
	}
	ls := &localStore{items: map[string]string{}}
	keys, err := kv.Keys(lsPrefix)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		b, ok, err := kv.Get(k)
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
	st["localStore"] = ls
	return ls, nil
}

// lsWrite stores one change behind the copy (v nil deletes).
func lsWrite(c Ctx, k string, v *string) {
	kv, err := kvOf(c)
	if err != nil {
		return
	}
	report := func(_ any, err error) {
		if err != nil {
			c.Log("warn", "localStorage: "+err.Error())
		}
	}
	if v == nil {
		c.Run(func() (any, error) { return nil, kv.Delete(lsPrefix + k) }, report)
		return
	}
	b, _ := json.Marshal(*v)
	c.Run(func() (any, error) { return nil, kv.Set(lsPrefix+k, b) }, report)
}

func init() {
	const perm = "none (storage must exist)"
	Register(
		&Entry{Path: "store._ls.load", Kind: Sync, Result: "object", PermDoc: perm,
			Doc: "Internal: loads the package's localStorage copy ({key: value}).",
			Handler: func(c Ctx, _ Args) (any, error) {
				ls, err := lsOf(c)
				if err != nil {
					return nil, err
				}
				return ls.items, nil
			}},
		&Entry{Path: "store._ls.set", Kind: Sync, Params: []Param{{Name: "key", Type: "string"}, {Name: "value", Type: "string"}}, Result: "boolean", PermDoc: perm,
			Doc: "Internal: localStorage.setItem; false when the quota would be exceeded.",
			Handler: func(c Ctx, a Args) (any, error) {
				ls, err := lsOf(c)
				if err != nil {
					return nil, err
				}
				k, v := a.Str(0), a.Str(1)
				old, had := ls.items[k]
				n := ls.size + len(v) - len(old)
				if !had {
					n += len(k)
				}
				quota := DefaultLocalStorageQuota
				if f := c.Hosts().LocalStorageQuota; f != nil {
					if q := f(); q > 0 {
						quota = q
					}
				}
				if n > quota {
					return false, nil // the prelude throws QuotaExceededError
				}
				ls.items[k], ls.size = v, n
				lsWrite(c, k, &v)
				return true, nil
			}},
		&Entry{Path: "store._ls.remove", Kind: Sync, Params: []Param{{Name: "key", Type: "string"}}, Result: "", PermDoc: perm,
			Doc: "Internal: localStorage.removeItem.",
			Handler: func(c Ctx, a Args) (any, error) {
				ls, err := lsOf(c)
				if err != nil {
					return nil, err
				}
				k := a.Str(0)
				if old, ok := ls.items[k]; ok {
					ls.size -= len(k) + len(old)
					delete(ls.items, k)
					lsWrite(c, k, nil)
				}
				return nil, nil
			}},
		&Entry{Path: "store._ls.clear", Kind: Sync, Result: "", PermDoc: perm,
			Doc: "Internal: localStorage.clear.",
			Handler: func(c Ctx, _ Args) (any, error) {
				ls, err := lsOf(c)
				if err != nil {
					return nil, err
				}
				for k := range ls.items {
					lsWrite(c, k, nil)
				}
				ls.items, ls.size = map[string]string{}, 0
				return nil, nil
			}},
	)
}
