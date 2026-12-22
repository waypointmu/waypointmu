// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

import (
	"fmt"
	"strings"
)

// Usage is the part of /widget's help that is about definitions, the same in every client.
var Usage = []string{
	"% /widget new ID FILE.js|FILE.lua|PACKAGE [left|right|top|bottom] [suggest=Room.Info,...]",
	"%                                  define a widget (suggest: offer it when a game sends that GMCP)",
	"% /widget on ID [all]              load it in this world (all: in every world)",
	"% /widget off ID [all]             unload it",
	"% /widget delete ID                forget a widget you defined",
}

// Command runs the subcommands of /widget that are about definitions and switches: new, on, off,
// delete, and the first part of list. handled is false for every other line (the client's own
// /widget words), and for list, which the client goes on with; lines is how many widgets list
// printed. typed reports whether the line is what the player typed: it is asked only for the
// words that change what code runs.
func (s *Set) Command(world, args string, typed func() bool, out func(string)) (handled bool, lines int) {
	f := splitWords(args)
	if len(f) == 0 {
		return false, 0
	}
	sub := strings.ToLower(f[0])
	switch sub {
	case "list", "ls":
		if len(f) != 1 {
			return false, 0
		}
		l, err := s.List(world)
		if err != nil {
			out("% /widget: " + err.Error())
			return false, 0
		}
		if len(l) == 0 {
			return false, 0
		}
		out("% Your widgets (/widget on ID, /widget off ID):")
		for _, st := range l {
			state := "off"
			switch {
			case st.Online:
				state = "available online, not installed"
			case st.Missing != "":
				state = st.Missing
			case st.Loaded:
				state = "on, running"
			case st.Enabled:
				state = "on"
			case st.Suggested:
				state = "off, this game supports it"
			}
			if st.All && st.Enabled {
				state += " (all worlds)"
			}
			what := st.Script
			if what == "" {
				what = "package " + st.Package
			}
			out(fmt.Sprintf("%%   %-14s %-22s %s  (%s)", st.ID, st.Title(), state, what))
		}
		return false, len(l)
	case "new", "on", "off", "delete":
	default:
		return false, 0
	}
	if !typed() {
		out("% /widget " + sub + " changes what code runs, so it works only when you type it yourself.")
		return true, 0
	}
	var msg string
	var err error
	rest := f[1:]
	switch sub {
	case "new":
		d := Def{Region: "right"}
		if n := len(rest); n > 0 {
			if names, ok := strings.CutPrefix(rest[n-1], "suggest="); ok {
				d.Suggest, rest = strings.Split(names, ","), rest[:n-1]
			}
		}
		if len(rest) < 2 || len(rest) > 3 {
			out("% usage: /widget new ID FILE.js|FILE.lua|PACKAGE [left|right|top|bottom] [suggest=Room.Info,...]")
			return true, 0
		}
		d.ID = rest[0]
		if len(rest) == 3 {
			d.Region = strings.ToLower(rest[2])
		}
		s.Target(&d, rest[1])
		if err = s.Define(d, ""); err == nil {
			id := strings.ToLower(d.ID)
			msg = "Widget " + id + " is defined. /widget on " + id + " loads it here."
		}
	case "delete":
		if len(rest) != 1 {
			out("% usage: /widget delete ID")
			return true, 0
		}
		if err = s.Delete(rest[0]); err == nil {
			msg = "Widget " + rest[0] + " is deleted."
		}
	case "on", "off":
		all := len(rest) == 2 && strings.EqualFold(rest[1], "all")
		if len(rest) != 1 && !all {
			out("% usage: /widget " + sub + " ID [all]")
			return true, 0
		}
		if sub == "on" {
			msg, err = s.On(world, rest[0], all)
		} else {
			msg, err = s.Off(world, rest[0], all)
		}
	}
	if err != nil {
		out("% /widget: " + err.Error())
	} else if msg != "" {
		out("% " + msg)
	}
	return true, 0
}

func splitWords(s string) []string {
	var out []string
	var b strings.Builder
	quote, in := rune(0), false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '"' || r == '\'' && !in:
			quote, in = r, true
		case r == ' ' || r == '\t':
			if in {
				out = append(out, b.String())
				b.Reset()
				in = false
			}
		default:
			b.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, b.String())
	}
	return out
}
