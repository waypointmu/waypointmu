// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"bytes"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// Lua 5.1's pattern matching (lstrlib.c), for string.find, string.match, string.gmatch and
// string.gsub. gopher-lua v1.1.2's own matcher has no frontier pattern (%f[set]), which Mudlet's
// library uses (Geyser.Gauge reads its margins with it), and its gmatch iterator needs its state
// passed back. This is a direct port of the 5.1 matcher (match, classEnd, singlematch, ...) with
// the same results, captures and error messages. Install puts the four functions in a string table.

const (
	patMaxCaptures   = 32
	patCapUnfinished = -1
	patCapPosition   = -2
	patMaxDepth      = 5000 // recursion guard (Lua 5.1 relies on the C stack)
	patSpecials      = "^$*+?.([%-"
)

type patCapture struct{ init, len int }

type matchState struct {
	L       *glua.LState
	src     []byte
	pat     []byte
	level   int
	capture [patMaxCaptures]patCapture
	depth   int
}

func (ms *matchState) at(p int) byte {
	if p < len(ms.pat) {
		return ms.pat[p]
	}
	return 0
}

func (ms *matchState) srcAt(s int) byte {
	if s < len(ms.src) {
		return ms.src[s]
	}
	return 0
}

func patMatchClass(c int, cl byte) bool {
	var res bool
	lower := cl | 0x20
	switch lower {
	case 'a':
		res = c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
	case 'c':
		res = c < 32 || c == 127
	case 'd':
		res = c >= '0' && c <= '9'
	case 'l':
		res = c >= 'a' && c <= 'z'
	case 'p':
		res = c >= 33 && c <= 47 || c >= 58 && c <= 64 || c >= 91 && c <= 96 || c >= 123 && c <= 126
	case 's':
		res = c == ' ' || c >= '\t' && c <= '\r'
	case 'u':
		res = c >= 'A' && c <= 'Z'
	case 'w':
		res = c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
	case 'x':
		res = c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
	case 'z':
		res = c == 0
	default:
		return int(cl) == c
	}
	if cl >= 'A' && cl <= 'Z' {
		return !res
	}
	return res
}

func (ms *matchState) classEnd(p int) int {
	c := ms.at(p)
	p++
	switch c {
	case '%':
		if p >= len(ms.pat) {
			ms.L.RaiseError("malformed pattern (ends with '%%')")
		}
		return p + 1
	case '[':
		if ms.at(p) == '^' {
			p++
		}
		for { // look for a ']'
			if p >= len(ms.pat) {
				ms.L.RaiseError("malformed pattern (missing ']')")
			}
			c := ms.pat[p]
			p++
			if c == '%' && p < len(ms.pat) {
				p++ // skip escapes (e.g. '%]')
			}
			if ms.at(p) == ']' {
				break
			}
		}
		return p + 1
	}
	return p
}

// matchBracketClass: p is the '[', ec the ']' closing it.
func (ms *matchState) matchBracketClass(c int, p, ec int) bool {
	sig := true
	if ms.at(p+1) == '^' {
		sig = false
		p++
	}
	for p++; p < ec; p++ {
		switch {
		case ms.pat[p] == '%':
			p++
			if patMatchClass(c, ms.at(p)) {
				return sig
			}
		case ms.at(p+1) == '-' && p+2 < ec:
			p += 2
			if int(ms.pat[p-2]) <= c && c <= int(ms.pat[p]) {
				return sig
			}
		case int(ms.pat[p]) == c:
			return sig
		}
	}
	return !sig
}

func (ms *matchState) singleMatch(c int, p, ep int) bool {
	switch ms.pat[p] {
	case '.':
		return true
	case '%':
		return patMatchClass(c, ms.at(p+1))
	case '[':
		return ms.matchBracketClass(c, p, ep-1)
	}
	return int(ms.pat[p]) == c
}

func (ms *matchState) matchBalance(s, p int) int {
	if p+1 >= len(ms.pat) {
		ms.L.RaiseError("unbalanced pattern")
	}
	if s >= len(ms.src) || ms.src[s] != ms.pat[p] {
		return -1
	}
	b, e := ms.pat[p], ms.pat[p+1]
	cont := 1
	for s++; s < len(ms.src); s++ {
		switch ms.src[s] {
		case e:
			cont--
			if cont == 0 {
				return s + 1
			}
		case b:
			cont++
		}
	}
	return -1
}

func (ms *matchState) maxExpand(s, p, ep int) int {
	i := 0
	for s+i < len(ms.src) && ms.singleMatch(int(ms.src[s+i]), p, ep) {
		i++
	}
	for ; i >= 0; i-- {
		if res := ms.match(s+i, ep+1); res != -1 {
			return res
		}
	}
	return -1
}

func (ms *matchState) minExpand(s, p, ep int) int {
	for {
		if res := ms.match(s, ep+1); res != -1 {
			return res
		}
		if s < len(ms.src) && ms.singleMatch(int(ms.src[s]), p, ep) {
			s++
		} else {
			return -1
		}
	}
}

func (ms *matchState) startCapture(s, p, what int) int {
	level := ms.level
	if level >= patMaxCaptures {
		ms.L.RaiseError("too many captures")
	}
	ms.capture[level] = patCapture{s, what}
	ms.level = level + 1
	res := ms.match(s, p)
	if res == -1 {
		ms.level--
	}
	return res
}

func (ms *matchState) endCapture(s, p int) int {
	l := ms.captureToClose()
	ms.capture[l].len = s - ms.capture[l].init
	res := ms.match(s, p)
	if res == -1 {
		ms.capture[l].len = patCapUnfinished
	}
	return res
}

func (ms *matchState) captureToClose() int {
	for level := ms.level - 1; level >= 0; level-- {
		if ms.capture[level].len == patCapUnfinished {
			return level
		}
	}
	ms.L.RaiseError("invalid pattern capture")
	return 0
}

func (ms *matchState) checkCapture(l int) int {
	l -= '1'
	if l < 0 || l >= ms.level || ms.capture[l].len == patCapUnfinished {
		ms.L.RaiseError("invalid capture index")
	}
	return l
}

func (ms *matchState) matchCapture(s, l int) int {
	l = ms.checkCapture(l)
	n := ms.capture[l].len
	init := ms.capture[l].init
	if len(ms.src)-s >= n && bytes.Equal(ms.src[init:init+n], ms.src[s:s+n]) {
		return s + n
	}
	return -1
}

// match returns the end of the match of pattern p at s, or -1.
func (ms *matchState) match(s, p int) int {
	ms.depth++
	if ms.depth > patMaxDepth {
		ms.L.RaiseError("pattern too complex")
	}
	r := ms.doMatch(s, p)
	ms.depth--
	return r
}

func (ms *matchState) doMatch(s, p int) int {
	for {
		if p >= len(ms.pat) {
			return s
		}
		switch ms.pat[p] {
		case '(':
			if ms.at(p+1) == ')' {
				return ms.startCapture(s, p+2, patCapPosition)
			}
			return ms.startCapture(s, p+1, patCapUnfinished)
		case ')':
			return ms.endCapture(s, p+1)
		case '%':
			switch ms.at(p + 1) {
			case 'b':
				s = ms.matchBalance(s, p+2)
				if s == -1 {
					return -1
				}
				p += 4
				continue
			case 'f':
				p += 2
				if ms.at(p) != '[' {
					ms.L.RaiseError("missing '[' after '%%f' in pattern")
				}
				ep := ms.classEnd(p)
				var prev byte
				if s > 0 {
					prev = ms.src[s-1]
				}
				if ms.matchBracketClass(int(prev), p, ep-1) || !ms.matchBracketClass(int(ms.srcAt(s)), p, ep-1) {
					return -1
				}
				p = ep
				continue
			default:
				if d := ms.at(p + 1); d >= '0' && d <= '9' {
					s = ms.matchCapture(s, int(d))
					if s == -1 {
						return -1
					}
					p += 2
					continue
				}
			}
		case '$':
			if p+1 == len(ms.pat) {
				if s == len(ms.src) {
					return s
				}
				return -1
			}
		}
		// default: a single character class, maybe with a repetition
		ep := ms.classEnd(p)
		m := s < len(ms.src) && ms.singleMatch(int(ms.src[s]), p, ep)
		switch ms.at(ep) {
		case '?':
			if m {
				if res := ms.match(s+1, ep+1); res != -1 {
					return res
				}
			}
			p = ep + 1
			continue
		case '*':
			return ms.maxExpand(s, p, ep)
		case '+':
			if m {
				return ms.maxExpand(s+1, p, ep)
			}
			return -1
		case '-':
			return ms.minExpand(s, p, ep)
		}
		if !m {
			return -1
		}
		s++
		p = ep
	}
}

func (ms *matchState) oneCapture(i, s, e int) glua.LValue {
	if i >= ms.level {
		if i == 0 {
			return glua.LString(ms.src[s:e])
		}
		ms.L.RaiseError("invalid capture index")
	}
	c := ms.capture[i]
	switch c.len {
	case patCapUnfinished:
		ms.L.RaiseError("unfinished capture")
	case patCapPosition:
		return glua.LNumber(c.init + 1)
	}
	return glua.LString(ms.src[c.init : c.init+c.len])
}

// pushCaptures pushes the captures (or the whole match s..e when there are none and s >= 0).
func (ms *matchState) pushCaptures(s, e int) int {
	n := ms.level
	if n == 0 && s >= 0 {
		n = 1
	}
	for i := 0; i < n; i++ {
		ms.L.Push(ms.oneCapture(i, s, e))
	}
	return n
}

func posRelat(pos, n int) int {
	if pos < 0 {
		pos += n + 1
	}
	if pos < 0 {
		return 0
	}
	return pos
}

func strFindAux(L *glua.LState, find bool) int {
	s := []byte(L.CheckString(1))
	p := L.CheckString(2)
	init := posRelat(L.OptInt(3, 1), len(s)) - 1
	if init < 0 {
		init = 0
	} else if init > len(s) {
		init = len(s)
	}
	if find && (glua.LVAsBool(L.Get(4)) || !bytes.ContainsAny([]byte(p), patSpecials)) {
		if i := bytes.Index(s[init:], []byte(p)); i >= 0 {
			L.Push(glua.LNumber(init + i + 1))
			L.Push(glua.LNumber(init + i + len(p)))
			return 2
		}
		L.Push(glua.LNil)
		return 1
	}
	pat := []byte(p)
	anchor := len(pat) > 0 && pat[0] == '^'
	if anchor {
		pat = pat[1:]
	}
	ms := &matchState{L: L, src: s, pat: pat}
	for s1 := init; ; s1++ {
		ms.level = 0
		if res := ms.match(s1, 0); res != -1 {
			if find {
				L.Push(glua.LNumber(s1 + 1))
				L.Push(glua.LNumber(res))
				return ms.pushCaptures(-1, 0) + 2
			}
			return ms.pushCaptures(s1, res)
		}
		if s1 >= len(s) || anchor {
			break
		}
	}
	L.Push(glua.LNil)
	return 1
}

func strFind(L *glua.LState) int  { return strFindAux(L, true) }
func strMatch(L *glua.LState) int { return strFindAux(L, false) }

func strGmatch(L *glua.LState) int {
	s := []byte(L.CheckString(1))
	p := []byte(L.CheckString(2))
	pos := 0
	L.Push(L.NewFunction(func(L *glua.LState) int {
		ms := &matchState{L: L, src: s, pat: p}
		for src := pos; src <= len(s); src++ {
			ms.level = 0
			if e := ms.match(src, 0); e != -1 {
				pos = e
				if e == src {
					pos++ // an empty match: go on at least one position
				}
				return ms.pushCaptures(src, e)
			}
		}
		pos = len(s) + 1
		return 0
	}))
	return 1
}

func (ms *matchState) addS(b *bytes.Buffer, s, e int, repl string) {
	for i := 0; i < len(repl); i++ {
		c := repl[i]
		if c != '%' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(repl) {
			break
		}
		c = repl[i]
		switch {
		case c < '0' || c > '9':
			b.WriteByte(c)
		case c == '0':
			b.Write(ms.src[s:e])
		default:
			b.WriteString(ms.oneCapture(int(c-'1'), s, e).String())
		}
	}
}

func (ms *matchState) addValue(b *bytes.Buffer, s, e int, repl glua.LValue) {
	L := ms.L
	var v glua.LValue
	switch r := repl.(type) {
	case glua.LNumber, glua.LString:
		ms.addS(b, s, e, r.String())
		return
	case *glua.LTable:
		v = L.GetTable(r, ms.oneCapture(0, s, e))
	case *glua.LFunction:
		top := L.GetTop()
		L.Push(r)
		n := ms.pushCaptures(s, e)
		L.Call(n, 1)
		v = L.Get(-1)
		L.SetTop(top)
	}
	switch x := v.(type) {
	case glua.LString:
		b.WriteString(string(x))
	case glua.LNumber:
		b.WriteString(x.String())
	default:
		if !glua.LVAsBool(v) {
			b.Write(ms.src[s:e]) // keep the original text
			return
		}
		L.RaiseError("invalid replacement value (a %s)", v.Type().String())
	}
}

func strGsub(L *glua.LState) int {
	src := []byte(L.CheckString(1))
	pat := []byte(L.CheckString(2))
	repl := L.Get(3)
	switch repl.Type() {
	case glua.LTNumber, glua.LTString, glua.LTFunction, glua.LTTable:
	default:
		L.ArgError(3, "string/function/table expected")
	}
	maxS := L.OptInt(4, len(src)+1)
	anchor := len(pat) > 0 && pat[0] == '^'
	if anchor {
		pat = pat[1:]
	}
	ms := &matchState{L: L, src: src, pat: pat}
	var b bytes.Buffer
	n := 0
	s := 0
	for n < maxS {
		ms.level = 0
		e := ms.match(s, 0)
		if e != -1 {
			n++
			ms.addValue(&b, s, e, repl)
		}
		switch {
		case e != -1 && e > s:
			s = e
		case s < len(src):
			b.WriteByte(src[s])
			s++
		default:
			goto done
		}
		if anchor {
			break
		}
	}
done:
	b.Write(src[s:])
	L.Push(glua.LString(b.String()))
	L.Push(glua.LNumber(n))
	return 2
}

// InstallLua51Patterns replaces find, match, gmatch and gsub in the string table st with Lua 5.1's
// matcher (see the top of this file).
func InstallLua51Patterns(L *glua.LState, st *glua.LTable) {
	st.RawSetString("find", L.NewFunction(strFind))
	st.RawSetString("match", L.NewFunction(strMatch))
	st.RawSetString("gmatch", L.NewFunction(strGmatch))
	st.RawSetString("gsub", L.NewFunction(strGsub))
}
