// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.ui.target(address): the calls are table entries (abi/slots.go: ui._raw.target.put, remove,
// list, need, and ui.targets, ui.windows); this is the handle the prelude builds over them.

import "github.com/waypointmu/waypointmu/abi/slotspec"

// AllWorlds is the World of an entry a client-level extension put under "client/": every world shows it.
const AllWorlds = slotspec.AllWorlds

// Limits of items on windows.
const (
	MaxWindowItems  = slotspec.MaxWindowItems
	MaxCanvasPixels = slotspec.MaxCanvasPixels
	MaxCanvasHits   = slotspec.MaxCanvasHits
	MaxOverPct      = slotspec.MaxOverPct
	MaxOverOpacity  = slotspec.MaxOverOpacity
)

// targetPrelude defines wpmu.ui.target(address): a frozen handle over the raw calls.
const targetPrelude = `put("ui.target", (address) => {
  const addr = String(address);
  const raw = wpmu.ui._raw.target;
  return Object.freeze({
    address: addr,
    put: (id, spec, opts) => raw.put(addr, id, spec, opts),
    remove: (id, opts) => raw.remove(addr, id, opts),
    list: (opts) => raw.list(addr, opts),
    need: (mode) => raw.need(addr, mode),
    request: (why, mode) => { const n = raw.need(addr, mode); return wpmu.perm.request(n.permission, (n.describe ? n.describe + ". " : "") + (why || "")); },
  });
});
`
