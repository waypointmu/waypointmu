// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"fmt"
	"sort"
	"strings"

	"github.com/itsnotyoutoday/gtfparser/pcre"

	"github.com/itsnotyoutoday/waypointmu/trigger"
)

// Matcher is the JS stage of the trigger Registry. Styles: "regex" (PCRE2 semantics through
// gtfparser/pcre, close to JS regexes incl. lookaround and named groups), "substr", "exact",
// "begin". Every matching definition fires, highest Priority first, then in insertion order; the
// JS stage never stops later stages.
type Matcher struct{}

type compiled struct {
	style  string
	re     *pcre.Regexp
	lit    string
	nocase bool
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
	case "substr", "exact", "begin":
		c.lit = p.Source
		if c.nocase {
			c.lit = strings.ToLower(c.lit)
		}
	default:
		return nil, fmt.Errorf("js: unknown trigger style %q", p.Style)
	}
	return c, nil
}

func (Matcher) Dispatch(kind trigger.Kind, defs []*trigger.Def, c *trigger.Context) bool {
	ds := append([]*trigger.Def(nil), defs...)
	sort.SliceStable(ds, func(i, j int) bool {
		if ds[i].Priority != ds[j].Priority {
			return ds[i].Priority > ds[j].Priority
		}
		return ds[i].Seq() < ds[j].Seq()
	})
	for _, d := range ds {
		text := ""
		switch {
		case c.Input != nil:
			text = *c.Input
		case c.Cursor != nil:
			text = c.Cursor.Text()
		default:
			continue
		}
		cp, _ := d.Compiled().(*compiled)
		if cp == nil {
			continue
		}
		m, ok := cp.match(text)
		if !ok {
			continue
		}
		c.Match = m
		c.Fire(d)
	}
	return false
}

func (c *compiled) match(s string) (trigger.Match, bool) {
	if c.re != nil {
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
