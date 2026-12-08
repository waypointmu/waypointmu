// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"
)

// Local data packages (section 3.2.20).
const (
	UIPackage    = "UI"
	NavPackage   = "Nav"
	PlacePackage = "Place"
)

// ErrNoFunction is what Host.Call returns for a function the package's entry does not export.
var ErrNoFunction = errors.New("gplus: no such function")

// scope is what a value is evaluated against.
type scope struct {
	w      *World
	pkg    *pack
	nav    *pack    // whose views Nav and show mean (an unlinked skin's: the package in its slot)
	code   *pack    // whose functions a definition names, when it is a dependency's (link.go)
	reads  []string // the data packages a function is given
	tokens map[string]string
	event  *Event
	// widget definitions
	props map[string]any
	row   *defRow
	ref   string
	noFn  bool // the install-time check calls nothing
}

type defRow struct {
	value any
	key   string
	index int
}

// data is the document of a package as this scope's package sees it.
func (s *scope) data(name string) any {
	switch name {
	case UIPackage:
		return s.w.ui[s.w.uiOwner(s.pkg.id)]
	case NavPackage:
		n := s.nav
		if n == nil {
			n = s.pkg
		}
		return s.w.navDoc(n)
	case PlacePackage:
		return s.w.placeDoc()
	}
	if d, ok := s.w.publishedFor(s.pkg.id, name); ok {
		return d
	}
	return s.w.data[name]
}

func (s *scope) read(b *gmcpplus.Binding) any {
	if s.props != nil { // inside a widget definition, templates and args name row and prop too
		switch b.Pkg {
		case "row":
			return s.rowField(b.Path)
		case "prop":
			return lookup(any(s.props), b.Path)
		}
	}
	return lookup(s.data(b.Pkg), b.Path)
}

func (s *scope) rowField(field string) any {
	if s.row == nil {
		return nil
	}
	if field == "$key" {
		return s.row.key
	}
	return lookup(s.row.value, field)
}

// snapshot is the data object a function is given: every package the screen reads.
func (s *scope) snapshot() map[string]any {
	out := map[string]any{}
	add := func(names []string) {
		for _, n := range names {
			if d := s.data(n); d != nil {
				out[n] = d
			}
		}
	}
	add(s.reads)
	add(s.pkg.set.GMCP.Subscribe)
	add([]string{UIPackage, NavPackage, PlacePackage})
	for _, dep := range slices.Backward(s.w.deps(s.pkg)) {
		maps.Copy(out, s.w.published[dep.id])
	}
	maps.Copy(out, s.w.published[s.pkg.id])
	return out
}

func (s *scope) call(name string, args ...any) (any, bool) {
	if s.noFn {
		return nil, false
	}
	p := s.pkg
	if s.code != nil {
		p = s.code
	}
	if p.Skin && len(s.w.deps(p)) == 0 { // a skin has no code
		s.w.report(s.pkg.id, "feature", "skin_code "+name, "not_implemented")
		return nil, false
	}
	v, err := s.w.invoke(p, name, args)
	if err != nil {
		if errors.Is(err, ErrNoFunction) {
			s.w.report(s.pkg.id, "feature", name, "missing_function")
		}
		return nil, false
	}
	return v, true
}

// token resolves a design token against the current palette.
func (s *scope) token(name string) any {
	if v, ok := s.tokens[name]; ok {
		return v
	}
	return nil
}

// colour resolves a "@color.x" string that a filter or a function gave.
func (s *scope) colour(v any) any {
	if t, ok := v.(string); ok && strings.HasPrefix(t, "@color.") {
		return s.token(t[1:])
	}
	return v
}

// eval is the current value of a compiled value; nil when it has none.
func (s *scope) eval(v gmcpplus.Value) any {
	switch v.Kind {
	case gmcpplus.Bound:
		raw := s.read(v.Bind)
		if len(v.Filters) == 0 {
			return raw
		}
		return s.colour(filtered(raw, v.Filters))
	case gmcpplus.Template:
		var b strings.Builder
		for _, p := range v.Parts {
			if t := Text(s.eval(p)); b.Len()+len(t) <= maxText {
				b.WriteString(t)
			}
		}
		return b.String()
	case gmcpplus.Func:
		args := []any{s.snapshot()}
		if s.props != nil {
			ctx := map[string]any{"prop": s.props, "ref": s.ref}
			if s.row != nil {
				ctx["row"], ctx["key"], ctx["index"] = s.row.value, s.row.key, s.row.index
			}
			args = append(args, ctx)
		} else if s.event != nil {
			args = append(args, s.event.payload())
		}
		r, ok := s.call(v.Name, args...)
		if !ok {
			return nil
		}
		return s.colour(r)
	case gmcpplus.Token:
		return s.token(v.Name)
	case gmcpplus.EventRef:
		if s.event == nil {
			return nil
		}
		return lookup(any(s.event.payload()), v.Name)
	case gmcpplus.PropRef:
		raw := lookup(any(s.props), v.Name)
		if len(v.Filters) == 0 {
			return raw
		}
		return s.colour(filtered(raw, v.Filters))
	case gmcpplus.RowRef:
		raw := s.rowField(v.Name)
		if len(v.Filters) == 0 {
			return raw
		}
		return s.colour(filtered(raw, v.Filters))
	}
	return v.Lit
}

// evalArgs evaluates an action's args: value objects anywhere inside plain JSON.
func (s *scope) evalArgs(x any, depth int) any {
	if depth > 32 {
		return nil
	}
	if gmcpplus.IsValueForm(x) {
		return s.eval(gmcpplus.FromAny(x))
	}
	switch v := x.(type) {
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = s.evalArgs(e, depth+1)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, e := range v {
			out[k] = s.evalArgs(e, depth+1)
		}
		return out
	}
	return x
}

// holds is the condition of animate, art-state and play (section 3.2.17).
func (s *scope) holds(c gmcpplus.Condition) bool {
	if c.When == nil {
		return len(c.WhenIn) == 0
	}
	v := s.eval(*c.When)
	if len(c.WhenIn) > 0 {
		if v == nil {
			return false
		}
		t := Text(v)
		for _, w := range c.WhenIn {
			if strings.EqualFold(w, t) {
				return true
			}
		}
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x == "true"
	}
	return false
}
