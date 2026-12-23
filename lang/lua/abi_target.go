// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"

	glua "github.com/waypointmu/gopher-lua"
)

// wpmu.ui.target(address) is the handle over the table's target entries (abi/slots.go), as the JS
// prelude builds it: put, remove, list, need and request, called with a dot or a colon.
const targetHandleSrc = `
local raw, request = ...
return function(address)
  local addr = tostring(address)
  local h = {address = addr}
  local function args(...) if (...) == h then return select(2, ...) end return ... end
  function h.put(...) local id, spec, opts = args(...) return raw.put(addr, id, spec, opts) end
  function h.remove(...) local id, opts = args(...) return raw.remove(addr, id, opts) end
  function h.list(...) return raw.list(addr, (args(...))) end
  function h.need(...) return raw.need(addr, (args(...))) end
  function h.request(...)
    local why, mode = args(...)
    local n, err = raw.need(addr, mode)
    if not n then return nil, err end
    return request(n.permission, (n.describe and n.describe .. ". " or "") .. (why or ""))
  end
  return h
end
`

// bindTarget puts wpmu.ui.target in the script's wpmu table once the table's entries are bound.
func (r *Runtime) bindTarget(L *glua.LState, sq *glua.LTable) {
	ui, _ := sq.RawGetString("ui").(*glua.LTable)
	if ui == nil {
		return
	}
	raw, _ := ui.RawGetString("_raw").(*glua.LTable)
	if raw == nil {
		return
	}
	target := raw.RawGetString("target")
	pm, _ := sq.RawGetString("perm").(*glua.LTable)
	if target == glua.LNil || pm == nil {
		return
	}
	fn, err := Load(L, strings.NewReader(targetHandleSrc), "=wpmu.ui.target")
	if err != nil {
		return
	}
	L.Push(fn)
	L.Push(target)
	L.Push(pm.RawGetString("request"))
	if err := L.PCall(2, 1, nil); err != nil {
		return
	}
	ui.RawSetString("target", L.Get(-1))
	L.Pop(1)
}
