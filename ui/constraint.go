// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Constraints (docs/design/16-standard-library.md 4.2): one grammar for every language, in
// Geyser's vocabulary. A constraint is a number (px) or a string:
//
//	"120px", "120" (px), "30%", "3c" (cells: characters of the head's font), sums and differences
//	("50%-10px", "100%-2c", "25% + 1c"), a leading minus measured from the far edge ("-20px": 20 px
//	before the far edge; for a width or height the element then ends 20 px before the parent's far
//	edge), "auto" and "Nfr" (ours: share the free space among box siblings).
//
// A leading negative percentage is Geyser's "the equivalent positive" (x = "-20%" is 80%, as is
// width = "-20%"), so it is rewritten to 100 plus the value. ParseConstraint returns the
// normalised Length, which ui.Solve then resolves per head: px in the GUI, cells in a terminal.

// ParseConstraint parses a constraint given as a number (px) or a string. Whitespace is ignored.
func ParseConstraint(v any) (Length, error) {
	switch x := v.(type) {
	case nil:
		return Length{}, nil
	case float64:
		return constraintNumber(x)
	case int:
		return constraintNumber(float64(x))
	case int64:
		return constraintNumber(float64(x))
	case string:
		s := strings.Join(strings.Fields(x), "")
		if s == "" {
			return Length{}, nil
		}
		l, err := ParseLength(s)
		if err != nil {
			return Length{}, fmt.Errorf("ui: bad constraint %q", x)
		}
		for i := range l.Terms {
			if l.Terms[i].Unit == "u" { // a bare number is px (Geyser), not CMCP's abstract unit
				l.Terms[i].Unit = "px"
			}
		}
		if l.FromEnd && len(l.Terms) > 0 && l.Terms[0].Unit == "%" {
			l.Terms[0].Val += 100
			l.FromEnd = false
		}
		return l, nil
	}
	return Length{}, fmt.Errorf("ui: a constraint is a number or a string, not %T", v)
}

func constraintNumber(f float64) (Length, error) {
	if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 2147483647 {
		return Length{}, fmt.Errorf("ui: bad constraint %v", f)
	}
	return Length{Terms: []Term{{Val: f, Unit: "px"}}, FromEnd: f < 0}, nil
}

// NormConstraint is ParseConstraint's result written back as a string ui.Layout takes ("" for
// none).
func NormConstraint(v any) (string, error) {
	l, err := ParseConstraint(v)
	if err != nil {
		return "", err
	}
	return l.String(), nil
}

// String writes a length in the form ParseLength reads.
func (l Length) String() string {
	switch {
	case l.Auto:
		return "auto"
	case l.Fr > 0:
		return fmtNum(l.Fr) + "fr"
	}
	var b strings.Builder
	for i, t := range l.Terms {
		v := t.Val
		switch {
		case v < 0:
			b.WriteByte('-')
			v = -v
		case i > 0:
			b.WriteByte('+')
		}
		b.WriteString(fmtNum(v))
		if t.Unit != "u" {
			b.WriteString(t.Unit)
		}
	}
	return b.String()
}

func fmtNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// Resolve evaluates the length along one axis: parent is the parent's size in px, cellPx the
// size of a cell on that axis in px. A far-edge (FromEnd) length is returned as the signed sum,
// for the caller to measure from the far edge. fr and auto resolve to 0.
func (l Length) Resolve(parent, cellPx float64) float64 {
	var px float64
	for _, t := range l.Terms {
		switch t.Unit {
		case "px", "u":
			px += t.Val
		case "c":
			px += t.Val * cellPx
		case "%":
			px += t.Val / 100 * parent
		}
	}
	return px
}
