// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// luastd.go adds to Lua's standard libraries what JavaScript has built in: the utf8 library of
// Lua 5.3 (with sub, upper, lower and reverse, which count characters), string.split, string.trim
// and table.deepcopy. They are pure functions.

import (
	"strings"
	"unicode"
	"unicode/utf8"

	glua "github.com/waypointmu/gopher-lua"
)

const (
	utf8Pattern    = "[%z\x01-\x7f\xc2-\xfd][\x80-\xbf]*"
	maxListed      = 200_000 // results of split and utf8.codepoint
	maxCopyDepth   = 200
	maxCopyEntries = 500_000
)

// pos turns a Lua position (negative: from the end) into one from the start.
func pos(i, n int) int {
	if i < 0 {
		return max(n+i+1, 0)
	}
	return i
}

func cont(s string, i int) bool { return i < len(s) && s[i]&0xc0 == 0x80 }

func addStdlib(L *glua.LState, str, table *glua.LTable) *glua.LTable {
	set := func(t *glua.LTable, name string, f glua.LGFunction) { t.RawSetString(name, L.NewFunction(f)) }

	set(str, "split", func(L *glua.LState) int {
		s, sep := L.CheckString(1), L.OptString(2, " ")
		out := L.NewTable()
		if L.OptBool(3, false) { // sep is a Lua pattern
			find := str.RawGetString("find")
			from := 1
			for sep != "" && from <= len(s)+1 {
				L.Push(find)
				L.Push(glua.LString(s))
				L.Push(glua.LString(sep))
				L.Push(glua.LNumber(from))
				L.Call(3, 2)
				a, z := L.Get(-2), L.Get(-1)
				L.Pop(2)
				if a == glua.LNil {
					break
				}
				first, last := int(glua.LVAsNumber(a)), int(glua.LVAsNumber(z))
				if last < first {
					L.ArgError(2, "the pattern matches empty text")
				}
				if out.Len() >= maxListed {
					L.RaiseError("string.split: over %d parts", maxListed)
				}
				out.Append(glua.LString(s[from-1 : first-1]))
				from = last + 1
			}
			if sep != "" {
				out.Append(glua.LString(s[from-1:]))
				L.Push(out)
				return 1
			}
		}
		if strings.Count(s, sep) >= maxListed {
			L.RaiseError("string.split: over %d parts", maxListed)
		}
		for _, p := range strings.Split(s, sep) { // an empty sep gives the characters
			out.Append(glua.LString(p))
		}
		L.Push(out)
		return 1
	})
	set(str, "trim", func(L *glua.LState) int {
		L.Push(glua.LString(strings.Trim(L.CheckString(1), " \t\n\v\f\r")))
		return 1
	})

	set(table, "deepcopy", func(L *glua.LState) int {
		made, entries := map[*glua.LTable]*glua.LTable{}, 0
		var dup func(v glua.LValue, depth int) glua.LValue
		dup = func(v glua.LValue, depth int) glua.LValue {
			t, ok := v.(*glua.LTable)
			if !ok {
				return v
			}
			if c, ok := made[t]; ok {
				return c // shared and cyclic tables stay so
			}
			if depth > maxCopyDepth {
				L.RaiseError("table.deepcopy: nested over %d deep", maxCopyDepth)
			}
			c := L.NewTable()
			made[t] = c
			for k, e := t.Next(glua.LNil); k != glua.LNil; k, e = t.Next(k) { // Next keeps the order of the keys
				if entries++; entries > maxCopyEntries {
					L.RaiseError("table.deepcopy: over %d entries", maxCopyEntries)
				}
				c.RawSet(k, dup(e, depth+1)) // keys are not copied
			}
			c.Metatable = t.Metatable
			return c
		}
		L.Push(dup(L.CheckAny(1), 0))
		return 1
	})

	u := L.NewTable()
	u.RawSetString("charpattern", glua.LString(utf8Pattern))
	valid := func(L *glua.LState, n int) string {
		s := L.CheckString(n)
		if !utf8.ValidString(s) {
			L.ArgError(n, "invalid UTF-8")
		}
		return s
	}
	set(u, "char", func(L *glua.LState) int {
		var b strings.Builder
		for i := 1; i <= L.GetTop(); i++ {
			c := L.CheckInt64(i)
			if c < 0 || c > unicode.MaxRune || !utf8.ValidRune(rune(c)) {
				L.ArgError(i, "value out of range")
			}
			b.WriteRune(rune(c))
		}
		L.Push(glua.LString(b.String()))
		return 1
	})
	// len(s, i, j): the characters that start between bytes i and j; nil and the place of bad bytes.
	set(u, "len", func(L *glua.LState) int {
		s := L.CheckString(1)
		i, j := pos(L.OptInt(2, 1), len(s)), pos(L.OptInt(3, -1), len(s))
		if i < 1 || i > len(s)+1 || j > len(s) {
			L.ArgError(2, "position out of range")
		}
		n := 0
		for k := i - 1; k < j; n++ {
			r, size := utf8.DecodeRuneInString(s[k:])
			if r == utf8.RuneError && size <= 1 {
				L.Push(glua.LNil)
				L.Push(glua.LNumber(k + 1))
				return 2
			}
			k += size
		}
		L.Push(glua.LNumber(n))
		return 1
	})
	set(u, "codepoint", func(L *glua.LState) int {
		s := L.CheckString(1)
		i := pos(L.OptInt(2, 1), len(s))
		j := pos(L.OptInt(3, i), len(s))
		if i < 1 || j > len(s) {
			L.ArgError(2, "out of range")
		}
		n := 0
		for k := i - 1; k < j; n++ {
			r, size := utf8.DecodeRuneInString(s[k:])
			if r == utf8.RuneError && size <= 1 {
				L.RaiseError("invalid UTF-8 code")
			}
			if n >= 4096 {
				L.RaiseError("utf8.codepoint: too many results")
			}
			L.Push(glua.LNumber(r))
			k += size
		}
		return n
	})
	// offset(s, n, i): the byte where the n-th character from byte i starts.
	set(u, "offset", func(L *glua.LState) int {
		s := L.CheckString(1)
		n := L.CheckInt(2)
		def := 1
		if n < 0 {
			def = len(s) + 1
		}
		i := pos(L.OptInt(3, def), len(s))
		if i < 1 || i > len(s)+1 {
			L.ArgError(3, "position out of range")
		}
		k := i - 1
		if n == 0 {
			for k > 0 && cont(s, k) {
				k--
			}
			L.Push(glua.LNumber(k + 1))
			return 1
		}
		if cont(s, k) {
			L.RaiseError("initial position is a continuation byte")
		}
		if n < 0 {
			for n < 0 && k > 0 {
				for k--; k > 0 && cont(s, k); k-- {
				}
				n++
			}
		} else {
			for n--; n > 0 && k < len(s); n-- {
				for k++; cont(s, k); k++ {
				}
			}
		}
		if n != 0 {
			L.Push(glua.LNil)
			return 1
		}
		L.Push(glua.LNumber(k + 1))
		return 1
	})
	// for p, c in utf8.codes(s): the byte and code point of each character.
	set(u, "codes", func(L *glua.LState) int {
		s, k := valid(L, 1), 0
		L.Push(L.NewFunction(func(L *glua.LState) int {
			if k >= len(s) {
				return 0
			}
			r, size := utf8.DecodeRuneInString(s[k:])
			L.Push(glua.LNumber(k + 1))
			L.Push(glua.LNumber(r))
			k += size
			return 2
		}))
		return 1
	})
	// sub(s, i, j) as string.sub, counting characters.
	set(u, "sub", func(L *glua.LState) int {
		s := L.CheckString(1)
		n := utf8.RuneCountInString(s)
		i, j := max(pos(L.CheckInt(2), n), 1), min(pos(L.OptInt(3, -1), n), n)
		start, end, c := len(s), len(s), 0
		for k := range s {
			if c++; c == i {
				start = k
			}
			if c == j+1 {
				end = k
				break
			}
		}
		if i > j {
			start, end = 0, 0
		}
		L.Push(glua.LString(s[start:end]))
		return 1
	})
	for name, f := range map[string]func(string) string{"upper": strings.ToUpper, "lower": strings.ToLower, "reverse": func(s string) string {
		r := []rune(s)
		for a, b := 0, len(r)-1; a < b; a, b = a+1, b-1 {
			r[a], r[b] = r[b], r[a]
		}
		return string(r)
	}} {
		set(u, name, func(L *glua.LState) int {
			L.Push(glua.LString(f(valid(L, 1))))
			return 1
		})
	}
	return u
}
