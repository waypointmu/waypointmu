// SPDX-License-Identifier: GPL-3.0-or-later

package js

import "github.com/waypointmu/waypointmu/abi"

// A package's own storage (docs/design/09-cmcp-0.3.md 4.3 and part 5): the standard localStorage
// (strings, synchronous, browser semantics) and wpmu.store (async, JSON values), both private to the
// package in its world, kept in its key/value store (store: SQLite on the desktop, browser storage
// in the web build), kept across reconnects and restarts.
//
// localStorage is served from a copy the realm holds (loaded once, on first use), never a round trip
// per call: writes update the copy at once and are written behind on the store's worker. This is
// doc 15's rule for the browser build, where the engine runs in a worker and a synchronous call
// cannot wait for storage.

// DefaultLocalStorageQuota is a package's localStorage quota in one world (keys and values, UTF-8).
const DefaultLocalStorageQuota = abi.DefaultLocalStorageQuota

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
