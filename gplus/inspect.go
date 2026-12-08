// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// inspect.go: a read-only look at a world's presentation state, for a client's developer and
// support tools. Nothing here changes what is drawn.

import (
	"maps"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"
)

// Inspection is what a World holds besides its Model.
type Inspection struct {
	Packages  []string          `json:"packages"`
	Asked     []string          `json:"asked"`     // data packages the game was asked for
	Confirmed []string          `json:"confirmed"` // those GNext.Subscribed listed
	Refused   map[string]string `json:"refused"`   // data package -> why
	Blocked   map[string]string `json:"blocked"`   // verb -> why
	Data      map[string]any    `json:"data"`      // the documents held now
	LeftOut   []string          `json:"leftOut"`   // what was reported as left out
}

// Inspect copies that state.
func (w *World) Inspect() Inspection {
	reported := []string{}
	for k := range w.reported {
		reported = append(reported, strings.ReplaceAll(k, "\x00", " "))
	}
	slices.Sort(reported)
	keys := func(m map[string]bool) []string {
		out := []string{}
		for k, on := range m {
			if on {
				out = append(out, k)
			}
		}
		slices.Sort(out)
		return out
	}
	return Inspection{Packages: w.Packages(), Asked: keys(w.subs), Confirmed: keys(w.confirmed),
		Refused: maps.Clone(w.refused), Blocked: maps.Clone(w.blocked), Data: maps.Clone(w.data), LeftOut: reported}
}

// describeBinds says, for each property of a node that reads something, what it reads.
func describeBinds(props map[string]gmcpplus.Value, def *gmcpplus.Def) map[string]string {
	var out map[string]string
	set := func(name string, v gmcpplus.Value) {
		if v.Kind == gmcpplus.Literal {
			return
		}
		if out == nil {
			out = map[string]string{}
		}
		out[name] = describeValue(v)
	}
	for name, v := range props {
		set(name, v)
	}
	if def != nil {
		for _, r := range def.Repeats {
			set("repeat "+r.Rows.Name, r.Rows)
		}
	}
	return out
}

func describeValue(v gmcpplus.Value) string {
	s := ""
	switch v.Kind {
	case gmcpplus.Literal:
		return Text(v.Lit)
	case gmcpplus.Bound:
		if v.Bind != nil {
			s = v.Bind.Pkg + " " + v.Bind.Path
		}
	case gmcpplus.Template:
		var b strings.Builder
		for _, p := range v.Parts {
			if p.Kind == gmcpplus.Literal {
				b.WriteString(Text(p.Lit))
			} else {
				b.WriteString("{" + describeValue(p) + "}")
			}
		}
		return b.String()
	case gmcpplus.Func:
		s = "function " + v.Name
	case gmcpplus.Token:
		s = "token " + v.Name
	case gmcpplus.EventRef:
		s = "event " + v.Name
	case gmcpplus.PropRef:
		s = "prop " + v.Name
	case gmcpplus.RowRef:
		s = "row " + v.Name
	}
	if len(v.Filters) > 0 {
		s += " | " + strings.Join(v.Filters, " | ")
	}
	return s
}
