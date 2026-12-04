// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"unicode"
	"unicode/utf8"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
)

// utf8: luautf8 (Mudlet's "lua-utf8" module). Its pattern functions (find, match, gmatch, gsub)
// are lang/lua's Lua 5.1 matcher over characters: positions count characters and the classes are
// Unicode's, as luautf8's.
func (m *Layer) installUTF8() {
	L := m.L
	u := L.NewTable()
	set := func(name string, f glua.LGFunction) { u.RawSetString(name, L.NewFunction(f)) }
	runes := func(L *glua.LState, i int) []rune { return []rune(L.CheckString(i)) }
	// pos converts a 1-based, possibly negative character index.
	pos := func(i, n int) int {
		if i < 0 {
			i = n + i + 1
		}
		return i
	}
	set("len", func(L *glua.LState) int {
		s := L.CheckString(1)
		if !utf8.ValidString(s) {
			L.Push(glua.LNil)
			return 1
		}
		r := []rune(s)
		i := max(pos(L.OptInt(2, 1), len(r)), 1)
		j := min(pos(L.OptInt(3, -1), len(r)), len(r))
		L.Push(glua.LNumber(max(j-i+1, 0)))
		return 1
	})
	set("sub", func(L *glua.LState) int {
		// characters as luautf8 steps over them: each starts at a byte that is not a
		// continuation byte, so the bytes come back as they were, valid UTF-8 or not
		str := L.CheckString(1)
		starts := charStarts(str)
		n := len(starts)
		i := max(pos(L.OptInt(2, 1), n), 1)
		j := min(pos(L.OptInt(3, -1), n), n)
		if i > j {
			L.Push(glua.LString(""))
			return 1
		}
		end := len(str)
		if j < n {
			end = starts[j]
		}
		L.Push(glua.LString(str[starts[i-1]:end]))
		return 1
	})
	set("char", func(L *glua.LState) int {
		var b strings.Builder
		for i := 1; i <= L.GetTop(); i++ {
			b.WriteRune(rune(L.CheckInt(i)))
		}
		L.Push(glua.LString(b.String()))
		return 1
	})
	cp := func(L *glua.LState) int {
		r := runes(L, 1)
		i := pos(L.OptInt(2, 1), len(r))
		j := pos(L.OptInt(3, i), len(r))
		n := 0
		for k := max(i, 1); k <= min(j, len(r)); k++ {
			L.Push(glua.LNumber(r[k-1]))
			n++
		}
		return n
	}
	set("codepoint", cp)
	set("byte", cp)
	set("upper", func(L *glua.LState) int { L.Push(glua.LString(strings.ToUpper(L.CheckString(1)))); return 1 })
	set("lower", func(L *glua.LState) int { L.Push(glua.LString(strings.ToLower(L.CheckString(1)))); return 1 })
	set("title", func(L *glua.LState) int {
		r := runes(L, 1)
		if len(r) > 0 {
			r[0] = unicode.ToTitle(r[0])
		}
		L.Push(glua.LString(string(r)))
		return 1
	})
	set("reverse", func(L *glua.LState) int {
		r := runes(L, 1)
		for a, b := 0, len(r)-1; a < b; a, b = a+1, b-1 {
			r[a], r[b] = r[b], r[a]
		}
		L.Push(glua.LString(string(r)))
		return 1
	})
	set("offset", func(L *glua.LState) int {
		s := L.CheckString(1)
		n := L.CheckInt(2)
		r := []rune(s)
		k := pos(n, len(r))
		if k < 1 || k > len(r)+1 {
			L.Push(glua.LNil)
			return 1
		}
		L.Push(glua.LNumber(len(string(r[:k-1])) + 1))
		return 1
	})
	set("codes", func(L *glua.LState) int {
		s := L.CheckString(1)
		i := 0
		L.Push(L.NewFunction(func(L *glua.LState) int {
			if i >= len(s) {
				L.Push(glua.LNil)
				return 1
			}
			r, w := utf8.DecodeRuneInString(s[i:])
			L.Push(glua.LNumber(i + 1))
			L.Push(glua.LNumber(r))
			i += w
			return 2
		}))
		return 1
	})
	set("isvalid", func(L *glua.LState) int { L.Push(glua.LBool(utf8.ValidString(L.CheckString(1)))); return 1 })
	set("width", func(L *glua.LState) int {
		n := 0
		for _, r := range L.CheckString(1) {
			n++
			if r >= 0x1100 && unicode.Is(unicode.Han, r) {
				n++
			}
		}
		L.Push(glua.LNumber(n))
		return 1
	})
	u.RawSetString("charpattern", glua.LString("[\x00-\x7F\xC2-\xFD][\x80-\xBF]*"))
	if st, ok := m.env.RawGetString("string").(*glua.LTable); ok {
		for _, k := range []string{"format", "rep"} {
			u.RawSetString(k, st.RawGetString(k))
		}
	}
	lua.InstallUTF8Patterns(L, u)
	m.env.RawSetString("utf8", u)
	if p, ok := m.env.RawGetString("package").(*glua.LTable); ok {
		if loaded, ok := p.RawGetString("loaded").(*glua.LTable); ok {
			loaded.RawSetString("utf8", u)
			loaded.RawSetString("lua-utf8", u)
		}
	}
}

// charStarts are the byte offsets where luautf8 sees a character start: the first byte, and every
// byte that is not a continuation byte (10xxxxxx), so stray continuation bytes fold into the
// character before them.
func charStarts(s string) []int {
	out := make([]int, 0, len(s))
	for i := 0; i < len(s); i++ {
		if i == 0 || s[i]&0xC0 != 0x80 {
			out = append(out, i)
		}
	}
	return out
}
