// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"math"
	"strconv"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/ui/qss"
)

// The main window's borders (setBorderTop and friends) as Mudlet 5.1.2 takes them: any size the
// Profile Preferences offer, negative ones included, within +-1,000,000 px (Host::scmMaxBorderSize).
// The model keeps what was set; front ends reserve only the positive part (Borders).

const maxBorderSize = 1000000

func validBorderSize(v float64) bool { return v >= -maxBorderSize && v <= maxBorderSize }

// badBorderSize is badBorderSizeMessage ("%g" with 14 digits, as QString::arg(size, 0, 'g', 14)).
func badBorderSize(v float64, arg int) string {
	s := strconv.FormatFloat(v, 'g', 14, 64)
	switch {
	case math.IsInf(v, 1):
		s = "inf"
	case math.IsInf(v, -1):
		s = "-inf"
	case math.IsNaN(v):
		s = "nan"
	}
	return "border size " + s + " (argument #" + strconv.Itoa(arg) + ") is out of range, it must be between -1000000 and 1000000"
}

// setBorders is Host::setUserBorders: the new sizes, and a resize event when they changed.
func (m *Layer) setBorders(b [4]int, which ...int) {
	changed := false
	for _, i := range which {
		if m.ws.borders[i] != b[i] {
			m.ws.borders[i] = b[i]
			changed = true
		}
		m.ws.borderBy[i] = m.owner()
	}
	if changed {
		m.markDirty()
		m.raiseResize()
	}
}

func (m *Layer) installBorders() {
	border := func(fn string, i int) {
		m.fn(fn, func(L *glua.LState) int {
			v := numArg(L, fn, 1, "new size")
			if !validBorderSize(v) {
				return warn(L, false, "%s", badBorderSize(v, 1))
			}
			b := m.ws.borders
			b[i] = int(v)
			m.setBorders(b, i)
			return pushTrue(L)
		})
		get := "get" + fn[3:]
		m.fn(get, func(L *glua.LState) int {
			L.Push(glua.LNumber(m.ws.borders[i]))
			return 1
		})
	}
	border("setBorderTop", 0)
	border("setBorderRight", 1)
	border("setBorderBottom", 2)
	border("setBorderLeft", 3)
	names := [4][]string{{"new size"}, {"new height", "new width"}, {"new top size", "new width", "new bottom size"},
		{"new top size", "new right size", "new bottom size", "new left size"}}
	m.fn("setBorderSizes", func(L *glua.LState) int {
		n := min(L.GetTop(), 4)
		if n == 0 {
			return pushTrue(L)
		}
		// every type first: a bad type raises even after an out of range size
		var req [4]float64
		for i := range n {
			req[i] = numArg(L, "setBorderSizes", i+1, names[n-1][i])
		}
		var v [4]int
		for i := range n {
			if !validBorderSize(req[i]) {
				return warn(L, false, "%s", badBorderSize(req[i], i+1))
			}
			v[i] = int(req[i])
		}
		var b [4]int // top, right, bottom, left
		switch n {
		case 1:
			b = [4]int{v[0], v[0], v[0], v[0]}
		case 2:
			b = [4]int{v[0], v[1], v[0], v[1]}
		case 3:
			b = [4]int{v[0], v[1], v[2], v[1]}
		default:
			b = [4]int{v[0], v[1], v[2], v[3]}
		}
		m.setBorders(b, 0, 1, 2, 3)
		return pushTrue(L)
	})
	m.fn("getBorderSizes", func(L *glua.LState) int {
		t := L.NewTable()
		for i, k := range []string{"top", "right", "bottom", "left"} {
			t.RawSetString(k, glua.LNumber(m.ws.borders[i]))
		}
		L.Push(t)
		return 1
	})
	// setBorderColor(r, g, b): answers nothing, as Mudlet's does
	m.fn("setBorderColor", func(L *glua.LState) int {
		r := intArg(L, "setBorderColor", 1, "red")
		g := intArg(L, "setBorderColor", 2, "green")
		b := intArg(L, "setBorderColor", 3, "blue")
		clamp := func(v int) uint8 { return uint8(max(0, min(255, v))) }
		m.ws.borderCol = qss.Color{R: clamp(r), G: clamp(g), B: clamp(b), A: 255}
		m.markDirty()
		return 0
	})
	m.fn("getBorderColor", func(L *glua.LState) int {
		c := m.ws.borderCol
		for _, v := range []uint8{c.R, c.G, c.B} {
			L.Push(glua.LNumber(v))
		}
		return 3
	})
}
