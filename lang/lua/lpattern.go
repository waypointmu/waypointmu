// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// Lua 5.1's pattern matching (lstrlib.c), for string.find, string.match, string.gmatch and
// string.gsub. gopher-lua v1.1.2's own matcher has no frontier pattern (%f[set]), which Mudlet's
// library uses (Geyser.Gauge reads its margins with it), and its gmatch iterator needs its state
// passed back. This is a direct port of the 5.1 matcher (match, classEnd, singlematch, ...) with
// the same results, captures and error messages. Install puts the four functions in a string table.
//
// The matcher is generic over its unit: bytes for the string library, characters (runes) for
// lua-utf8's find, match, gmatch and gsub (InstallUTF8Patterns), where positions count characters,
// "." is one character, ranges compare code points and the classes (%a, %l, %d, ...) are
// Unicode's, as luautf8 does. Captured text is always cut from the original string, so bytes that
// are not valid UTF-8 come back unchanged.

const (
	patMaxCaptures   = 32
	patCapUnfinished = -1
	patCapPosition   = -2
	patMaxDepth      = 5000 // recursion guard (Lua 5.1 relies on the C stack)
	patSpecials      = "^$*+?.([%-"
)

type patUnit interface{ byte | rune }

type patCapture struct{ init, len int }

type matchState[T patUnit] struct {
	L       *glua.LState
	src     []T
	pat     []T
	str     string // the subject
	off     []int  // rune mode: byte offset of each unit, plus len(str); nil in byte mode
	uni     bool   // Unicode classes (rune mode)
	level   int
	capture [patMaxCaptures]patCapture
	depth   int
}

// sub is the subject's text from unit a to unit b.
func (ms *matchState[T]) sub(a, b int) string {
	if ms.off == nil {
		return ms.str[a:b]
	}
	return ms.str[ms.off[a]:ms.off[b]]
}

func (ms *matchState[T]) at(p int) T {
	if p < len(ms.pat) {
		return ms.pat[p]
	}
	return 0
}

func (ms *matchState[T]) srcAt(s int) T {
	if s < len(ms.src) {
		return ms.src[s]
	}
	return 0
}

// patMatchClass: does c belong to class %cl? With uni, characters past ASCII use Unicode's
// categories (luautf8's tables).
func patMatchClass(c int, cl int, uni bool) bool {
	if cl > 0x7f {
		return cl == c
	}
	var res bool
	lower := cl | 0x20
	if uni && c > 0x7f {
		r := rune(c)
		switch lower {
		case 'a':
			res = unicode.IsLetter(r)
		case 'c':
			res = unicode.IsControl(r)
		case 'd':
			res = unicode.Is(unicode.Nd, r)
		case 'l':
			res = unicode.IsLower(r)
		case 'p':
			res = unicode.IsPunct(r)
		case 's':
			res = unicode.IsSpace(r)
		case 'u':
			res = unicode.IsUpper(r)
		case 'w':
			res = unicode.IsLetter(r) || unicode.IsDigit(r)
		case 'x', 'z':
			res = false
		default:
			return cl == c
		}
	} else {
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
			return cl == c
		}
	}
	if cl >= 'A' && cl <= 'Z' {
		return !res
	}
	return res
}

func (ms *matchState[T]) classEnd(p int) int {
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
func (ms *matchState[T]) matchBracketClass(c int, p, ec int) bool {
	sig := true
	if ms.at(p+1) == '^' {
		sig = false
		p++
	}
	for p++; p < ec; p++ {
		switch {
		case ms.pat[p] == '%':
			p++
			if patMatchClass(c, int(ms.at(p)), ms.uni) {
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

func (ms *matchState[T]) singleMatch(c int, p, ep int) bool {
	switch ms.pat[p] {
	case '.':
		return true
	case '%':
		return patMatchClass(c, int(ms.at(p+1)), ms.uni)
	case '[':
		return ms.matchBracketClass(c, p, ep-1)
	}
	return int(ms.pat[p]) == c
}

func (ms *matchState[T]) matchBalance(s, p int) int {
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

func (ms *matchState[T]) maxExpand(s, p, ep int) int {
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

func (ms *matchState[T]) minExpand(s, p, ep int) int {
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

func (ms *matchState[T]) startCapture(s, p, what int) int {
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

func (ms *matchState[T]) endCapture(s, p int) int {
	l := ms.captureToClose()
	ms.capture[l].len = s - ms.capture[l].init
	res := ms.match(s, p)
	if res == -1 {
		ms.capture[l].len = patCapUnfinished
	}
	return res
}

func (ms *matchState[T]) captureToClose() int {
	for level := ms.level - 1; level >= 0; level-- {
		if ms.capture[level].len == patCapUnfinished {
			return level
		}
	}
	ms.L.RaiseError("invalid pattern capture")
	return 0
}

func (ms *matchState[T]) checkCapture(l int) int {
	l -= '1'
	if l < 0 || l >= ms.level || ms.capture[l].len == patCapUnfinished {
		ms.L.RaiseError("invalid capture index")
	}
	return l
}

func (ms *matchState[T]) matchCapture(s, l int) int {
	l = ms.checkCapture(l)
	n := ms.capture[l].len
	init := ms.capture[l].init
	if len(ms.src)-s >= n && slices.Equal(ms.src[init:init+n], ms.src[s:s+n]) {
		return s + n
	}
	return -1
}

// match returns the end of the match of pattern p at s, or -1.
func (ms *matchState[T]) match(s, p int) int {
	ms.depth++
	if ms.depth > patMaxDepth {
		ms.L.RaiseError("pattern too complex")
	}
	r := ms.doMatch(s, p)
	ms.depth--
	return r
}

func (ms *matchState[T]) doMatch(s, p int) int {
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
				var prev T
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

func (ms *matchState[T]) oneCapture(i, s, e int) glua.LValue {
	if i >= ms.level {
		if i == 0 {
			return glua.LString(ms.sub(s, e))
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
	return glua.LString(ms.sub(c.init, c.init+c.len))
}

// pushCaptures pushes the captures (or the whole match s..e when there are none and s >= 0).
func (ms *matchState[T]) pushCaptures(s, e int) int {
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

// patText is a string split into units: bytes, or runes with their byte offsets.
type patText[T patUnit] struct {
	u   []T
	off []int
}

func splitBytes(s string) patText[byte] { return patText[byte]{u: []byte(s)} }

func splitRunes(s string) patText[rune] {
	n := utf8.RuneCountInString(s)
	u := make([]rune, 0, n)
	off := make([]int, 0, n+1)
	for i, r := range s {
		u = append(u, r)
		off = append(off, i)
	}
	off = append(off, len(s))
	return patText[rune]{u: u, off: off}
}

// patLib is the four functions over one unit.
type patLib[T patUnit] struct {
	split func(string) patText[T]
	uni   bool
}

func (lib patLib[T]) state(L *glua.LState, s string, src patText[T], pat []T) *matchState[T] {
	return &matchState[T]{L: L, src: src.u, off: src.off, str: s, pat: pat, uni: lib.uni}
}

func patIndex[T patUnit](s, p []T) int {
	if len(p) == 0 {
		return 0
	}
	for i := 0; i+len(p) <= len(s); i++ {
		if s[i] == p[0] && slices.Equal(s[i:i+len(p)], p) {
			return i
		}
	}
	return -1
}

func (lib patLib[T]) findAux(L *glua.LState, find bool) int {
	str := L.CheckString(1)
	p := L.CheckString(2)
	src := lib.split(str)
	n := len(src.u)
	init := posRelat(L.OptInt(3, 1), n) - 1
	if init < 0 {
		init = 0
	} else if init > n {
		init = n
	}
	if find && (glua.LVAsBool(L.Get(4)) || !strings.ContainsAny(p, patSpecials)) {
		var i int
		var plen int
		if src.off == nil {
			i, plen = strings.Index(str[init:], p), len(p)
		} else {
			pu := lib.split(p).u
			i, plen = patIndex(src.u[init:], pu), len(pu)
		}
		if i >= 0 {
			L.Push(glua.LNumber(init + i + 1))
			L.Push(glua.LNumber(init + i + plen))
			return 2
		}
		L.Push(glua.LNil)
		return 1
	}
	pat := lib.split(p).u
	anchor := len(pat) > 0 && pat[0] == '^'
	if anchor {
		pat = pat[1:]
	}
	ms := lib.state(L, str, src, pat)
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
		if s1 >= n || anchor {
			break
		}
	}
	L.Push(glua.LNil)
	return 1
}

func (lib patLib[T]) find(L *glua.LState) int  { return lib.findAux(L, true) }
func (lib patLib[T]) match(L *glua.LState) int { return lib.findAux(L, false) }

func (lib patLib[T]) gmatch(L *glua.LState) int {
	str := L.CheckString(1)
	src := lib.split(str)
	p := lib.split(L.CheckString(2)).u
	pos := 0
	L.Push(L.NewFunction(func(L *glua.LState) int {
		ms := lib.state(L, str, src, p)
		for s := pos; s <= len(src.u); s++ {
			ms.level = 0
			if e := ms.match(s, 0); e != -1 {
				pos = e
				if e == s {
					pos++ // an empty match: go on at least one position
				}
				return ms.pushCaptures(s, e)
			}
		}
		pos = len(src.u) + 1
		return 0
	}))
	return 1
}

func (ms *matchState[T]) addS(b *strings.Builder, s, e int, repl string) {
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
			b.WriteString(ms.sub(s, e))
		default:
			b.WriteString(ms.oneCapture(int(c-'1'), s, e).String())
		}
	}
}

func (ms *matchState[T]) addValue(b *strings.Builder, s, e int, repl glua.LValue) {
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
			b.WriteString(ms.sub(s, e)) // keep the original text
			return
		}
		L.RaiseError("invalid replacement value (a %s)", v.Type().String())
	}
}

func (lib patLib[T]) gsub(L *glua.LState) int {
	str := L.CheckString(1)
	src := lib.split(str)
	pat := lib.split(L.CheckString(2)).u
	repl := L.Get(3)
	switch repl.Type() {
	case glua.LTNumber, glua.LTString, glua.LTFunction, glua.LTTable:
	default:
		L.ArgError(3, "string/function/table expected")
	}
	maxS := L.OptInt(4, len(src.u)+1)
	anchor := len(pat) > 0 && pat[0] == '^'
	if anchor {
		pat = pat[1:]
	}
	ms := lib.state(L, str, src, pat)
	var b strings.Builder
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
		case s < len(src.u):
			b.WriteString(ms.sub(s, s+1))
			s++
		default:
			goto done
		}
		if anchor {
			break
		}
	}
done:
	b.WriteString(ms.sub(s, len(src.u)))
	L.Push(glua.LString(b.String()))
	L.Push(glua.LNumber(n))
	return 2
}

func (lib patLib[T]) install(L *glua.LState, t *glua.LTable) {
	t.RawSetString("find", L.NewFunction(lib.find))
	t.RawSetString("match", L.NewFunction(lib.match))
	t.RawSetString("gmatch", L.NewFunction(lib.gmatch))
	t.RawSetString("gsub", L.NewFunction(lib.gsub))
}

// InstallLua51Patterns replaces find, match, gmatch and gsub in the string table st with Lua 5.1's
// matcher (see the top of this file).
func InstallLua51Patterns(L *glua.LState, st *glua.LTable) {
	patLib[byte]{split: splitBytes}.install(L, st)
}

// InstallUTF8Patterns puts lua-utf8's find, match, gmatch and gsub in t: the same matcher over
// characters (positions count characters, "." is one character, Unicode classes).
func InstallUTF8Patterns(L *glua.LState, t *glua.LTable) {
	patLib[rune]{split: splitRunes, uni: true}.install(L, t)
}
