// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"

	"github.com/waypointmu/gtfparser"
)

// TinyFugue's status area (/status_add, %status_fields, %status_height) in the window's status
// bar. The bar draws the world, its state, --More--, activity and the clock itself, so those
// internal fields are left out; every other field of every status row is sent, in order, as a
// "status" event for the foreground world whenever it changes.

// statusField is one field as the window's StatusBar shows it (api/types.ts StatusField).
type statusField struct {
	Name  string `json:"name"`
	Text  string `json:"text"`
	Attrs string `json:"attrs,omitempty"`
}

// statusShownByBar are the internal fields the window's bar shows on its own.
var statusShownByBar = map[string]bool{"world": true, "more": true, "active": true, "clock": true}

// statusFields renders the status rows for a bar cols columns wide.
func (e *Engine) statusFields(cols int) []statusField {
	var out []statusField
	for _, row := range e.in.StatusRows(cols) {
		for _, sp := range row.Spans {
			f := sp.Field
			if f.Kind == gtfparser.StatusPad || (f.Kind == gtfparser.StatusInternal && statusShownByBar[f.Name]) {
				continue
			}
			r := []rune(sp.Text)
			val := string(r[min(sp.ValueStart, len(r)):min(sp.ValueStart+sp.ValueLen, len(r))])
			if strings.TrimSpace(val) == "" {
				continue
			}
			name := f.Name
			if f.Kind == gtfparser.StatusInternal {
				name = "@" + name
			}
			out = append(out, statusField{Name: name, Text: val, Attrs: sp.Attrs})
		}
	}
	return out
}

// syncStatus sends the status fields when they, or the foreground world, changed since the last
// time (called after every unit of work, once something asked for a redraw).
func (e *Engine) syncStatus() {
	if !e.statusDirty {
		return
	}
	e.statusDirty = false
	fg := ""
	if e.fg != nil {
		fg = e.fg.id()
	}
	fields := e.statusFields(max(e.caps.Cols, 80))
	var sig strings.Builder
	sig.WriteString(fg)
	for _, f := range fields {
		sig.WriteString("\x00" + f.Name + "\x01" + f.Text + "\x01" + f.Attrs)
	}
	if sig.String() == e.statusSig {
		return
	}
	e.statusSig = sig.String()
	if fields == nil {
		fields = []statusField{}
	}
	e.emitEvent(fg, "status", "status", map[string]any{"session": fg, "fields": fields})
}
