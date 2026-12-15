// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/waypointmu/go-pcre"

	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/trigger"
)

// Matcher is the JS stage of the trigger Registry. Styles: "regex" (PCRE2 semantics through
// go-pcre, close to JS regexes incl. lookaround and named groups), "substr", "exact",
// "begin", and "color" (a colour condition, trigger.ColorCond's text form, matched on the line's
// characters' colours by identity). Every matching definition fires, highest Priority first, then
// in insertion order; the JS stage never stops later stages.
//
// A definition with Multi is an AND trigger (trigger.And: its Pattern then every Multi.Patterns
// entry, in order, within Multi.Delta lines) and/or has a fire length (Multi.Lines,
// trigger.FireLength: it also fires, with Match.Open set, on that many following lines it did not
// match). Its state lives in its compiled pattern.
type Matcher struct{}

type compiled struct {
	style  string
	re     *pcre.Regexp
	lit    string
	nocase bool
	color  *trigger.ColorCond

	// A regex's literal prefilter (literalPrefix): need must be in the line (at its start when
	// anchored) for the pattern to match, so the engine is not run for a line that cannot match.
	need     string
	anchored bool

	// multi-condition state, built on the first dispatch from Def.Multi
	ready bool
	conds []*compiled // the AND trigger's other conditions
	and   *trigger.And
	fl    trigger.FireLength
}

func (Matcher) Lang() string { return trigger.LangJS }

func (Matcher) Compile(p trigger.Pattern) (trigger.Compiled, error) {
	c := &compiled{style: p.Style, nocase: p.Flags&trigger.CaseInsensitive != 0}
	switch p.Style {
	case "regex":
		src := p.Source
		if c.nocase {
			src = "(?i)" + src
		}
		re, err := pcre.Compile(src, pcre.Options{UTF: true})
		if err != nil {
			return nil, err
		}
		c.re = re
		if !c.nocase {
			c.need, c.anchored = literalPrefix(p.Source)
		}
	case "substr", "exact", "begin":
		c.lit = p.Source
		if c.nocase {
			c.lit = strings.ToLower(c.lit)
		}
	case "color":
		cc, err := trigger.ParseColorCond(p.Source)
		if err != nil {
			return nil, err
		}
		c.color = &cc
	default:
		return nil, fmt.Errorf("js: unknown trigger style %q", p.Style)
	}
	return c, nil
}

// prepare builds an AND trigger's conditions and state from d.Multi (once).
func (c *compiled) prepare(d *trigger.Def) {
	if c.ready {
		return
	}
	c.ready = true
	if d.Multi == nil {
		return
	}
	c.fl = trigger.FireLength{Lines: d.Multi.Lines}
	for _, p := range d.Multi.Patterns {
		x, err := Matcher{}.Compile(p)
		if err != nil {
			// addTrigger compiles them first, so this only guards a Def added another way
			c.conds = nil
			return
		}
		c.conds = append(c.conds, x.(*compiled))
	}
	if len(c.conds) > 0 {
		c.and = &trigger.And{Conditions: len(c.conds) + 1, Delta: d.Multi.Delta}
	}
}

func (c *compiled) cond(i int) *compiled {
	if i == 0 {
		return c
	}
	return c.conds[i-1]
}

func (Matcher) Dispatch(kind trigger.Kind, defs []*trigger.Def, c *trigger.Context) bool {
	ds := append([]*trigger.Def(nil), defs...)
	less := func(a, b *trigger.Def) int {
		if a.Priority != b.Priority {
			return cmp.Compare(b.Priority, a.Priority)
		}
		return cmp.Compare(a.Seq(), b.Seq())
	}
	if !slices.IsSortedFunc(ds, less) { // the registry mostly hands them over in order: no sort, no allocation
		slices.SortStableFunc(ds, less)
	}
	if c.Input == nil && c.Cursor == nil {
		return false // nothing to match, as before for every definition
	}
	var colors []trigger.CellColor
	colorsDone := false
	lineColors := func() []trigger.CellColor {
		if !colorsDone {
			colors, colorsDone = cursorColors(c.Cursor), true
		}
		return colors
	}
	for _, d := range ds {
		text := "" // read per definition: an earlier handler may have replaced the line
		if c.Input != nil {
			text = *c.Input
		} else {
			text = c.Cursor.Text()
		}
		cp, _ := d.Compiled().(*compiled)
		if cp == nil {
			continue
		}
		cp.prepare(d)
		if cp.and != nil {
			done := cp.and.Line(func(i int) (trigger.Captures, bool) {
				m, ok := cp.cond(i).match(text, lineColors)
				if !ok {
					return trigger.Captures{}, false
				}
				caps := trigger.Captures{Groups: m.Groups}
				for k, v := range m.Named {
					caps.Named = append(caps.Named, [2]string{k, v})
				}
				return caps, true
			})
			if len(done) == 0 {
				if cp.fl.Next() {
					c.Match = trigger.Match{Open: true}
					c.Fire(d)
				}
				continue
			}
			for _, all := range done {
				cp.fl.Matched()
				var mm trigger.Match
				for _, x := range all {
					mm.Multi = append(mm.Multi, x.Groups)
				}
				if len(all) > 0 {
					mm.Groups = all[0].Groups
				}
				c.Match = mm
				c.Fire(d)
			}
			continue
		}
		m, ok := cp.match(text, lineColors)
		if !ok {
			if cp.fl.Next() {
				c.Match = trigger.Match{Open: true}
				c.Fire(d)
			}
			continue
		}
		cp.fl.Matched()
		c.Match = m
		c.Fire(d)
	}
	return false
}

// cursorColors gives the line's characters' colours: from a trigger.ColorCursor, else from a
// cursor that carries styled spans (the clients' line cursors); nil when the cursor has neither.
func cursorColors(cur trigger.Cursor) []trigger.CellColor {
	switch x := cur.(type) {
	case trigger.ColorCursor:
		return x.Colors()
	case interface{ Spans() []proto.Span }:
		var out []trigger.CellColor
		for _, sp := range x.Spans() {
			cc := trigger.CellColor{Fg: lineColor(sp.Fg), Bg: lineColor(sp.Bg)}
			for range sp.S {
				out = append(out, cc)
			}
		}
		return out
	}
	return nil
}

func lineColor(c *proto.Color) line.Color {
	if c == nil {
		return line.Color{}
	}
	if c.IsTrueColor() {
		r, g, b := c.Components()
		return line.RGBColor(uint32(r)<<16 | uint32(g)<<8 | uint32(b))
	}
	return line.IndexColor(c.Index())
}

func (c *compiled) match(s string, colors func() []trigger.CellColor) (trigger.Match, bool) {
	if c.color != nil {
		runs := c.color.Runs(colors(), nil)
		if len(runs) == 0 {
			return trigger.Match{}, false
		}
		// character indices -> byte offsets; the whole match is the first run, every run a group
		offs := make([]int, 0, len(s)+1)
		for i := range s {
			offs = append(offs, i)
		}
		offs = append(offs, len(s))
		at := func(ch int) int {
			if ch < len(offs) {
				return offs[ch]
			}
			return len(s)
		}
		var m trigger.Match
		add := func(r [2]int) {
			b, e := at(r[0]), at(r[1])
			m.Groups = append(m.Groups, s[b:e])
			m.Spans = append(m.Spans, [2]int{b, e})
		}
		add(runs[0])
		for _, r := range runs {
			add(r)
		}
		return m, true
	}
	if c.re != nil {
		if c.need != "" {
			if c.anchored && !strings.HasPrefix(s, c.need) || !c.anchored && !strings.Contains(s, c.need) {
				return trigger.Match{}, false
			}
		}
		loc := c.re.Match(s, 0, false)
		if loc == nil {
			return trigger.Match{}, false
		}
		var m trigger.Match
		for i := 0; i+1 < len(loc); i += 2 {
			if loc[i] < 0 {
				m.Groups = append(m.Groups, "")
				m.Spans = append(m.Spans, [2]int{-1, -1})
				continue
			}
			m.Groups = append(m.Groups, s[loc[i]:loc[i+1]])
			m.Spans = append(m.Spans, [2]int{loc[i], loc[i+1]})
		}
		for i, n := range c.re.CaptureNames() {
			if n == "" || i >= len(m.Groups) {
				continue
			}
			if m.Named == nil {
				m.Named = map[string]string{}
			}
			m.Named[n] = m.Groups[i]
		}
		return m, true
	}
	t := s
	if c.nocase {
		t = strings.ToLower(s)
	}
	var at int
	switch c.style {
	case "exact":
		if t != c.lit {
			return trigger.Match{}, false
		}
	case "begin":
		if !strings.HasPrefix(t, c.lit) {
			return trigger.Match{}, false
		}
	default:
		at = strings.Index(t, c.lit)
		if at < 0 {
			return trigger.Match{}, false
		}
	}
	return trigger.Match{Groups: []string{s[at : at+len(c.lit)]}, Spans: [][2]int{{at, at + len(c.lit)}}}, true
}

// literalPrefix is the literal text a regex must contain for any match, or "" when none can be
// told for sure: the plain run at the very start of a "^"-anchored pattern (anchored: the line
// must start with it), else the longest plain run outside every group and class. A run is plain
// characters with no metacharacter; the character before a quantifier is not part of one, and
// alternation anywhere, inline option flags and \Q...\E give up.
func literalPrefix(src string) (lit string, anchored bool) {
	if strings.Contains(src, "|") || strings.Contains(src, `\Q`) || strings.Contains(src, "(?#") || hasInlineFlags(src) || hasMultiCharEscape(src) {
		return "", false
	}
	start := 0
	if strings.HasPrefix(src, "^") {
		start, anchored = 1, true
	}
	best, cur, depth, runStart := "", "", 0, -1
	first := "" // the run at the start of src[start:]
	flush := func() {
		if runStart == start {
			first = cur
		}
		if len(cur) > len(best) {
			best = cur
		}
		cur, runStart = "", -1
	}
	for i := start; i < len(src); i++ {
		ch := src[i]
		switch {
		case ch == '\\':
			flush()
			i++ // the escaped character is not part of a run
		case ch == '[':
			flush()
			i++
			if i < len(src) && src[i] == '^' {
				i++
			}
			if i < len(src) && src[i] == ']' {
				i++
			}
			for i < len(src) && src[i] != ']' {
				if src[i] == '\\' {
					i++
				} else if src[i] == '[' && i+1 < len(src) && strings.IndexByte(":.=", src[i+1]) >= 0 {
					if end := strings.Index(src[i+2:], string(src[i+1])+"]"); end >= 0 {
						i += 2 + end + 1 // a POSIX class such as [:alpha:]: its "]" does not end the class
					}
				}
				i++
			}
		case ch == '(':
			flush()
			depth++
		case ch == ')':
			depth--
			flush()
		case ch == '*' || ch == '+' || ch == '?' || ch == '{':
			if len(cur) > 0 {
				cur = cur[:len(cur)-1] // the quantifier belongs to the last character
			}
			flush()
			if ch == '{' {
				for i < len(src) && src[i] != '}' {
					i++
				}
			}
		case ch == '.' || ch == '^' || ch == '$' || ch == '}' || ch == ']' || ch >= 0x80:
			flush()
		default:
			if depth == 0 {
				if cur == "" {
					runStart = i
				}
				cur += string(ch)
			} else {
				flush()
			}
		}
	}
	flush()
	if anchored && first != "" {
		return first, true
	}
	return best, false
}

// hasMultiCharEscape reports whether src has a backslash escape whose operand is more than the one
// character after the backslash: \x41, \101, \012, \1, \cA, \g1, \g-1, \g{n}, \k<n>, \o{..}, \p{..},
// \N{..}, \u. The text after such an escape is not literal text, so the pattern gets no prefilter.
// (An escape is two characters, so \\ is skipped as a pair.)
func hasMultiCharEscape(src string) bool {
	for i := 0; i+1 < len(src); i++ {
		if src[i] != '\\' {
			continue
		}
		i++
		ch := src[i]
		if ch >= '0' && ch <= '9' || strings.IndexByte("xcgkopPNuUL", ch) >= 0 {
			return true
		}
	}
	return false
}

// hasInlineFlags reports whether src has "(?" followed by option letters (a flag group such as
// (?i), (?x) or (?s:...)), which can change how a literal matches.
func hasInlineFlags(src string) bool {
	for i := 0; i+2 < len(src); i++ {
		if src[i] == '(' && src[i+1] == '?' && strings.ContainsRune("imsxUJn-^", rune(src[i+2])) {
			return true
		}
	}
	return false
}
