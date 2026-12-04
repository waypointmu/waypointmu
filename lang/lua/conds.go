// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"fmt"
	"strconv"
	"unicode/utf8"

	glua "github.com/itsnotyoutoday/gopher-lua"
	wline "github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/trigger"
)

// Trigger conditions beyond one text pattern, on the engine's generic code (trigger package):
//
//	wpmu.trigger{color = {fg = 2, bg = "default"}, fn = ...}       -- a colour condition
//	wpmu.trigger{match = "^You see", all = {"^Exits:"}, delta = 2, fn = ...} -- an AND trigger
//	wpmu.trigger{match = "^Inventory:", lines = 5, fn = ...}       -- keeps firing 5 more lines
//
// A colour condition matches the runs of characters whose colours satisfy it (trigger.ColorCond,
// compared by identity: palette index 2 is not #008000); m[0] is the first run, m[1..n] every
// run. An AND trigger fires when match and every condition of all have matched in order, on the
// same line or within delta lines after the first (trigger.And); its m.all holds each condition's
// match table (Mudlet's multimatches). lines is the fire length (trigger.FireLength): after a
// match the trigger also fires on each of the next lines lines it did not match, with m.open set.

// ruleCond is one condition: a text pattern or a colour condition.
type ruleCond struct {
	re    *rx
	color *trigger.ColorCond
}

// cond is the rule's condition i (0 is the rule's own pattern or colour).
func (ru *rule) cond(i int) ruleCond {
	if i == 0 {
		return ruleCond{re: ru.re, color: ru.color}
	}
	return ru.all[i-1]
}

// match tries the condition on the line: byte offsets as a regex reports them (the whole match,
// then the groups; for a colour condition the first run, then every run).
func (c ruleCond) match(st *lineState) ([]int, bool) {
	if c.color != nil {
		runs := colorRunBytes(st.spans, *c.color)
		if len(runs) == 0 {
			return nil, false
		}
		idx := []int{runs[0][0], runs[0][1]}
		for _, r := range runs {
			idx = append(idx, r[0], r[1])
		}
		return idx, true
	}
	if c.re == nil {
		return nil, false
	}
	idx := c.re.index(st.text)
	return idx, idx != nil
}

func (c ruleCond) names() []string {
	if c.re == nil {
		return nil
	}
	return c.re.subexpNames()
}

// captures turns a match into the engine's trigger.Captures.
func (c ruleCond) captures(text string, idx []int) trigger.Captures {
	var out trigger.Captures
	names := c.names()
	for g := 0; g*2+1 < len(idx); g++ {
		v := ""
		if idx[2*g] >= 0 {
			v = text[idx[2*g]:idx[2*g+1]]
		}
		out.Groups = append(out.Groups, v)
		if g > 0 && g < len(names) && names[g] != "" {
			out.Named = append(out.Named, [2]string{names[g], v})
		}
	}
	return out
}

// cellColors gives each character of the spans its colours, for colour conditions.
func cellColors(spans []proto.Span) []trigger.CellColor {
	var out []trigger.CellColor
	for _, sp := range spans {
		cc := trigger.CellColor{Fg: lineColor(sp.Fg), Bg: lineColor(sp.Bg)}
		for range sp.S {
			out = append(out, cc)
		}
	}
	return out
}

func lineColor(c *proto.Color) wline.Color {
	if c == nil {
		return wline.Color{}
	}
	if c.IsTrueColor() {
		r, g, b := c.Components()
		return wline.RGBColor(uint32(r)<<16 | uint32(g)<<8 | uint32(b))
	}
	return wline.IndexColor(c.Index())
}

// colorRunBytes is ColorCond.Runs in byte offsets of the line's plain text.
func colorRunBytes(spans []proto.Span, c trigger.ColorCond) [][2]int {
	runs := c.Runs(cellColors(spans), nil)
	if len(runs) == 0 {
		return nil
	}
	// character index -> byte offset
	var offs []int
	at := 0
	for _, sp := range spans {
		for i := 0; i < len(sp.S); {
			_, w := utf8.DecodeRuneInString(sp.S[i:])
			offs = append(offs, at+i)
			i += w
		}
		at += len(sp.S)
	}
	offs = append(offs, at)
	out := make([][2]int, len(runs))
	for i, r := range runs {
		out[i] = [2]int{offs[r[0]], offs[r[1]]}
	}
	return out
}

// colorSelFromLua reads one side of a colour condition: nil or "ignore", "default", a palette
// index 0-255 or "#rrggbb".
func colorSelFromLua(v glua.LValue) (trigger.ColorSel, error) {
	switch x := v.(type) {
	case *glua.LNilType:
		return trigger.ColorSel{}, nil
	case glua.LNumber:
		return trigger.ParseColorSel(strconv.FormatFloat(float64(x), 'f', -1, 64))
	case glua.LString:
		return trigger.ParseColorSel(string(x))
	}
	return trigger.ColorSel{}, fmt.Errorf("colour must be nil, \"ignore\", \"default\", 0-255 or \"#rrggbb\", got %s", v.Type())
}

// colorCondFromLua reads {fg = ..., bg = ...} or the text form "fg:2,bg:default".
func colorCondFromLua(v glua.LValue) (*trigger.ColorCond, error) {
	switch x := v.(type) {
	case glua.LString:
		c, err := trigger.ParseColorCond(string(x))
		if err != nil {
			return nil, err
		}
		return &c, nil
	case *glua.LTable:
		var c trigger.ColorCond
		var err error
		if c.Fg, err = colorSelFromLua(x.RawGetString("fg")); err != nil {
			return nil, err
		}
		if c.Bg, err = colorSelFromLua(x.RawGetString("bg")); err != nil {
			return nil, err
		}
		if err := c.Valid(); err != nil {
			return nil, err
		}
		return &c, nil
	}
	return nil, fmt.Errorf("color must be a table {fg=..., bg=...} or a string \"fg:..,bg:..\", got %s", v.Type())
}

// condFromLua reads one entry of all: a pattern string (compiled with the trigger's regex and
// icase options) or a table {match=..., regex=..., icase=...} or {color=...}.
func (r *Runtime) condFromLua(v glua.LValue, regex, icase bool) (ruleCond, error) {
	switch x := v.(type) {
	case glua.LString:
		re, err := r.compilePattern(string(x), regex, icase)
		return ruleCond{re: re}, err
	case *glua.LTable:
		if col := x.RawGetString("color"); col != glua.LNil {
			c, err := colorCondFromLua(col)
			return ruleCond{color: c}, err
		}
		pat, ok := x.RawGetString("match").(glua.LString)
		if !ok || pat == "" {
			return ruleCond{}, fmt.Errorf("a condition of all needs match or color")
		}
		if v := x.RawGetString("regex"); v != glua.LNil {
			regex = glua.LVAsBool(v)
		}
		if v := x.RawGetString("icase"); v != glua.LNil {
			icase = glua.LVAsBool(v)
		}
		re, err := r.compilePattern(string(pat), regex, icase)
		return ruleCond{re: re}, err
	}
	return ruleCond{}, fmt.Errorf("a condition of all must be a pattern string or a table, got %s", v.Type())
}

// maxConditions bounds an AND trigger's conditions.
const maxConditions = 64

// triggerConds reads color, all, delta and lines into ru (wpmu.trigger).
func (r *Runtime) triggerConds(t *glua.LTable, ru *rule) error {
	if col := t.RawGetString("color"); col != glua.LNil {
		c, err := colorCondFromLua(col)
		if err != nil {
			return err
		}
		ru.color = c
	}
	if all, ok := t.RawGetString("all").(*glua.LTable); ok {
		n := all.Len()
		if n > maxConditions {
			return fmt.Errorf("all has more than %d conditions", maxConditions)
		}
		for i := 1; i <= n; i++ {
			c, err := r.condFromLua(all.RawGetInt(i), boolField(t, "regex"), boolField(t, "icase"))
			if err != nil {
				return err
			}
			ru.all = append(ru.all, c)
		}
	} else if v := t.RawGetString("all"); v != glua.LNil {
		return fmt.Errorf("all must be a list of conditions")
	}
	num := func(k string) (int, error) {
		switch v := t.RawGetString(k).(type) {
		case *glua.LNilType:
			return 0, nil
		case glua.LNumber:
			if v < 0 {
				return 0, fmt.Errorf("%s must not be negative", k)
			}
			return int(v), nil
		}
		return 0, fmt.Errorf("%s must be a number", k)
	}
	delta, err := num("delta")
	if err != nil {
		return err
	}
	lines, err := num("lines")
	if err != nil {
		return err
	}
	ru.fl = trigger.FireLength{Lines: lines}
	if len(ru.all) > 0 {
		ru.and = &trigger.And{Conditions: len(ru.all) + 1, Delta: delta}
	}
	return nil
}

// runTrigger runs one trigger rule over the line.
func (r *Runtime) runTrigger(ru *rule, world string, prompt, live bool, st *lineState) {
	if ru.and != nil {
		done := ru.and.Line(func(i int) (trigger.Captures, bool) {
			c := ru.cond(i)
			idx, ok := c.match(st)
			if !ok {
				return trigger.Captures{}, false
			}
			return c.captures(st.text, idx), true
		})
		if len(done) == 0 {
			if ru.fl.Next() {
				r.fireTrigger(ru, world, prompt, live, st, nil, nil, true)
			}
			return
		}
		for _, d := range done {
			ru.fl.Matched()
			r.fireTrigger(ru, world, prompt, live, st, nil, d, false)
		}
		return
	}
	idx, ok := ru.cond(0).match(st)
	if !ok {
		if ru.fl.Next() {
			r.fireTrigger(ru, world, prompt, live, st, nil, nil, true)
		}
		return
	}
	ru.fl.Matched()
	r.fireTrigger(ru, world, prompt, live, st, idx, nil, false)
}

// fireTrigger applies the rule's gag and style and calls its function. idx is the match (nil for
// an AND match or a fire-length line: the style then covers the whole line); all holds an AND
// match's conditions.
func (r *Runtime) fireTrigger(ru *rule, world string, prompt, live bool, st *lineState, idx []int, all []trigger.Captures, open bool) {
	if ru.gag {
		st.gag = true
	}
	if !ru.style.empty() {
		from, to := 0, len(st.text)
		if ru.region == "match" && len(idx) >= 2 {
			from, to = idx[0], idx[1]
		}
		st.setSpans(styleRange(st.spans, ru.style, from, to))
	}
	if ru.fn == nil || !live {
		return
	}
	L := r.L
	var m *glua.LTable
	if idx != nil {
		m = condTable(L, ru.cond(0).names(), st.text, idx, world, live)
	} else {
		m = L.CreateTable(0, 8)
		m.RawSetString("text", glua.LString(st.text))
		m.RawSetString("world", glua.LString(world))
		m.RawSetString("live", glua.LBool(live))
		m.RawSetString("named", L.NewTable())
	}
	if all != nil {
		at := L.CreateTable(len(all), 0)
		for _, c := range all {
			ct := L.CreateTable(len(c.Groups), 1)
			named := L.NewTable()
			for g, v := range c.Groups {
				ct.RawSetInt(g, glua.LString(v))
			}
			for _, kv := range c.Named {
				named.RawSetString(kv[0], glua.LString(kv[1]))
			}
			ct.RawSetString("named", named)
			at.Append(ct)
		}
		m.RawSetString("all", at)
	}
	if open {
		m.RawSetString("open", glua.LTrue)
	}
	m.RawSetString("spans", spansToLua(L, st.spans))
	m.RawSetString("prompt", glua.LBool(prompt))
	m.RawSetString("gagged", glua.LBool(st.earlier || st.gag))
	ret, err := r.call(r.opts.Limits.Handler, ru.owner, world, live, ru.fn, 1, m)
	if err != nil {
		return
	}
	r.absorb(ru.owner, ret, st)
}

// condTable is matchTable for a condition that may have no regex (a colour condition).
func condTable(L *glua.LState, names []string, text string, idx []int, world string, live bool) *glua.LTable {
	t := L.CreateTable(len(idx)/2, 5)
	t.RawSetString("text", glua.LString(text))
	t.RawSetString("world", glua.LString(world))
	t.RawSetString("live", glua.LBool(live))
	named := L.NewTable()
	for g := 0; g*2+1 < len(idx); g++ {
		v := glua.LString("")
		if idx[2*g] >= 0 {
			v = glua.LString(text[idx[2*g]:idx[2*g+1]])
		}
		t.RawSetInt(g, v)
		if g > 0 && g < len(names) && names[g] != "" {
			named.RawSetString(names[g], v)
		}
	}
	t.RawSetString("named", named)
	return t
}

// Stats counts the runtime's native rules and timers (the engine's stats capability for native
// Lua; wpmu.stats()). Everything a script registers is temporary and active until removed.
func (r *Runtime) Stats() trigger.ProfileStats {
	var ps trigger.ProfileStats
	for _, ru := range r.rules {
		switch ru.kind {
		case kTrigger:
			ps.Triggers.Add(true, true, 1+len(ru.all))
		case kAlias:
			ps.Aliases.Add(true, true, 0)
		case kEvent:
			ps.Scripts.Add(true, true, 0)
		}
	}
	for range r.timers {
		ps.Timers.Add(true, true, 0)
	}
	return ps
}

// statsToLua is the table wpmu.stats() and getProfileStats-style callers read.
func statsToLua(L *glua.LState, ps trigger.ProfileStats) *glua.LTable {
	t := L.NewTable()
	row := func(name string, s trigger.Stats, patterns bool) {
		x := L.NewTable()
		x.RawSetString("total", glua.LNumber(s.Total))
		x.RawSetString("temp", glua.LNumber(s.Temp))
		x.RawSetString("active", glua.LNumber(s.Active))
		if patterns {
			p := L.NewTable()
			p.RawSetString("total", glua.LNumber(s.Patterns))
			p.RawSetString("active", glua.LNumber(s.ActivePatterns))
			x.RawSetString("patterns", p)
		}
		t.RawSetString(name, x)
	}
	row("triggers", ps.Triggers, true)
	row("aliases", ps.Aliases, false)
	row("timers", ps.Timers, false)
	row("keys", ps.Keys, false)
	row("scripts", ps.Scripts, false)
	return t
}
