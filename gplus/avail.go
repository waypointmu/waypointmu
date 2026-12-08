// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// What the game says is not available: a data package it refused or took away
// (GNext.Subscribed), and a verb it answered with not_available (GNext.Cmd.Reply). The model
// marks what depends on them, so a front end greys it and says why instead of showing old
// values. Nothing here touches the player's arrangement. A change of place asks again.

import (
	"errors"
	"fmt"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

// ErrUnavailable means the control's command is not available here; the message says why.
var ErrUnavailable = errors.New("gplus: not available")

// maxReason bounds a reason or a hint of the game.
const maxReason = 200

func reasonText(s string) string {
	s = printable(s)
	if len(s) > maxReason {
		s = strings.ToValidUTF8(s[:maxReason], "")
	}
	return strings.TrimSpace(s)
}

// refusal is a GNext.Subscribed error code in words.
func refusal(code string) string {
	switch code {
	case "", "not_available":
		return "not available here"
	case "no_such_package":
		return "the game does not have this"
	case "not_subscribable":
		return "the game does not give this"
	case "too_many_subs":
		return "too many subscriptions"
	}
	return reasonText("not available: " + strings.ReplaceAll(code, "_", " "))
}

// SetSubscribed takes the entries of GNext.Subscribed: the complete set the game now serves,
// refused requests included.
func (w *World) SetSubscribed(entries []gnext.SubEntry) {
	listed := map[string]bool{}
	changed := false
	for _, e := range entries {
		if !validData(e.Pkg) {
			continue
		}
		listed[e.Pkg] = true
		if e.Rejected() {
			if w.subs[e.Pkg] {
				changed = w.refuse(e.Pkg, refusal(e.Err)) || changed
			}
			delete(w.confirmed, e.Pkg)
			continue
		}
		w.confirmed[e.Pkg] = true
		changed = w.accept(e.Pkg) || changed
	}
	for name := range w.confirmed { // taken away
		if !listed[name] {
			delete(w.confirmed, name)
			if w.subs[name] {
				changed = w.refuse(name, refusal("")) || changed
			}
		}
	}
	if changed {
		w.touch()
	}
}

// Refuse notes that a data package could not be had, with the protocol's error code.
func (w *World) Refuse(name, code string) {
	if w.subs[name] && w.refuse(name, refusal(code)) {
		w.touch()
	}
}

func (w *World) refuse(name, why string) bool {
	delete(w.data, name) // never show what is old
	if w.refused[name] == why {
		return false
	}
	w.refused[name] = why
	return true
}

// accept ends a refusal; what the game would not do may work again too.
func (w *World) accept(name string) bool {
	if _, ok := w.refused[name]; !ok {
		return false
	}
	delete(w.refused, name)
	clear(w.blocked)
	return true
}

// CommandUnavailable notes the game's not_available answer to a verb. Its controls are marked,
// with the hint, until the places change or refused data is served again.
func (w *World) CommandUnavailable(verb, hint string) {
	if verb == "" || len(w.blocked) >= 256 {
		return
	}
	if hint = reasonText(hint); hint == "" {
		hint = "not available here"
	}
	if w.blocked[verb] != hint {
		w.blocked[verb] = hint
		w.touch()
	}
}

// retry forgets what a new place may have changed: refused data is asked for again (it stays
// marked until the game answers).
func (w *World) retry() {
	clear(w.blocked)
	for name := range w.refused {
		delete(w.subs, name)
	}
}

// why is the reason a data package is not available, "" when it is. Besides the protocol's
// refusal, a document that holds nothing but a text member "unavailable" says so itself.
func (w *World) why(name string) string {
	if r := w.refused[name]; r != "" {
		return r
	}
	if d, ok := w.data[name].(map[string]any); ok && len(d) == 1 {
		if s, ok := d["unavailable"].(string); ok {
			return reasonText(s)
		}
	}
	return ""
}

// whyAny is the reason of the first unavailable package of a list.
func (w *World) whyAny(names []string) string {
	for _, n := range names {
		if r := w.why(n); r != "" {
			return r
		}
	}
	return ""
}

// whyAll is a reason when every one of the game's packages in the list is unavailable.
func (w *World) whyAll(p *pack, names []string) string {
	first := ""
	for _, n := range names {
		if _, local := w.publishedFor(p.id, n); local || !validData(n) {
			continue
		}
		r := w.why(n)
		if r == "" {
			return ""
		}
		if first == "" {
			first = r
		}
	}
	return first
}

// bindings are the data packages a value reads.
func bindings(out []string, v gmcpplus.Value) []string {
	if v.Kind == gmcpplus.Bound && v.Bind != nil {
		out = appendOnce(out, v.Bind.Pkg)
	}
	for _, p := range v.Parts {
		out = bindings(out, p)
	}
	return out
}

// blockedBy is why a control's commands are not available ("" at least one is, or it has
// none). disabled means it then does nothing at all.
func (w *World) blockedBy(on []gmcpplus.Action, event string) (why string, disabled bool) {
	other := false
	for _, a := range on {
		if event != "" && a.Event != event {
			continue
		}
		if a.Set != "" || a.Show != nil || a.Emit != "" {
			other = true
		}
		if a.Cmd == "" {
			continue
		}
		r := w.blocked[a.Cmd]
		if r == "" {
			return "", false
		}
		why = r
	}
	return why, why != "" && !other
}

func unavailable(why string) error { return fmt.Errorf("%w: %s", ErrUnavailable, why) }
