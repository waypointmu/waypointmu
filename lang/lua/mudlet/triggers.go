// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/gtfparser/pcre"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// Pattern kinds of Mudlet's temp triggers (TTrigger's REGEX_* values where they exist).
const (
	pSubstring = iota
	pRegex
	pBegin
	pExact
	pLine   // tempLineTrigger
	pPrompt // tempPromptTrigger
)

// trig is a temp trigger or a temp alias. Phase 1 has no permanent (package) trees yet: temp
// items are appended in creation order, as Mudlet appends them after the permanent tree.
type trig struct {
	id      int
	name    string // temp items are named by their id, as in Mudlet
	kind    int
	pattern string
	re      *pcre.Regexp
	code    *glua.LFunction
	enabled bool
	removed bool
	expire  int    // fires left (expireAfter); 0 = unlimited
	skip    int    // tempLineTrigger: lines to skip before firing
	howMany int    // tempLineTrigger: lines to fire on
	owner   string // the script or package that made it
}

// codeArg reads a function or a string of Lua code (compiled in the shared environment).
func (m *Layer) codeArg(L *glua.LState, i int, fname string) *glua.LFunction {
	switch v := L.Get(i).(type) {
	case *glua.LFunction:
		return v
	case glua.LString:
		fn, err := lua.Load(L, strings.NewReader(string(v)), "="+fname)
		if err != nil {
			L.RaiseError("%s: %s", fname, err.Error())
		}
		fn.Env = m.env
		return fn
	}
	L.RaiseError("%s: bad argument #%d type (code to do as a Lua function or string expected, got %s!)", fname, i, L.Get(i).Type().String())
	return nil
}

func expireArg(L *glua.LState, i int) int {
	if L.GetTop() >= i {
		if n, ok := L.Get(i).(glua.LNumber); ok && n > 0 {
			return int(n)
		}
	}
	return 0
}

func compileMudletRegex(L *glua.LState, pat string) *pcre.Regexp {
	re, err := pcre.Compile(pat, pcre.Options{UTF: true})
	if err != nil {
		L.RaiseError("invalid regular expression %q: %s", pat, err.Error())
	}
	return re
}

// perlRegex compiles a trigger pattern, or answers Mudlet's perlRegexCompileError message.
func perlRegex(pat string) (*pcre.Regexp, string) {
	re, err := pcre.Compile(strings.ReplaceAll(pat, "\n", ""), pcre.Options{UTF: true})
	if err == nil {
		return re, ""
	}
	msg, off := err.Error(), "0"
	if i := strings.LastIndex(msg, " at offset "); i >= 0 {
		msg, off = msg[:i], msg[i+len(" at offset "):]
	}
	return nil, fmt.Sprintf("regex pattern \"%s\" failed to compile at offset %s: %s", pat, off, msg)
}

func (m *Layer) addTrig(t *trig) int {
	m.nextTrig++
	t.id, t.name, t.enabled, t.owner = m.nextTrig, strconv.Itoa(m.nextTrig), true, m.owner()
	m.trigs = append(m.trigs, t)
	return t.id
}

func (m *Layer) installTriggers() {
	pat := func(name string, kind int) {
		m.fn(name, func(L *glua.LState) int {
			p := L.CheckString(1)
			// Mudlet: an expiry below 1 is refused (nil and why), a non-number raises
			if v, ok := numberOf(L.Get(3)); ok && L.Get(3).Type() != glua.LTNil {
				if int(v) < 1 {
					return warn(L, false, "trigger expiration count must be nil or greater than zero, got %d", int(v))
				}
			} else if L.Get(3) != glua.LNil {
				L.RaiseError("%s: bad argument #3 value (trigger expiration count must be nil or a number, got %s!)", name, typeName(L, 3))
			}
			var re *pcre.Regexp
			if kind == pRegex {
				var msg string
				if re, msg = perlRegex(p); re == nil {
					return warn(L, false, "%s", msg)
				}
			}
			t := &trig{kind: kind, pattern: p, re: re, code: m.codeArg(L, 2, name), expire: expireArg(L, 3)}
			L.Push(glua.LNumber(m.addTrig(t)))
			return 1
		})
	}
	pat("tempTrigger", pSubstring)
	pat("tempRegexTrigger", pRegex)
	pat("tempBeginOfLineTrigger", pBegin)
	pat("tempExactMatchTrigger", pExact)
	m.fn("tempLineTrigger", func(L *glua.LState) int {
		from, howMany := L.CheckInt(1), L.CheckInt(2)
		t := &trig{kind: pLine, skip: max(from-1, 0), howMany: max(howMany, 1), code: m.codeArg(L, 3, "tempLineTrigger")}
		L.Push(glua.LNumber(m.addTrig(t)))
		return 1
	})
	m.fn("tempPromptTrigger", func(L *glua.LState) int {
		t := &trig{kind: pPrompt, code: m.codeArg(L, 1, "tempPromptTrigger"), expire: expireArg(L, 2)}
		L.Push(glua.LNumber(m.addTrig(t)))
		return 1
	})
	m.fn("tempAlias", func(L *glua.LState) int {
		p := L.CheckString(1)
		t := &trig{kind: pRegex, pattern: p, re: compileMudletRegex(L, p), code: m.codeArg(L, 2, "tempAlias"), enabled: true}
		m.nextAlias++
		t.id, t.name, t.owner = m.nextAlias, strconv.Itoa(m.nextAlias), m.owner()
		m.aliases = append(m.aliases, t)
		L.Push(glua.LNumber(t.id))
		return 1
	})
	kill := func(name string, list func() []*trig) {
		m.fn(name, func(L *glua.LState) int {
			id := idArg(L, 1)
			for _, t := range list() {
				if !t.removed && t.name == id {
					t.removed = true
					m.cleanup()
					L.Push(glua.LTrue)
					return 1
				}
			}
			L.Push(glua.LFalse)
			return 1
		})
	}
	kill("killTrigger", func() []*trig { return m.trigs })
	kill("killAlias", func() []*trig { return m.aliases })
	enable := func(name string, on bool, list func() []*trig) {
		m.fn(name, func(L *glua.LState) int {
			id := idArg(L, 1)
			found := false
			for _, t := range list() {
				if !t.removed && t.name == id {
					t.enabled, found = on, true
				}
			}
			kind := "trigger"
			if strings.HasSuffix(name, "Alias") {
				kind = "alias"
			}
			if m.setPermEnabled(kind, id, on) {
				found = true
			}
			L.Push(glua.LBool(found))
			return 1
		})
	}
	enable("enableTrigger", true, func() []*trig { return m.trigs })
	enable("disableTrigger", false, func() []*trig { return m.trigs })
	enable("enableAlias", true, func() []*trig { return m.aliases })
	enable("disableAlias", false, func() []*trig { return m.aliases })

	m.fn("selectCaptureGroup", func(L *glua.LState) int {
		var p [2]int
		ok := false
		switch v := L.Get(1).(type) {
		case glua.LNumber:
			if i := int(v) - 1; i >= 0 && m.caps != nil && i < len(m.caps.pos) {
				p, ok = m.caps.pos[i], true
			}
		case glua.LString:
			if m.caps != nil {
				p, ok = m.caps.npos[string(v)]
			}
		default:
			L.RaiseError("selectCaptureGroup: bad argument #1 type (capture group as number or capture group name as string expected, got %s!)", L.Get(1).Type().String())
		}
		if !ok || p[1] <= 0 {
			L.Push(glua.LNumber(-1))
			return 1
		}
		if m.main.selectSection(p[0], p[1]) {
			L.Push(glua.LNumber(1))
		} else {
			L.Push(glua.LNumber(0))
		}
		return 1
	})
	m.fn("feedTriggers", func(L *glua.LState) int {
		text := strArg(L, "feedTriggers", 1, "imitation game server text")
		// A self-feeding trigger nests one level per re-match: stop it with a catchable error
		// before it runs the call stack out (TriggerUnit::scmMaxProcessingDepth).
		if m.feedStopped {
			L.Push(glua.LNil)
			L.Push(glua.LString("feedTriggers: refused, an endless loop further along this chain of fed text was already stopped"))
			return 2
		}
		if m.trigDepth >= maxProcessingDepth {
			m.feedStopped = true
			who := "a trigger"
			if m.curTrig != "" {
				who = "trigger '" + m.curTrig + "'"
			}
			L.RaiseError("feedTriggers stopped to prevent a crash: %s (or another trigger it feeds) is stuck in an endless loop - the text being fed keeps re-matching a trigger and "+
				"firing it again and again. Change the trigger's pattern or the fed text so they don't match each other.", who)
		}
		utf8 := true
		if L.GetTop() > 1 {
			v, ok := L.Get(2).(glua.LBool)
			if !ok {
				L.RaiseError("feedTriggers: bad argument #2 type (Utf8Encoded as boolean is optional, got %s!)", L.Get(2).Type().String())
			}
			utf8 = bool(v)
		}
		data, refused := m.feedBytes(text, utf8)
		if refused != "" {
			return warn(L, false, "%s", refused)
		}
		m.feed(data, m.world())
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("expandAlias", func(L *glua.LState) int {
		if L.Get(1).Type() != glua.LTString && L.Get(1).Type() != glua.LTNumber {
			L.RaiseError("expandAlias: bad argument #1 type (text to parse as string expected, got %s!)", typeName(L, 1))
		}
		want := true
		if L.GetTop() > 1 {
			want = boolArg(L, "expandAlias", 2, "print")
		}
		// Host::send: echo, the command separator, each part to the aliases (sendreq.go)
		m.hostSend(m.world(), L.ToString(1), want, false)
		L.Push(glua.LTrue)
		return 1
	})
}

// idArg reads a numeric or string id/name.
func idArg(L *glua.LState, i int) string {
	switch v := L.Get(i).(type) {
	case glua.LNumber:
		return strconv.Itoa(int(v))
	case glua.LString:
		return string(v)
	}
	L.ArgError(i, "name or ID expected, got "+L.Get(i).Type().String())
	return ""
}

// maxProcessingDepth is how deep alias expansion and fed trigger processing may nest
// (AliasUnit and TriggerUnit::scmMaxProcessingDepth).
const maxProcessingDepth = 50

// cleanup drops killed items once no processing is running (Mudlet's doCleanup at depth 0).
func (m *Layer) cleanup() {
	if m.depth > 0 {
		return
	}
	keep := func(in []*trig) []*trig {
		out := in[:0]
		for _, t := range in {
			if !t.removed {
				out = append(out, t)
			}
		}
		return out
	}
	m.trigs = keep(m.trigs)
	m.aliases = keep(m.aliases)
	m.freeKilledKeys()
}

// feed is feedTriggers: data, in the server encoding, is decoded as game text is (the charset,
// then ANSI with TBuffer's colour state carried between feeds) and processed line by line through
// the Mudlet triggers, and shown. An escape sequence the data leaves open ends with it; text after
// the last newline waits for the next feed to finish its line, unless a CR ends the data (it
// flushes the line, as cTelnet's posting timer does). A leading newline ends the current line.
func (m *Layer) feed(data []byte, world string) {
	dec := m.charset().NewDecoder()
	text := string(dec.Decode(data)) + string(dec.Flush())
	flush := strings.HasSuffix(text, "\r")
	text = strings.ReplaceAll(text, "\r", "")
	parts := strings.Split(text, "\n")
	ad := m.ansiDecoder()
	for i, p := range parts {
		last := i == len(parts)-1
		var spans []proto.Span
		if p != "" {
			for _, l := range ad.Decode(p).Lines {
				spans = append(spans, SpansOfLine(l)...)
			}
		}
		pend := m.feedPend
		if pend != nil {
			spans = append(pend, spans...)
			m.feedPend = nil
		}
		if last && !flush {
			if len(spans) > 0 {
				m.feedPend = spans
			}
			continue
		}
		if p == "" && pend == nil && (i == 0 || last) {
			continue
		}
		_, _ = m.commit(spans, false, world)
	}
	m.emit()
}

// processLine runs the Mudlet triggers over buffer line y (the line being received).
func (m *Layer) processLine(y int, world string) {
	l := m.main.line(y)
	if l == nil {
		return
	}
	text := l.text()
	m.main.cursor = point{0, y}
	m.main.deselect()
	m.env.RawSetString("line", glua.LString(text))
	snap := append([]*trig(nil), m.trigs...)
	m.depth++
	m.trigDepth++
	defer func() {
		m.depth--
		m.trigDepth--
		if m.trigDepth <= 1 {
			m.feedStopped = false
		}
		m.cleanup()
	}()
	m.processPerm(l, text, world)
	for _, t := range snap {
		if t.removed || !t.enabled {
			continue
		}
		var c *capture
		switch t.kind {
		case pSubstring:
			i := strings.Index(text, t.pattern)
			if i < 0 {
				continue
			}
			c = plainCapture(text, i, t.pattern)
		case pBegin:
			if !strings.HasPrefix(text, t.pattern) {
				continue
			}
			c = plainCapture(text, 0, t.pattern)
		case pExact:
			if text != t.pattern {
				continue
			}
			c = plainCapture(text, 0, t.pattern)
		case pRegex:
			if c = regexCapture(t.re, text); c == nil {
				continue
			}
		case pPrompt:
			if !l.prompt {
				continue
			}
			c = plainCapture(text, 0, text)
		case pLine:
			if t.skip > 0 {
				t.skip--
				continue
			}
			c = plainCapture(text, 0, text)
			t.howMany--
			if t.howMany <= 0 {
				t.removed = true
			}
		}
		m.fire(t, c, world, "trigger")
	}
}

// capture is what a pattern matched: the groups in order (whole match first), as Mudlet's
// mCaptureGroupList, with their character positions for selectCaptureGroup, and named groups.
type capture struct {
	groups []string
	pos    [][2]int // character begin and length of each group
	named  map[string]string
	npos   map[string][2]int
}

func plainCapture(text string, at int, s string) *capture {
	return &capture{groups: []string{s}, pos: [][2]int{{utf8.RuneCountInString(text[:at]), utf8.RuneCountInString(s)}}}
}

// regexCapture is TTrigger::match_perl's capture list: groups up to the last one that took part
// (a trailing optional group that did not match is absent, an earlier one is ""); named groups
// only when they took part.
func regexCapture(re *pcre.Regexp, text string) *capture {
	idx := re.Match(text, 0, false)
	if idx == nil {
		return nil
	}
	n := len(idx) / 2
	for n > 1 && idx[2*(n-1)] < 0 {
		n--
	}
	c := &capture{groups: make([]string, n), pos: make([][2]int, n)}
	for i := range n {
		if idx[2*i] >= 0 {
			c.groups[i] = text[idx[2*i]:idx[2*i+1]]
			c.pos[i] = [2]int{utf8.RuneCountInString(text[:idx[2*i]]), utf8.RuneCountInString(c.groups[i])}
		}
	}
	for i, nm := range re.CaptureNames() {
		if nm != "" && i < len(idx)/2 && idx[2*i] >= 0 {
			if c.named == nil {
				c.named, c.npos = map[string]string{}, map[string][2]int{}
			}
			g := text[idx[2*i]:idx[2*i+1]]
			c.named[nm] = g
			c.npos[nm] = [2]int{utf8.RuneCountInString(text[:idx[2*i]]), utf8.RuneCountInString(g)}
		}
	}
	return c
}

// fire sets matches (1-based: the whole match, then the groups; named groups by name) and runs
// the item's code.
func (m *Layer) fire(t *trig, c *capture, world, what string) {
	L := m.L
	mt := L.CreateTable(len(c.groups), len(c.named))
	for i, g := range c.groups {
		mt.RawSetInt(i+1, glua.LString(g))
	}
	for k, v := range c.named {
		mt.RawSetString(k, glua.LString(v))
	}
	m.env.RawSetString("matches", mt)
	m.env.RawSetString("multimatches", glua.LNil)
	m.caps = c
	if what == "trigger" {
		prev := m.curTrig
		m.curTrig = t.name
		defer func() { m.curTrig = prev }()
	}
	if t.expire > 0 {
		t.expire--
		if t.expire == 0 {
			t.removed = true
		}
	}
	_, _ = m.r.Call(lua.CallHandler, nz(t.owner, "mudlet "+what+" "+t.name), world, t.code)
}

// runAliases is AliasUnit::processDataStream: command is set, every enabled alias whose pattern
// matches fires, and the line counts as handled when one did.
//
// An alias that keeps expanding into itself is stopped at maxProcessingDepth, as Mudlet does: the
// command past the cap goes to the game unexpanded (false), every expansion still pending further
// along that chain is dropped (true), and an error is shown on the main console.
func (m *Layer) runAliases(text, world string) bool {
	if m.aliasStopped {
		return true
	}
	if m.aliasDepth >= maxProcessingDepth {
		m.aliasStopped = true
		m.r.Logf(lua.LogWarn, "mudlet", "alias processing recursion reached the limit of %d - probably an alias that expands into itself", maxProcessingDepth)
		m.echoMain(fmt.Sprintf("\n[ ERROR ] - Alias processing stopped to prevent a crash: \"%s\" was expanded by an alias %d times in a row, each time producing a command that matched an alias "+
			"again. It goes to the game unexpanded, and any other command an alias expands further along that chain is discarded. Send from "+
			"the alias with send() rather than expandAlias(), or give it a pattern that does not match what it sends.\n", text, maxProcessingDepth))
		return false
	}
	m.env.RawSetString("command", glua.LString(text))
	snap := append([]*trig(nil), m.aliases...)
	m.depth++
	m.aliasDepth++
	defer func() {
		m.aliasDepth--
		if m.aliasDepth <= 1 {
			m.aliasStopped = false
		}
	}()
	matched := m.runPermAliases(text, world)
	for _, a := range snap {
		if a.removed || !a.enabled {
			continue
		}
		c := regexCapture(a.re, text)
		if c == nil {
			continue
		}
		matched = true
		m.fire(a, c, world, "alias")
	}
	m.depth--
	m.cleanup()
	m.emit()
	return matched
}

// countItems implements exists() and isActive() for triggers, aliases and timers.
func (m *Layer) countItems(id, kind string, activeOnly bool) (int, bool) {
	n := 0
	switch kind {
	case "trigger":
		for _, t := range m.trigs {
			if !t.removed && t.name == id && (!activeOnly || t.enabled) {
				n++
			}
		}
	case "alias":
		for _, t := range m.aliases {
			if !t.removed && t.name == id && (!activeOnly || t.enabled) {
				n++
			}
		}
	case "timer":
		for _, t := range m.timers {
			if t.name == id && !t.killed && (!activeOnly || t.enabled) {
				n++
			}
		}
	case "keybind", "key", "button", "script":
	default:
		return 0, false
	}
	m.permNamed(kind, id, func(p *pitem) {
		if !activeOnly || p.active() {
			n++
		}
	})
	return n, true
}
