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
	pItem   // a full trigger item (tempColorTrigger, tempAnsiColorTrigger, tempComplexRegexTrigger): trig.p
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
	p       *pitem // pItem: the trigger item (patterns, AND state, filter, highlight), complex.go
	keep    int    // lines it stays open for after a fire (setTriggerStayOpen)
	chain   int    // same-line creation lineage and generation (samelines.go)
	gen     int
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

// scriptCode is an item's code: a function as given, or a string compiled in the shared
// environment. A string that does not compile still makes the item, switched off, as Mudlet makes
// it to be seen and repaired (the error is logged); ok is false then. An empty string is no code.
func (m *Layer) scriptCode(v glua.LValue, fname string) (*glua.LFunction, bool) {
	switch c := v.(type) {
	case *glua.LFunction:
		return c, true
	case glua.LString, glua.LNumber:
		src := glua.LVAsString(c)
		if strings.TrimSpace(src) == "" {
			return nil, true
		}
		fn, err := lua.Load(m.L, strings.NewReader(src), "="+fname)
		if err != nil {
			m.r.Logf(lua.LogError, "mudlet", "%s: the script does not compile: %v", fname, err)
			return nil, false
		}
		fn.Env = m.env
		return fn, true
	}
	return nil, true
}

// regexErrorText is perlRegexCompileError's message for err.
func regexErrorText(pattern string, err error) string {
	msg, offset := err.Error(), "0"
	if i := strings.LastIndex(msg, " at offset "); i >= 0 {
		msg, offset = msg[:i], msg[i+len(" at offset "):]
	}
	return fmt.Sprintf("regex pattern \"%s\" failed to compile at offset %s: %s", pattern, offset, msg)
}

// compileTriggerRegex is a trigger's regex (newlines removed, as TTrigger::setRegexCodeList does);
// msg is Mudlet's refusal when it does not compile.
func compileTriggerRegex(pattern string) (*pcre.Regexp, string) {
	p := strings.ReplaceAll(pattern, "\n", "")
	re, err := pcre.Compile(stripNoJIT(p), pcre.Options{UTF: true, UCP: true})
	if err != nil {
		return nil, regexErrorText(p, err)
	}
	return re, ""
}

// perlRegex compiles a trigger pattern, or answers Mudlet's perlRegexCompileError message.
func perlRegex(pat string) (*pcre.Regexp, string) {
	re, err := pcre.Compile(strings.ReplaceAll(pat, "\n", ""), pcre.Options{UTF: true, UCP: true})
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
	if m.trigDepth > 0 {
		m.addedWhileProcessing(t) // samelines.go
	}
	return t.id
}

func (m *Layer) installTriggers() {
	m.installComplexTriggers()
	const expiryWarn = "trigger expiration count must be nil or greater than zero, got %d"
	const expiryType = "trigger expiration count must be nil or a number"
	codeType := func(L *glua.LState, fname string, i int) {
		if !isStringOrFunc(L.Get(i)) {
			L.RaiseError("%s: bad argument #%d type (code to run as a string or a function expected, got %s!)", fname, i, L.Get(i).Type().String())
		}
	}
	// TLuaInterpreter::tempTrigger, tempRegexTrigger, tempBeginOfLineTrigger, tempExactMatchTrigger
	pat := func(name string, kind int, what string) {
		m.fn(name, func(L *glua.LState) int {
			p := checkString(L, name, 1, what)
			expire, ret, ok := expiryArg(L, name, 3, expiryWarn, expiryType)
			if !ok {
				return ret
			}
			codeType(L, name, 2)
			t := &trig{kind: kind, pattern: p, expire: max(expire, 0)}
			if kind == pRegex {
				re, msg := compileTriggerRegex(p)
				if msg != "" {
					return warn(L, false, "%s", msg)
				}
				t.re = re
			}
			code, compiled := m.scriptCode(L.Get(2), name)
			t.code = code
			id := m.addTrig(t)
			t.enabled = compiled
			L.Push(glua.LNumber(id))
			return 1
		})
	}
	pat("tempTrigger", pSubstring, "substring pattern")
	pat("tempRegexTrigger", pRegex, "regex pattern")
	pat("tempBeginOfLineTrigger", pBegin, "pattern")
	pat("tempExactMatchTrigger", pExact, "exact match pattern")
	m.fn("tempLineTrigger", func(L *glua.LState) int {
		from := intArg(L, "tempLineTrigger", 1, "line to start matching from")
		howMany := intArg(L, "tempLineTrigger", 2, "how many lines to match for")
		codeType(L, "tempLineTrigger", 3)
		code, compiled := m.scriptCode(L.Get(3), "tempLineTrigger")
		t := &trig{kind: pLine, skip: max(from, 0), howMany: max(howMany, 1), code: code}
		id := m.addTrig(t)
		t.enabled = compiled
		L.Push(glua.LNumber(id))
		return 1
	})
	m.fn("tempPromptTrigger", func(L *glua.LState) int {
		expire, ret, ok := expiryArg(L, "tempPromptTrigger", 2, expiryWarn, expiryType)
		if !ok {
			return ret
		}
		codeType(L, "tempPromptTrigger", 1)
		code, compiled := m.scriptCode(L.Get(1), "tempPromptTrigger")
		t := &trig{kind: pPrompt, code: code, expire: max(expire, 0)}
		id := m.addTrig(t)
		t.enabled = compiled
		L.Push(glua.LNumber(id))
		return 1
	})
	m.fn("tempAlias", func(L *glua.LState) int {
		p := checkString(L, "tempAlias", 1, "regex-type pattern")
		if !isStringOrFunc(L.Get(2)) {
			L.RaiseError("tempAlias: bad argument #2 type (lua script as string or function expected, got %s!)", L.Get(2).Type().String())
		}
		re, err := pcre.Compile(stripNoJIT(p), pcre.Options{UTF: true, UCP: true})
		if err != nil {
			return warn(L, false, "%s", regexErrorText(p, err))
		}
		code, compiled := m.scriptCode(L.Get(2), "tempAlias")
		t := &trig{kind: pRegex, pattern: p, re: re, code: code, enabled: compiled}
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
					L.Push(glua.LTrue)
					return 1
				}
			}
			// a trigger named by tempComplexRegexTrigger is also found by the ID it returned
			if n, err := strconv.Atoi(id); err == nil {
				for _, t := range list() {
					if !t.removed && t.id == n && t.name != id {
						t.removed = true
						L.Push(glua.LTrue)
						return 1
					}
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
		capText := ""
		switch v := L.Get(1).(type) {
		case glua.LNumber:
			if i := int(v) - 1; i >= 0 && m.caps != nil && i < len(m.caps.pos) {
				p, ok = m.caps.pos[i], true
				if i < len(m.caps.groups) {
					capText = m.caps.groups[i]
				}
			}
		case glua.LString:
			if m.caps != nil {
				p, ok = m.caps.npos[string(v)]
				capText = m.caps.named[string(v)]
			}
		default:
			L.RaiseError("selectCaptureGroup: bad argument #1 type (capture group as number or capture group name as string expected, got %s!)", L.Get(1).Type().String())
		}
		if ok {
			p = m.selectSpan(m.caps, p, capText) // trigpos.go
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
		// expandAlias("command", nil) behaves like expandAlias("command")
		want := true
		if v := L.Get(2); L.GetTop() > 1 && v != glua.LNil {
			b, ok := v.(glua.LBool)
			if !ok {
				L.RaiseError("expandAlias: bad argument #2 type (echo as boolean is optional, got %s!)", v.Type().String())
			}
			want = bool(b)
		}
		text := L.ToString(1)
		// the pass sets command and the captures for its own scripts: the caller gets its
		// captures back, and an alias script its command too (anywhere else command keeps what
		// was expanded, as packages read it as the last command)
		outer := m.saveDispatch()
		var frame *aliasFrame
		if n := len(m.ts.aliasFrames); n > 0 {
			if f := m.ts.aliasFrames[n-1]; f.depth == m.r.CallDepth() {
				frame = f // called by the alias script itself, not by a script it set off
			}
		}
		defer func() {
			m.env.RawSetString("matches", outer.matches)
			m.env.RawSetString("multimatches", outer.multimatches)
			m.caps = outer.caps
			switch {
			case frame != nil && text != "":
				// the alias script sees its own command again; once it ends, command holds
				// the last command expanded, unless the script set it itself (runAliasScript)
				frame.last = m.env.RawGetString("command")
				frame.restored, frame.seq = outer.command, m.ts.passes
				m.env.RawSetString("command", outer.command)
			case frame != nil && m.env.RawGetString("command") != frame.restored:
				// an empty expansion runs no pass; the script set command since: that stays
				frame.last = nil
			}
		}()
		// Host::send: echo, the command separator, each part to the aliases (sendreq.go)
		m.hostSend(m.world(), text, want, false)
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
	m.ts.feeding++
	defer func() { m.ts.feeding-- }()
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
		if p == "" && pend == nil {
			if last {
				continue
			}
			// a leading newline ends the line being received: an empty one is processed as the
			// empty line it is (Mudlet matches it as "\n"), one already shown or holding text
			// was processed when it arrived
			if t := m.main.tail(); i == 0 && (len(t.cells) > 0 || t.shown) {
				continue
			}
		}
		_, _ = m.commit(spans, false, world)
	}
	if m.depth == 0 {
		m.emptyCaptureGlobals() // the lines of one feed are one dispatch
	}
	m.emit()
}

// dispatchState is what a nested trigger or alias pass hands back to the fire that started it
// (a feedTriggers or expandAlias inside a trigger's or alias's script): the capture globals, the
// selectCaptureGroup captures and, for a trigger pass, the line and the cursor.
type dispatchState struct {
	line, command, matches, multimatches glua.LValue
	caps                                 *capture
	cursor                               point
	cursorLine                           *mline // the cursor's line, found again after lines above it go
	selB, selE                           point
}

func (m *Layer) saveDispatch() dispatchState {
	c := m.main
	return dispatchState{line: m.env.RawGetString("line"), command: m.env.RawGetString("command"),
		matches: m.env.RawGetString("matches"), multimatches: m.env.RawGetString("multimatches"),
		caps: m.caps, cursor: c.cursor, cursorLine: c.line(c.cursor.y), selB: c.selB, selE: c.selE}
}

// restoreDispatch puts back what a nested pass replaced; command only for an alias pass (a fed
// line does not park it: what a fed trigger's script set stays).
func (m *Layer) restoreDispatch(s dispatchState, trigPass bool) {
	m.env.RawSetString("matches", s.matches)
	m.env.RawSetString("multimatches", s.multimatches)
	m.caps = s.caps
	if trigPass {
		m.env.RawSetString("line", s.line)
		c := m.main
		if y := c.indexOf(s.cursorLine, s.cursor.y); y >= 0 {
			d := y - s.cursor.y
			c.cursor = point{s.cursor.x, y}
			c.selB, c.selE = point{s.selB.x, s.selB.y + d}, point{s.selE.x, s.selE.y + d}
		}
		return
	}
	m.env.RawSetString("command", s.command)
}

// processLine runs the Mudlet triggers over buffer line y (the line being received).
//
// Every pattern matches the line as it arrived; a regex sees it with the newline Mudlet's
// Host::runTriggers matches it with (a pattern may anchor on it), the line variable does not. A
// pass nested in a fire (feedTriggers from a script) gives that fire its globals, captures and
// cursor back when it ends.
func (m *Layer) processLine(y int, world string) {
	l := m.main.line(y)
	if l == nil {
		return
	}
	nested := m.depth > 0
	var outer dispatchState
	if nested {
		outer = m.saveDispatch()
	}
	text := l.text()
	haystack := text + "\n"
	stopTracking := l.trackEdits() // trigpos.go
	prevPassLine, prevPassY := m.ts.passLine, m.ts.passY
	m.ts.passLine, m.ts.passY = l, y
	defer func() {
		stopTracking()
		m.ts.passLine, m.ts.passY = prevPassLine, prevPassY
	}()
	m.main.cursor = point{0, y}
	m.main.deselect()
	m.env.RawSetString("line", glua.LString(text))
	snap := append([]*trig(nil), m.trigs...)
	firstAdded := len(m.ts.same.added)
	m.depth++
	m.trigDepth++
	defer func() {
		m.depth--
		m.trigDepth--
		if m.trigDepth <= 1 {
			m.feedStopped = false
		}
		if m.trigDepth == 0 {
			m.endSameLines()
		}
		if nested {
			m.restoreDispatch(outer, true)
		} else if m.depth == 0 && m.ts.feeding == 0 {
			m.emptyCaptureGlobals()
		}
		m.cleanup()
	}()
	m.processPerm(l, haystack, world)
	run := func(t *trig) {
		if t.removed || !t.enabled {
			return
		}
		if t.kind == pItem {
			m.inLineage(t, func() { m.runTempItem(t, l, haystack, world) })
			return
		}
		c, ok := t.match(l, text, haystack)
		if !ok {
			// held open by setTriggerStayOpen: fires on the lines that follow
			if t.keep > 0 {
				t.keep--
				m.inLineage(t, func() { m.fire(t, nil, world, "trigger") })
			}
			return
		}
		sets := m.ts.stayOpenSets
		m.inLineage(t, func() { m.fire(t, c, world, "trigger") })
		if m.ts.stayOpenSets == sets {
			t.keep = 0 // a match closes it again unless its script kept it open
		}
	}
	for _, t := range snap {
		run(t)
	}
	// then the triggers created during this pass (and its nested ones), as they come
	m.offerAdded(firstAdded, run)
}

// match tests a simple temp trigger against the line: its captures (nil for a line or prompt
// trigger, which capture nothing) and whether it fires.
func (t *trig) match(l *mline, text, haystack string) (*capture, bool) {
	switch t.kind {
	case pSubstring:
		i := strings.Index(text, t.pattern)
		if i < 0 || t.pattern == "" {
			return nil, false
		}
		return plainCapture(text, i, t.pattern), true
	case pBegin:
		if t.pattern == "" || !strings.HasPrefix(text, t.pattern) {
			return nil, false
		}
		return plainCapture(text, 0, t.pattern), true
	case pExact:
		if text != t.pattern {
			return nil, false
		}
		return plainCapture(text, 0, t.pattern), true
	case pRegex:
		c := regexCapture(t.re, haystack)
		return c, c != nil
	case pPrompt:
		return nil, l.prompt
	case pLine:
		if t.skip > 0 {
			t.skip--
			return nil, false
		}
		t.howMany--
		if t.howMany <= 0 {
			t.removed = true
		}
		return nil, true
	}
	return nil, false
}

// capture is what a pattern matched: the groups in order (whole match first), as Mudlet's
// mCaptureGroupList, with their character positions for selectCaptureGroup, and named groups.
type capture struct {
	groups []string
	pos    [][2]int // character begin and length of each group
	named  map[string]string
	npos   map[string][2]int
	runs   bool // a colour pattern's runs: every entry is a match of its own (no whole match first)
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

// fire runs a temp item's code. A fire with captures (c) sets matches (1-based: the whole match,
// then the groups; named groups by name); one without (a line or prompt trigger), or one with no
// code to run, leaves matches as it was, as Mudlet hands Lua nothing then. multimatches belongs
// to multi-line fires only. An expiring item counts down unless its code returned true.
func (m *Layer) fire(t *trig, c *capture, world, what string) {
	if c != nil && t.code != nil {
		L := m.L
		mt := L.CreateTable(len(c.groups), len(c.named))
		for i, g := range c.groups {
			mt.RawSetInt(i+1, glua.LString(g))
		}
		for k, v := range c.named {
			mt.RawSetString(k, glua.LString(v))
		}
		m.env.RawSetString("matches", mt)
	}
	if c != nil {
		m.caps = m.capsNow(c) // trigpos.go
	}
	if what == "trigger" {
		prev := m.curTrig
		m.curTrig = t.name
		defer func() { m.curTrig = prev }()
	}
	renew := false
	if t.code != nil {
		run := func() {
			v, err := m.r.Call(lua.CallHandler, nz(t.owner, "mudlet "+what+" "+t.name), world, t.code)
			renew = err == nil && v == glua.LTrue
		}
		if what == "alias" {
			m.runAliasScript(run)
		} else {
			run()
		}
	}
	if t.expire > 0 && !renew {
		t.expire--
		if t.expire == 0 {
			t.removed = true
		}
	}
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
	m.ts.passes++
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
		// an empty pattern would match every command typed: it never fires
		if a.removed || !a.enabled || a.pattern == "" {
			continue
		}
		c := regexCapture(a.re, text)
		if c == nil {
			continue
		}
		matched = true
		m.env.RawSetString("command", glua.LString(text)) // every alias of the pass sees its command
		m.fire(a, c, world, "alias")
	}
	m.depth--
	if m.depth == 0 {
		m.emptyCaptureGlobals()
	}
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

// stripNoJIT drops a leading (*NO_JIT): it only tells PCRE2 not to JIT-compile, and the engine's
// matcher has no JIT to turn off.
func stripNoJIT(p string) string {
	for strings.HasPrefix(p, "(*NO_JIT)") {
		p = p[len("(*NO_JIT)"):]
	}
	return p
}

// indexOf finds line l in the buffer, looking first where it was (y) and then above it, as a
// nested pass may have deleted lines above it; -1 when it is gone.
func (c *console) indexOf(l *mline, y int) int {
	if l == nil {
		return -1
	}
	for i := min(y, len(c.lines)-1); i >= 0 && i >= y-1000; i-- {
		if c.lines[i] == l {
			return i
		}
	}
	return -1
}
