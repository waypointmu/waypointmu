// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// The mapper is not built yet (14, "The mapper"). A profile with no map still answers these as
// Mudlet does for one: the map colours are settings of the profile, getRooms is empty, getMapInfo
// lists the built-in info contributors, getPlayerRoom says no map is open. UIs (mudlet-base-ui,
// the tutorial) read them while building themselves and must not stop there.

type mapSettings struct {
	bg       [4]int // mBgColor_2 (black)
	fg       [3]int // mFgColor_2 (light gray)
	infoShow map[string]bool
}

func newMapSettings() mapSettings {
	return mapSettings{bg: [4]int{0, 0, 0, 255}, fg: [3]int{192, 192, 192}, infoShow: map[string]bool{"Short": true}}
}

// verifiedInt is TLuaInterpreter::getVerifiedInt: a number argument, else Mudlet's type error.
func verifiedInt(L *glua.LState, fn string, i int, what string) int {
	n, ok := L.Get(i).(glua.LNumber)
	if !ok {
		L.RaiseError("%s: bad argument #%d type (%s as number expected, got %s!)", fn, i, what, L.Get(i).Type().String())
	}
	return int(n)
}

func (m *Layer) installMapEmpty() {
	m.maps = newMapSettings()
	component := func(L *glua.LState, fn string, i int, what, name string) (int, bool) {
		v := verifiedInt(L, fn, i, what)
		if v < 0 || v > 255 {
			L.Push(glua.LNil)
			L.Push(glua.LString(fmt.Sprintf("%s value %d needs to be between 0-255", name, v)))
			return 0, false
		}
		return v, true
	}
	m.fn("getMapBackgroundColor", func(L *glua.LState) int {
		for _, c := range m.maps.bg {
			L.Push(glua.LNumber(c))
		}
		return 4
	})
	m.fn("setMapBackgroundColor", func(L *glua.LState) int {
		var c [4]int
		var ok bool
		for i, w := range [][2]string{{"red component", "red"}, {"green component", "green"}, {"blue component", "blue"}} {
			if c[i], ok = component(L, "setMapBackgroundColor", i+1, w[0], w[1]); !ok {
				return 2
			}
		}
		c[3] = 255
		if L.GetTop() > 3 {
			if c[3], ok = component(L, "setMapBackgroundColor", 4, "alpha", "alpha"); !ok {
				return 2
			}
		}
		m.maps.bg = c
		return pushTrue(L)
	})
	m.fn("getMapRoomExitsColor", func(L *glua.LState) int {
		for _, c := range m.maps.fg {
			L.Push(glua.LNumber(c))
		}
		return 3
	})
	m.fn("setMapRoomExitsColor", func(L *glua.LState) int {
		var c [3]int
		var ok bool
		for i, w := range [][2]string{{"red component", "red"}, {"green component", "green"}, {"blue component", "blue"}} {
			if c[i], ok = component(L, "setMapRoomExitsColor", i+1, w[0], w[1]); !ok {
				return 2
			}
		}
		m.maps.fg = c
		return pushTrue(L)
	})
	m.fn("getMapInfo", func(L *glua.LState) int {
		t := L.NewTable()
		for _, name := range []string{"Short", "Full"} {
			t.RawSetString(name, glua.LBool(m.maps.infoShow[name]))
		}
		L.Push(t)
		return 1
	})
	m.fn("getPlayerRoom", func(L *glua.LState) int {
		return warn(L, false, "you haven't opened a map yet")
	})
	m.fn("getRooms", func(L *glua.LState) int {
		L.Push(L.NewTable())
		return 1
	})
}
