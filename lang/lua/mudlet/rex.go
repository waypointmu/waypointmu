// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strconv"
	"strings"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/go-pcre"
)

// rex: lrexlib's rex_pcre2 interface (Mudlet loads it as rex) on go-pcre. Unmatched
// groups come back as false, as lrexlib returns them. Mudlet's own GUIUtils (cecho, decho, hecho)
// and DateTime use it.

const regexType = "rex_pcre2_regex"

// PCRE2 option bits as lrexlib's flags() reports them: int64, as ANCHORED does not fit a 32-bit int.
var rexFlags = map[string]int64{
	"CASELESS": 0x00000008, "MULTILINE": 0x00000400, "DOTALL": 0x00000020, "EXTENDED": 0x00000080,
	"DOLLAR_ENDONLY": 0x00000010, "UTF": 0x00080000, "UCP": 0x00020000, "ANCHORED": 0x80000000,
	"UNGREEDY": 0x00040000, "NOTBOL": 0x00000001, "NOTEOL": 0x00000002, "NOTEMPTY": 0x00000004,
}

type rexRegex struct {
	re    *pcre.Regexp
	names []string
}

func (m *Layer) installRex() {
	L := m.L
	mt := L.NewTypeMetatable(regexType)
	methods := L.NewTable()
	mt.RawSetString("__index", methods)
	mt.RawSetString("__tostring", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LString(regexType))
		return 1
	}))
	compile := func(L *glua.LState, v glua.LValue, cf int64) *rexRegex {
		if ud, ok := v.(*glua.LUserData); ok {
			if r, ok := ud.Value.(*rexRegex); ok {
				return r
			}
		}
		pat := glua.LVAsString(v)
		if _, ok := v.(glua.LString); !ok {
			if _, isNum := v.(glua.LNumber); !isNum {
				L.ArgError(1, "pattern string or regex expected")
			}
		}
		re, err := pcre.Compile(pat, pcre.Options{UTF: true, Caseless: cf&rexFlags["CASELESS"] != 0,
			Multiline: cf&rexFlags["MULTILINE"] != 0, DotAll: cf&rexFlags["DOTALL"] != 0,
			Extended: cf&rexFlags["EXTENDED"] != 0, DollarEndOnly: cf&rexFlags["DOLLAR_ENDONLY"] != 0,
			UCP: cf&rexFlags["UCP"] != 0})
		if err != nil {
			L.RaiseError("%s", err.Error())
		}
		return &rexRegex{re: re, names: re.CaptureNames()}
	}
	cfArg := func(L *glua.LState, i int) int64 {
		switch v := L.Get(i).(type) {
		case glua.LNumber:
			return int64(v)
		case glua.LString:
			f := int64(0)
			for _, c := range string(v) {
				switch c {
				case 'i':
					f |= rexFlags["CASELESS"]
				case 'm':
					f |= rexFlags["MULTILINE"]
				case 's':
					f |= rexFlags["DOTALL"]
				case 'x':
					f |= rexFlags["EXTENDED"]
				}
			}
			return f
		}
		return 0
	}
	newUD := func(L *glua.LState, r *rexRegex) *glua.LUserData {
		ud := L.NewUserData()
		ud.Value = r
		L.SetMetatable(ud, mt)
		return ud
	}
	self := func(L *glua.LState) *rexRegex {
		ud := L.CheckUserData(1)
		r, ok := ud.Value.(*rexRegex)
		if !ok {
			L.ArgError(1, "regex expected")
		}
		return r
	}
	// init converts lrexlib's 1-based, possibly negative start to a byte offset.
	initArg := func(L *glua.LState, i int, s string) int {
		n := L.OptInt(i, 1)
		if n < 0 {
			n = len(s) + n + 1
			if n < 1 {
				n = 1
			}
		}
		if n == 0 {
			n = 1
		}
		return n - 1
	}

	method := func(name string, f glua.LGFunction) { methods.RawSetString(name, L.NewFunction(f)) }
	// r:match(subj [, init]) -> captures, or the whole match when there are none
	matchFn := func(L *glua.LState, r *rexRegex, s string, init int) int {
		if init > len(s) {
			L.Push(glua.LNil)
			return 1
		}
		idx := r.re.Match(s, init, false)
		if idx == nil {
			L.Push(glua.LNil)
			return 1
		}
		return pushCaptures(L, s, idx, true)
	}
	findFn := func(L *glua.LState, r *rexRegex, s string, init int) int {
		if init > len(s) {
			L.Push(glua.LNil)
			return 1
		}
		idx := r.re.Match(s, init, false)
		if idx == nil {
			L.Push(glua.LNil)
			return 1
		}
		L.Push(glua.LNumber(idx[0] + 1))
		L.Push(glua.LNumber(idx[1]))
		return 2 + pushCaptures(L, s, idx, false)
	}
	method("match", func(L *glua.LState) int {
		r := self(L)
		s := L.CheckString(2)
		return matchFn(L, r, s, initArg(L, 3, s))
	})
	method("find", func(L *glua.LState) int {
		r := self(L)
		s := L.CheckString(2)
		return findFn(L, r, s, initArg(L, 3, s))
	})
	method("exec", func(L *glua.LState) int {
		r := self(L)
		s := L.CheckString(2)
		idx := r.re.Match(s, initArg(L, 3, s), false)
		if idx == nil {
			L.Push(glua.LNil)
			return 1
		}
		L.Push(glua.LNumber(idx[0] + 1))
		L.Push(glua.LNumber(idx[1]))
		t := L.NewTable()
		for g := 1; g < len(idx)/2; g++ {
			if idx[2*g] < 0 {
				t.Append(glua.LFalse)
				t.Append(glua.LFalse)
			} else {
				t.Append(glua.LNumber(idx[2*g] + 1))
				t.Append(glua.LNumber(idx[2*g+1]))
			}
		}
		L.Push(t)
		return 3
	})
	method("tfind", func(L *glua.LState) int {
		r := self(L)
		s := L.CheckString(2)
		idx := r.re.Match(s, initArg(L, 3, s), false)
		if idx == nil {
			L.Push(glua.LNil)
			return 1
		}
		L.Push(glua.LNumber(idx[0] + 1))
		L.Push(glua.LNumber(idx[1]))
		t := L.NewTable()
		for g := 1; g < len(idx)/2; g++ {
			v := glua.LValue(glua.LFalse)
			if idx[2*g] >= 0 {
				v = glua.LString(s[idx[2*g]:idx[2*g+1]])
			}
			t.RawSetInt(g, v)
			if g < len(r.names) && r.names[g] != "" {
				t.RawSetString(r.names[g], v)
			}
		}
		L.Push(t)
		return 3
	})

	rex := L.NewTable()
	set := func(name string, f glua.LGFunction) { rex.RawSetString(name, L.NewFunction(f)) }
	set("new", func(L *glua.LState) int {
		L.Push(newUD(L, compile(L, L.CheckAny(1), cfArg(L, 2))))
		return 1
	})
	set("match", func(L *glua.LState) int {
		s := L.CheckString(1)
		return matchFn(L, compile(L, L.CheckAny(2), cfArg(L, 4)), s, initArg(L, 3, s))
	})
	set("find", func(L *glua.LState) int {
		s := L.CheckString(1)
		return findFn(L, compile(L, L.CheckAny(2), cfArg(L, 4)), s, initArg(L, 3, s))
	})
	set("gmatch", func(L *glua.LState) int {
		s := L.CheckString(1)
		r := compile(L, L.CheckAny(2), cfArg(L, 3))
		pos, done := 0, false
		L.Push(L.NewFunction(func(L *glua.LState) int {
			for !done && pos <= len(s) {
				idx := r.re.Match(s, pos, false)
				if idx == nil {
					done = true
					break
				}
				if idx[1] == idx[0] {
					pos = idx[1] + 1
				} else {
					pos = idx[1]
				}
				return pushCaptures(L, s, idx, true)
			}
			L.Push(glua.LNil)
			return 1
		}))
		return 1
	})
	set("count", func(L *glua.LState) int {
		s := L.CheckString(1)
		r := compile(L, L.CheckAny(2), cfArg(L, 3))
		n := 0
		for pos := 0; pos <= len(s); {
			idx := r.re.Match(s, pos, false)
			if idx == nil {
				break
			}
			n++
			if idx[1] == idx[0] {
				pos = idx[1] + 1
			} else {
				pos = idx[1]
			}
		}
		L.Push(glua.LNumber(n))
		return 1
	})
	set("split", func(L *glua.LState) int {
		s := L.CheckString(1)
		r := compile(L, L.CheckAny(2), cfArg(L, 3))
		pos, done := 0, false
		L.Push(L.NewFunction(func(L *glua.LState) int {
			if done {
				L.Push(glua.LNil)
				return 1
			}
			search := pos
			for search <= len(s) {
				idx := r.re.Match(s, search, false)
				if idx == nil {
					break
				}
				if idx[1] == idx[0] && idx[0] == pos {
					// an empty separator where the piece would be empty: look further
					search = idx[0] + 1
					continue
				}
				piece := s[pos:idx[0]]
				pos = idx[1]
				L.Push(glua.LString(piece))
				n := len(idx) / 2
				if n == 1 {
					L.Push(glua.LString(s[idx[0]:idx[1]]))
					return 2
				}
				for g := 1; g < n; g++ {
					if idx[2*g] < 0 {
						L.Push(glua.LFalse)
					} else {
						L.Push(glua.LString(s[idx[2*g]:idx[2*g+1]]))
					}
				}
				return n
			}
			done = true
			L.Push(glua.LString(s[min(pos, len(s)):]))
			return 1
		}))
		return 1
	})
	set("gsub", func(L *glua.LState) int {
		s := L.CheckString(1)
		r := compile(L, L.CheckAny(2), cfArg(L, 5))
		repl := L.CheckAny(3)
		maxN := -1
		if v, ok := L.Get(4).(glua.LNumber); ok {
			maxN = int(v)
		}
		var out strings.Builder
		pos, matches, reps := 0, 0, 0
		for pos <= len(s) && (maxN < 0 || matches < maxN) {
			idx := r.re.Match(s, pos, false)
			if idx == nil {
				break
			}
			matches++
			out.WriteString(s[pos:idx[0]])
			whole := s[idx[0]:idx[1]]
			var rv glua.LValue = glua.LNil
			switch rp := repl.(type) {
			case glua.LString, glua.LNumber:
				rv = glua.LString(expandRepl(rp.String(), s, idx))
			case *glua.LTable:
				key := glua.LValue(glua.LString(whole))
				if len(idx) > 2 && idx[2] >= 0 {
					key = glua.LString(s[idx[2]:idx[3]])
				}
				rv = L.GetTable(rp, key)
			case *glua.LFunction:
				L.Push(rp)
				n := pushCaptures(L, s, idx, true)
				L.Call(n, 1)
				rv = L.Get(-1)
				L.Pop(1)
			default:
				L.ArgError(3, "string, table or function expected")
			}
			switch v := rv.(type) {
			case glua.LString:
				out.WriteString(string(v))
				reps++
			case glua.LNumber:
				out.WriteString(v.String())
				reps++
			default: // nil or false: keep the match
				out.WriteString(whole)
			}
			if idx[1] == idx[0] {
				if idx[0] < len(s) {
					out.WriteByte(s[idx[0]])
				}
				pos = idx[1] + 1
			} else {
				pos = idx[1]
			}
		}
		if pos < len(s) {
			out.WriteString(s[pos:])
		}
		L.Push(glua.LString(out.String()))
		L.Push(glua.LNumber(matches))
		L.Push(glua.LNumber(reps))
		return 3
	})
	set("flags", func(L *glua.LState) int {
		t := L.NewTable()
		for k, v := range rexFlags {
			t.RawSetString(k, glua.LNumber(v))
		}
		L.Push(t)
		return 1
	})
	set("version", func(L *glua.LState) int {
		L.Push(glua.LString("10.42 (go-pcre)"))
		return 1
	})
	rex.RawSetString("fullinfo", rex.RawGetString("flags"))
	m.env.RawSetString("rex", rex)
	m.env.RawSetString("rex_pcre", rex) // the older binding's name, as Mudlet binds it (#8599)
	if p, ok := m.env.RawGetString("package").(*glua.LTable); ok {
		if loaded, ok := p.RawGetString("loaded").(*glua.LTable); ok {
			loaded.RawSetString("rex_pcre2", rex)
			loaded.RawSetString("rex_pcre", rex)
		}
	}
}

// pushCaptures pushes the groups (false when a group did not take part), or the whole match when
// the pattern has none and whole is set; it returns how many it pushed.
func pushCaptures(L *glua.LState, s string, idx []int, whole bool) int {
	n := len(idx) / 2
	if n == 1 {
		if whole {
			L.Push(glua.LString(s[idx[0]:idx[1]]))
			return 1
		}
		return 0
	}
	for g := 1; g < n; g++ {
		if idx[2*g] < 0 {
			L.Push(glua.LFalse)
		} else {
			L.Push(glua.LString(s[idx[2*g]:idx[2*g+1]]))
		}
	}
	return n - 1
}

// expandRepl expands lrexlib's %0-%9 and %% in a replacement string.
func expandRepl(repl, s string, idx []int) string {
	var b strings.Builder
	for i := 0; i < len(repl); i++ {
		c := repl[i]
		if c != '%' || i+1 >= len(repl) {
			b.WriteByte(c)
			continue
		}
		i++
		d := repl[i]
		if d >= '0' && d <= '9' {
			g, _ := strconv.Atoi(string(d))
			if g == 0 || g == 1 && len(idx) == 2 {
				b.WriteString(s[idx[0]:idx[1]])
			} else if 2*g+1 < len(idx) && idx[2*g] >= 0 {
				b.WriteString(s[idx[2*g]:idx[2*g+1]])
			}
			continue
		}
		b.WriteByte(d)
	}
	return b.String()
}
