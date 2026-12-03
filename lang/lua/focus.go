// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"sync"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// FocusFunc moves the panel focus for a script, as the client's /winnav does (docs/design/13-ui-api.md,
// "Panel focus"): op is a /winnav word (next, prev, left, right, up, down, goto, close, world,
// focus, hints, zoom, list), arg its argument. It returns the place that has focus afterwards, or
// for "list" the list of places.
type FocusFunc func(world, op, arg string) (any, error)

var focusFns sync.Map // *Runtime -> FocusFunc

// SetFocus gives the runtime's scripts wpmu.ui.focus. nil removes it.
func (r *Runtime) SetFocus(fn FocusFunc) {
	if fn == nil {
		focusFns.Delete(r)
		return
	}
	focusFns.Store(r, fn)
}

// luaFocus is wpmu.ui.focus(op [, arg]): nil and a message when the client has no panels.
func (r *Runtime) luaFocus(L *glua.LState) int {
	op := L.CheckString(1)
	arg := L.OptString(2, "")
	v, ok := focusFns.Load(r)
	if !ok {
		L.Push(glua.LNil)
		L.Push(glua.LString("panel focus is not available in this client"))
		return 2
	}
	res, err := v.(FocusFunc)(r.cur.world, op, arg)
	if err != nil {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	L.Push(toLua(L, res))
	return 1
}

// ClipboardFunc writes text to the system clipboard for a script (owner: the script or package
// name; the client decides whether that owner may: a game's package needs the player's consent).
type ClipboardFunc func(owner, world, text string) error

var clipFns sync.Map // *Runtime -> ClipboardFunc

// SetClipboard gives the runtime's scripts wpmu.clipboard.set. nil removes it.
func (r *Runtime) SetClipboard(fn ClipboardFunc) {
	if fn == nil {
		clipFns.Delete(r)
		return
	}
	clipFns.Store(r, fn)
}

// clipboardTable is wpmu.clipboard: set(text) returns true, or nil and why not.
func (r *Runtime) clipboardTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.NewTable()
	t.RawSetString("set", L.NewFunction(func(L *glua.LState) int {
		text := L.CheckString(1)
		v, ok := clipFns.Load(r)
		if !ok {
			L.Push(glua.LNil)
			L.Push(glua.LString("the clipboard is not available in this client"))
			return 2
		}
		if err := v.(ClipboardFunc)(so.name, r.cur.world, text); err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		L.Push(glua.LTrue)
		return 1
	}))
	return t
}
