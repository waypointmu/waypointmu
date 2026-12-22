// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"sync"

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
