// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// line.style recolours the line a trigger is handling, the same for both languages.

// LineStyler is a LineHost whose line has styled spans a handler may change. SetSpans keeps the
// same text.
type LineStyler interface {
	LineHost
	Spans() ([]proto.Span, bool)
	SetSpans(spans []proto.Span) bool
}

// styleColor reads a colour: 0-255, "#rrggbb", or false for the default colour (nil).
func styleColor(key string, v any) (*proto.Color, error) {
	bad := fmt.Errorf("line.style: %s must be 0-255, \"#rrggbb\" or false", key)
	switch x := v.(type) {
	case bool:
		if !x {
			return nil, nil
		}
	case float64:
		if x == math.Trunc(x) && x >= 0 && x <= 255 {
			c := proto.Palette(uint8(x))
			return &c, nil
		}
	case string:
		if len(x) == 7 && x[0] == '#' {
			if n, err := strconv.ParseUint(x[1:], 16, 32); err == nil {
				c := proto.RGB(uint8(n>>16), uint8(n>>8), uint8(n))
				return &c, nil
			}
		}
	}
	return nil, bad
}

// styleChange turns the attributes into a change of one span.
func styleChange(attrs map[string]any) (func(*proto.Span), error) {
	if len(attrs) == 0 {
		return nil, errors.New("line.style(attrs): no attributes")
	}
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys) // one error for one call, whatever the map order
	var changes []func(*proto.Span)
	for _, k := range keys {
		v := attrs[k]
		if k == "fg" || k == "bg" {
			c, err := styleColor(k, v)
			if err != nil {
				return nil, err
			}
			fg := k == "fg"
			changes = append(changes, func(sp *proto.Span) {
				var own *proto.Color
				if c != nil {
					cp := *c
					own = &cp
				}
				if fg {
					sp.Fg = own
				} else {
					sp.Bg = own
				}
			})
			continue
		}
		var field func(*proto.Span) *bool
		switch k {
		case "b":
			field = func(s *proto.Span) *bool { return &s.B }
		case "dim":
			field = func(s *proto.Span) *bool { return &s.Dim }
		case "i":
			field = func(s *proto.Span) *bool { return &s.I }
		case "u":
			field = func(s *proto.Span) *bool { return &s.U }
		case "st":
			field = func(s *proto.Span) *bool { return &s.St }
		case "blink":
			field = func(s *proto.Span) *bool { return &s.Blink }
		case "rev":
			field = func(s *proto.Span) *bool { return &s.Rev }
		default:
			return nil, fmt.Errorf("line.style: unknown attribute %q", k)
		}
		on, ok := v.(bool)
		if !ok {
			return nil, fmt.Errorf("line.style: %s must be true or false", k)
		}
		changes = append(changes, func(sp *proto.Span) { *field(sp) = on })
	}
	return func(sp *proto.Span) {
		for _, f := range changes {
			f(sp)
		}
	}, nil
}

// restyle applies change to the characters [start, start+length) of the spans, splitting them at
// the ends. Positions count characters (code points), not bytes or UTF-16 units.
func restyle(spans []proto.Span, change func(*proto.Span), start, length int) []proto.Span {
	out := make([]proto.Span, 0, len(spans)+2)
	push := func(sp proto.Span) {
		if sp.S == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].SameStyle(sp) {
			out[n-1].S += sp.S
			return
		}
		out = append(out, sp)
	}
	end := start + length
	if end < start { // overflow: to the end
		end = math.MaxInt
	}
	off := 0
	for _, sp := range spans {
		r := []rune(sp.S)
		lo, hi := max(start-off, 0), min(end-off, len(r))
		off += len(r)
		if lo >= hi {
			push(sp)
			continue
		}
		a, b, c := sp, sp, sp
		a.S, b.S, c.S = string(r[:lo]), string(r[lo:hi]), string(r[hi:])
		change(&b)
		push(a)
		push(b)
		push(c)
	}
	return out
}

func lineStyle(c Ctx, a Args) (any, error) {
	attrs, ok := a.at(0).(map[string]any)
	if !ok {
		return nil, errors.New("line.style(attrs, start, length): attrs must be a table of attributes")
	}
	change, err := styleChange(attrs)
	if err != nil {
		return nil, err
	}
	pos := func(i, def int, name string) (int, error) {
		if a.at(i) == nil {
			return def, nil
		}
		n, ok := a.at(i).(float64)
		if !ok || n != math.Trunc(n) || n < 0 {
			return 0, fmt.Errorf("line.style: %s must be a whole number, 0 or more", name)
		}
		return int(min(n, math.MaxInt32)), nil
	}
	start, err := pos(1, 0, "start")
	if err != nil {
		return nil, err
	}
	length, err := pos(2, math.MaxInt32, "length")
	if err != nil {
		return nil, err
	}
	noLine := errors.New("no current line (only inside a line trigger handler)")
	h := lineOf(c)
	if h == nil {
		return nil, noLine
	}
	s, ok := h.(LineStyler)
	if !ok {
		return nil, noLine
	}
	spans, ok := s.Spans()
	if !ok || !s.SetSpans(restyle(spans, change, start, length)) {
		return nil, noLine
	}
	return nil, nil
}
