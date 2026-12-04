// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"strconv"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/trigger"
)

// Colour and complex temp triggers (TLuaInterpreterMudletObjects.cpp tempColorTrigger,
// tempAnsiColorTrigger, tempComplexRegexTrigger) and getProfileStats. Each is a full trigger item
// (pitem, as a package's triggers are), held in the temp list in creation order: its colour
// patterns match through the engine's trigger.ColorCond, its AND patterns through trigger.And,
// its fire length as package triggers keep it (mStayOpen).

// trigState is the layer's state for these triggers.
type trigState struct {
	aliasFrames  []*aliasFrame // alias scripts running, innermost last (expandAlias's command)
	passes       int           // alias passes run so far
	stayOpenSets int           // setTriggerStayOpen calls so far (a fire that sets it keeps it)
	same         sameLines     // triggers created while a line is processed (samelines.go)
	feeding      int           // feedTriggers calls running
	passLine     *mline        // the line the innermost trigger pass runs over (trigpos.go)
	passY        int           // and its number
}

// aliasFrame is one running alias script, for what command holds once it ends: an expandAlias
// it called gave it its own command back (restored) and noted the command that pass left (last).
type aliasFrame struct {
	last, restored glua.LValue
	depth          int // the call depth the script runs at (lua.Runtime.CallDepth)
	seq            int // trigState.passes when command was given back
}

// runAliasScript runs an alias's code as one aliasFrame: when the script ends, command holds
// the last command expanded, unless the script set command itself after its last expandAlias.
func (m *Layer) runAliasScript(run func()) {
	f := &aliasFrame{depth: m.r.CallDepth() + 1}
	m.ts.aliasFrames = append(m.ts.aliasFrames, f)
	defer func() {
		m.ts.aliasFrames = m.ts.aliasFrames[:len(m.ts.aliasFrames)-1]
		if f.last != nil && f.seq == m.ts.passes && m.env.RawGetString("command") == f.restored {
			m.env.RawSetString("command", f.last)
		}
	}()
	run()
}

// legacyColor is tempColorTrigger's old colour numbering: 0 default, then light and dark pairs
// (1 light black ... 16 white); anything else is taken as an ANSI number.
func legacyColor(v int) int {
	switch {
	case v == 0:
		return trigger.ANSIDefault
	case v >= 1 && v <= 16:
		return [...]int{8, 0, 9, 1, 10, 2, 11, 3, 12, 4, 13, 5, 14, 6, 15, 7}[v-1]
	}
	return v
}

// colorPatternText is TTrigger::createColorPatternText.
func colorPatternText(fg, bg int) string {
	side := func(n int) string {
		switch n {
		case trigger.ANSIIgnored:
			return "IGNORE"
		case trigger.ANSIDefault:
			return "DEFAULT"
		}
		return strconv.Itoa(n)
	}
	return "ANSI_COLORS_F{" + side(fg) + "}_B{" + side(bg) + "}"
}

// expiryArg reads the optional expiry count at i: -1 (none) when absent; a number below one is
// refused with Mudlet's warning (ok false: the caller returns what was pushed).
func expiryArg(L *glua.LState, fname string, i int, warnText, typeText string) (n int, ret int, ok bool) {
	switch v := L.Get(i).(type) {
	case glua.LNumber:
		n = int(v)
		if n < 1 {
			return 0, warn(L, false, warnText, n), false
		}
		return n, 0, true
	case *glua.LNilType:
		return -1, 0, true
	case glua.LString:
		if f, err := strconv.ParseFloat(strings.TrimSpace(string(v)), 64); err == nil {
			n = int(f)
			if n < 1 {
				return 0, warn(L, false, warnText, n), false
			}
			return n, 0, true
		}
	}
	L.RaiseError("%s: bad argument #%d value (%s, got %s!)", fname, i, typeText, L.Get(i).Type().String())
	return 0, 0, false
}

// isNumber is lua_isnumber: a number or a string that converts to one.
func isNumber(v glua.LValue) bool {
	_, ok := numberOf(v)
	return ok
}

// isStringOrFunc is lua_isstring || lua_isfunction.
func isStringOrFunc(v glua.LValue) bool {
	switch v.(type) {
	case glua.LString, glua.LNumber, *glua.LFunction:
		return true
	}
	return false
}

// addTempItem adds a trigger item to the temp list: named name ("" names it by its id, as temp
// triggers are), expiring after expire fires (-1 never). codeV is a function or a string of code;
// code that does not compile leaves the item switched off (scriptCode).
func (m *Layer) addTempItem(it *mpkg.Item, codeV glua.LValue, fname, name string, expire int) (int, error) {
	var errs []string
	p := m.build(it, nil, &errs)
	p.owner = m.owner()
	if len(errs) > 0 {
		return 0, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	code, compiled := m.scriptCode(codeV, fname)
	// a colour pattern that names no colour it can match leaves the trigger off (setRegexCodeList)
	for _, pt := range it.Patterns {
		if pt.Type != mpkg.PatColor {
			continue
		}
		sm := colorPat.FindStringSubmatch(pt.Text)
		if sm == nil {
			compiled = false
			continue
		}
		// (tempColorTrigger and tempAnsiColorTrigger keep one whose colour is outside the table:
		// it never matches, as startTempColorTrigger's does)
		if _, err := colorCond(colorCode(sm[1]), colorCode(sm[2])); err != nil && fname == "tempComplexRegexTrigger" {
			compiled = false
		}
	}
	p.code = code
	if expire > 0 {
		p.exp = expire
	}
	t := &trig{kind: pItem, p: p}
	id := m.addTrig(t)
	t.enabled = compiled
	if name != "" {
		t.name = name
	}
	it.Name = t.name
	return id, nil
}

// runTempItem runs one temp trigger item over the line (the temp list's pItem case).
func (m *Layer) runTempItem(t *trig, l *mline, text, world string) {
	p := t.p
	prev := m.curTrig
	m.curTrig = t.name
	m.matchTrigger(p, l, text, world, false)
	m.curTrig = prev
	if p.removed && !t.removed {
		t.removed = true // expired
	}
}

func (m *Layer) startColorTrigger(L *glua.LState, fname string, fg, bg int, codeV glua.LValue, expire int) int {
	it := &mpkg.Item{Kind: mpkg.KindTrigger, Active: true, Temp: true,
		Patterns: []mpkg.Pattern{{Type: mpkg.PatColor, Text: colorPatternText(fg, bg)}}}
	id, err := m.addTempItem(it, codeV, fname, "", expire)
	if err != nil {
		L.Push(glua.LNumber(-1))
		return 1
	}
	L.Push(glua.LNumber(id))
	return 1
}

func (m *Layer) installComplexTriggers() {
	// between multi-line fires multimatches is an empty table, as Mudlet's spare one is
	m.env.RawSetString("multimatches", m.L.NewTable())
	// tempColorTrigger(foregroundColor, backgroundColor, code[, expireAfter]): Mudlet's old
	// colour numbers (legacyColor).
	m.fn("tempColorTrigger", func(L *glua.LState) int {
		const fname = "tempColorTrigger"
		fg := legacyColor(intArg(L, fname, 1, "foreground color"))
		bg := legacyColor(intArg(L, fname, 2, "background color"))
		if fg == trigger.ANSIIgnored && bg == trigger.ANSIIgnored {
			return warn(L, false, "only one of foreground and background colors can be -1 (ignored)")
		}
		expire, ret, ok := expiryArg(L, fname, 4, "trigger expiration count must be greater than zero, got %d",
			"trigger expiration count must be nil or a number")
		if !ok {
			return ret
		}
		if !isStringOrFunc(L.Get(3)) {
			L.RaiseError("tempColorTrigger: bad argument #3 type (code to run as a string or a function expected, got %s!)", L.Get(3).Type().String())
		}
		return m.startColorTrigger(L, fname, fg, bg, L.Get(3), expire)
	})

	// tempAnsiColorTrigger(foregroundColor[, backgroundColor], code[, expireAfter]): ANSI
	// numbers, -1 ignore, -2 default; the background may be left out.
	m.fn("tempAnsiColorTrigger", func(L *glua.LState) int {
		const fname = "tempAnsiColorTrigger"
		top := L.GetTop()
		s := 1
		if !isNumber(L.Get(s)) {
			L.RaiseError("tempAnsiColorTrigger: bad argument #%d type (foreground color as ANSI Color number {%d = ignore foreground color, %d = default color, 0 to 255 ANSI color} expected, got %s!)",
				s, trigger.ANSIIgnored, trigger.ANSIDefault, L.Get(s).Type().String())
		}
		fg := intArg(L, fname, s, "foreground color")
		if fg == trigger.ANSIIgnored && top < 2 {
			return warn(L, false, "invalid ANSI color number %d, it cannot be used (to ignore the foreground color) if the background color is omitted", fg)
		}
		if !(fg == trigger.ANSIIgnored || fg == trigger.ANSIDefault || (fg >= 0 && fg <= 255)) {
			return warn(L, false, "invalid ANSI color number %d, only %d (ignore foreground color), %d (default foregroud color) or 0 to 255 recognised",
				fg, trigger.ANSIIgnored, trigger.ANSIDefault)
		}
		if fg == trigger.ANSIIgnored && top < 4 && !isNumber(L.Get(2)) {
			return warn(L, false, "invalid ANSI color number %d, you cannot ignore both foreground and background color (omitted)", fg)
		}
		bg := trigger.ANSIIgnored
		if top < s+3 && !isNumber(L.Get(s+1)) {
			// the background colour is left out
		} else {
			s++
			if !isNumber(L.Get(s)) {
				L.RaiseError("tempAnsiColorTrigger: bad argument #%d type (background color as ANSI Color number {%d = ignore foreground color, %d = default color, 0 to 255 ANSI color} expected, got %s!)",
					s, trigger.ANSIIgnored, trigger.ANSIDefault, L.Get(s).Type().String())
			}
			v := intArg(L, fname, s, "background color")
			if !(v == trigger.ANSIIgnored || v == trigger.ANSIDefault || (v >= 0 && v <= 255)) {
				return warn(L, false, "invalid ANSI color number %d, only %d (ignore background color), %d (default background color) or 0 to 255 recognised",
					v, trigger.ANSIIgnored, trigger.ANSIDefault)
			}
			if v == trigger.ANSIIgnored && fg == trigger.ANSIIgnored {
				return warn(L, false, "invalid ANSI color number %d, you cannot ignore both foreground and background color", v)
			}
			bg = v
		}
		s++
		codeIdx := s
		if !isStringOrFunc(L.Get(codeIdx)) {
			L.RaiseError("tempAnsiColorTrigger: bad argument #%d type (code to run as a string or a function expected, got %s!)", codeIdx, L.Get(codeIdx).Type().String())
		}
		s++
		expire := -1
		switch v := L.Get(s).(type) {
		case *glua.LNilType:
		default:
			if !isNumber(v) {
				L.RaiseError("tempAnsiColorTrigger: bad argument #%d value (trigger expiration count must be a number, got %s!)", s, v.Type().String())
			}
			f, _ := numberOf(v)
			expire = int(f)
			if expire < 1 {
				return warn(L, false, "trigger expiration count must be nil or greater than zero, got %d", expire)
			}
		}
		return m.startColorTrigger(L, fname, fg, bg, L.Get(codeIdx), expire)
	})

	// tempComplexRegexTrigger(name, regex, code, multiline, fgColor, bgColor, filter, matchAll,
	// highlightFg, highlightBg, playSound, fireLength, lineDelta[, expireAfter]): a trigger of
	// several patterns, made by calling it once per pattern with the same name.
	m.fn("tempComplexRegexTrigger", func(L *glua.LState) int {
		const fname = "tempComplexRegexTrigger"
		name := checkString(L, fname, 1, "trigger name create or add to")
		pattern := checkString(L, fname, 2, "regex pattern to match")
		if !isStringOrFunc(L.Get(3)) {
			L.RaiseError("tempComplexRegexTrigger: bad argument #3 type (code to run as a string or a function expected, got %s!)", L.Get(3).Type().String())
		}
		flag := func(i int, what string) bool {
			f, ok := numberOf(L.Get(i))
			if !ok {
				L.RaiseError("tempComplexRegexTrigger: bad argument #%d type (%s as number expected, got %s!)", i, what, L.Get(i).Type().String())
			}
			return f != 0
		}
		multiLine := flag(4, "multiline flag")
		filter := flag(7, "filter flag")
		matchAll := flag(8, "match all flag")
		fireLength := intArg(L, fname, 12, "fire length")
		lineDelta := intArg(L, fname, 13, "line delta")
		expire, ret, ok := expiryArg(L, fname, 14, "trigger expiration count must be nil or greater than zero, got %d",
			"trigger expiration count must be nil or a number")
		if !ok {
			return ret
		}
		colorTrigger := !isNumber(L.Get(5))
		if isNumber(L.Get(6)) {
			colorTrigger = false
		}
		kind := mpkg.PatRegex
		if colorTrigger {
			kind = mpkg.PatColor
		} else if _, msg := compileTriggerRegex(pattern); msg != "" {
			return warn(L, false, "%s", msg)
		}
		// A number for a highlight colour leaves that side as it is
		hlFg, hlBg := "", ""
		if !isNumber(L.Get(9)) {
			hlFg = m.highlightColor(L.ToStringMeta(L.Get(9)).String())
		}
		if !isNumber(L.Get(10)) {
			hlBg = m.highlightColor(L.ToStringMeta(L.Get(10)).String())
		}
		highlight := !isNumber(L.Get(9)) || !isNumber(L.Get(10))
		sound := ""
		if s, ok := L.Get(11).(glua.LString); ok {
			sound = strings.TrimSpace(string(s))
		}

		// a killed trigger keeps its name until cleanup: extending it would revive its patterns
		var pats []mpkg.Pattern
		for _, t := range m.trigs {
			if !t.removed && t.name == name && t.p != nil {
				pats = append(pats, t.p.it.Patterns...)
				t.removed = true
				break
			}
		}
		pats = append(pats, mpkg.Pattern{Type: kind, Text: pattern})
		it := &mpkg.Item{Kind: mpkg.KindTrigger, Active: true, Temp: true, Patterns: pats,
			Multiline: multiLine, Filter: filter, PerlG: matchAll, Delta: lineDelta, StayOpen: fireLength,
			Colorizer: highlight, Fg: hlFg, Bg: hlBg, Sound: sound != "", SoundFile: sound}
		id, err := m.addTempItem(it, L.Get(3), fname, name, expire)
		if err != nil {
			return warn(L, false, "%s", err.Error())
		}
		L.Push(glua.LNumber(id))
		return 1
	})
}

// highlightColor reads a highlight colour as QColor::fromString does: "#rgb", "#rrggbb" or a
// colour name (color_table's names); the result is "#rrggbb", "" when it names nothing.
func (m *Layer) highlightColor(s string) string {
	s = strings.TrimSpace(s)
	if c := hexColor(s); c != nil {
		return s
	}
	if len(s) == 4 && s[0] == '#' {
		if v, err := strconv.ParseUint(s[1:], 16, 16); err == nil {
			r, g, b := v>>8&0xf, v>>4&0xf, v&0xf
			return fmt.Sprintf("#%02x%02x%02x", r*17, g*17, b*17)
		}
	}
	if c, ok := m.colorByName(s); ok {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	if c, ok := m.colorByName(strings.ToLower(s)); ok {
		return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)
	}
	return ""
}

// profileStats counts the layer's triggers, aliases, timers, keys and scripts as Mudlet's
// assembleReport does: every item of the world's tree and every temp item, killed ones included
// until the cleanup frees them; patterns are counted for permanent and temp triggers alike.
func (m *Layer) profileStats() trigger.ProfileStats {
	var ps trigger.ProfileStats
	tree := func(s *trigger.Stats, kind string) {
		m.items.tree.Walk(kind, func(it *itemtree.Item) {
			p := rt(it)
			s.Add(false, p != nil && p.shown() && p.ancestorsOn(), len(it.Patterns))
		})
	}
	tree(&ps.Triggers, itemtree.KindTrigger)
	tree(&ps.Aliases, itemtree.KindAlias)
	tree(&ps.Timers, itemtree.KindTimer)
	tree(&ps.Keys, itemtree.KindKey)
	tree(&ps.Scripts, itemtree.KindScript)
	for _, t := range m.trigs {
		n := 1
		if t.p != nil {
			n = len(t.p.it.Patterns)
		} else if t.kind == pLine || t.kind == pPrompt {
			n = 0
		}
		ps.Triggers.Add(true, t.enabled && !t.removed, n)
	}
	for _, a := range m.aliases {
		ps.Aliases.Add(true, a.enabled && !a.removed, 0)
	}
	for _, t := range m.temps(itemtree.KindTimer) {
		ps.Timers.Add(true, t.active, 0)
	}
	for _, k := range m.tkeys { // killed keys count until they are freed
		ps.Keys.Add(true, !k.removed && !k.off, 0)
	}
	for _, t := range m.temps(itemtree.KindScript) {
		ps.Scripts.Add(true, t.active, 0)
	}
	return ps
}

// emptyCaptureGlobals is what matches and multimatches read between dispatches: empty tables of
// their own (a fire's tables, or one a script put in place, do not outlive the pass).
func (m *Layer) emptyCaptureGlobals() {
	m.env.RawSetString("matches", m.L.NewTable())
	m.env.RawSetString("multimatches", m.L.NewTable())
	m.caps = nil
}

// luaProfileStats is getProfileStats: the stats capability (profileStats) in Mudlet's table shape.
func (m *Layer) luaProfileStats(L *glua.LState) int {
	ps := m.profileStats()
	t := L.NewTable()
	row := func(name string, s trigger.Stats, patterns bool) *glua.LTable {
		r := L.NewTable()
		r.RawSetString("total", glua.LNumber(s.Total))
		r.RawSetString("temp", glua.LNumber(s.Temp))
		r.RawSetString("active", glua.LNumber(s.Active))
		if patterns {
			p := L.NewTable()
			p.RawSetString("total", glua.LNumber(s.Patterns))
			p.RawSetString("active", glua.LNumber(s.ActivePatterns))
			r.RawSetString("patterns", p)
		}
		t.RawSetString(name, r)
		return r
	}
	tr := row("triggers", ps.Triggers, true)
	// Mudlet's parallel prescan (TriggerMatchPool) does not exist here: matching runs on the
	// loop, so the pool reports no threads and no lines (and no test-mode prescan counters)
	mp := L.NewTable()
	mp.RawSetString("threads", glua.LNumber(0))
	for _, k := range []string{"pooledLines", "sampledLines", "pooledMicroseconds", "sampledMicroseconds", "savedMilliseconds"} {
		mp.RawSetString(k, glua.LNumber(0))
	}
	mp.RawSetString("verdict", glua.LString("not enough data"))
	tr.RawSetString("matchPool", mp)
	row("aliases", ps.Aliases, false)
	row("timers", ps.Timers, false)
	row("keys", ps.Keys, false)
	row("scripts", ps.Scripts, false)
	g := L.NewTable()
	gifTotal, gifActive := m.gifStats() // the labels' movies (labelimg.go)
	g.RawSetString("total", glua.LNumber(gifTotal))
	g.RawSetString("active", glua.LNumber(gifActive))
	t.RawSetString("gifs", g)
	L.Push(t)
	return 1
}
