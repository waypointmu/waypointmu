// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import glua "github.com/itsnotyoutoday/gopher-lua"

// getCustomEnvColorTable (TLuaInterpreter::getCustomEnvColorTable): the map's custom environment
// colours. A new Mudlet profile's map starts with environments 257 to 272 as the profile's 16
// ANSI colours (TMap's order: red to light grey, black, then the bright ones and grey); the mapper
// is not built yet, so the table is those 16 from the console palette (ansi16), which is the same
// set a fresh Mudlet profile has, and no environment a script could have added.
var envANSI = [16]int{1, 2, 3, 4, 5, 6, 7, 0, 9, 10, 11, 12, 13, 14, 15, 8}

func (m *Layer) installEnvColors() {
	m.fn("getCustomEnvColorTable", func(L *glua.LState) int {
		t := L.CreateTable(0, len(envANSI))
		for i, n := range envANSI {
			c := ansi16[n]
			e := L.CreateTable(4, 0)
			for _, v := range []uint8{c[0], c[1], c[2], 255} {
				e.Append(glua.LNumber(v))
			}
			t.RawSetInt(257+i, e)
		}
		L.Push(t)
		return 1
	})
}
