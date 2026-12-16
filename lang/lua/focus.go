// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"sync"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/perm"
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

// ClipboardHost is the optional part of the Host behind wpmu.clipboard (the same pattern as
// SpeechHost). ClipboardPrincipal says who a script owner (a plugin, package or script name) of
// world is. A host without it gets no clipboard at all: every call is refused.
type ClipboardHost interface {
	ClipboardPrincipal(world, owner string) perm.Principal
}

// ClipboardFunc writes text to the system clipboard for a script (owner: the script or package
// name). The engine has already refused a world or game package; the head may still ask the
// player.
type ClipboardFunc func(owner, world, text string) error

// ClipboardReadFunc returns the system clipboard's text for a script. Only the player's own
// scripts and client extensions reach it (perm.ClipboardRead); the head asks the player first.
type ClipboardReadFunc func(owner, world string) (string, error)

var (
	clipFns     sync.Map // *Runtime -> ClipboardFunc
	clipReadFns sync.Map // *Runtime -> ClipboardReadFunc
)

// SetClipboard gives the runtime's scripts wpmu.clipboard.set. nil removes it.
func (r *Runtime) SetClipboard(fn ClipboardFunc) {
	if fn == nil {
		clipFns.Delete(r)
		return
	}
	clipFns.Store(r, fn)
}

// SetClipboardRead gives the runtime's scripts wpmu.clipboard.get. nil removes it.
func (r *Runtime) SetClipboardRead(fn ClipboardReadFunc) {
	if fn == nil {
		clipReadFns.Delete(r)
		return
	}
	clipReadFns.Store(r, fn)
}

// clipboardRefusal is why a script may not use the clipboard, or nil. Writing and reading follow
// the JavaScript rule (lang/js/api_ui.go): a world or game package never writes without the
// player's consent, and never reads at all; the player's own scripts and extensions may do both.
func (r *Runtime) clipboardRefusal(so *scriptEnv, world string, read bool) error {
	ch, ok := r.host.(ClipboardHost)
	if !ok {
		return errors.New("the clipboard is not available in this client")
	}
	switch ch.ClipboardPrincipal(world, so.name).Kind {
	case perm.WorldPkg, perm.Game:
		if read {
			return errors.New("a game's package may not read the clipboard")
		}
		return errors.New("a game's package may not write to the clipboard without your consent")
	}
	return nil
}

// clipboardTable is wpmu.clipboard: set(text) returns true, or nil and why not; get() returns the
// clipboard's text, or nil and why not.
func (r *Runtime) clipboardTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.NewTable()
	t.RawSetString("set", L.NewFunction(func(L *glua.LState) int {
		text := L.CheckString(1)
		if err := r.clipboardRefusal(so, r.cur.world, false); err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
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
	t.RawSetString("get", L.NewFunction(func(L *glua.LState) int {
		if err := r.clipboardRefusal(so, r.cur.world, true); err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		v, ok := clipReadFns.Load(r)
		if !ok {
			L.Push(glua.LNil)
			L.Push(glua.LString("the clipboard is not available in this client"))
			return 2
		}
		text, err := v.(ClipboardReadFunc)(so.name, r.cur.world)
		if err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		L.Push(glua.LString(text))
		return 1
	}))
	return t
}
