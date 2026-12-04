// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

// Stats counts one kind of definition, as Mudlet's getProfileStats reports each kind.
type Stats struct {
	Total  int // every definition of the kind
	Temp   int // made at run time by a script rather than brought by a package or the profile
	Active int // enabled (and, in a tree, every ancestor enabled)
	// Triggers only: the patterns (conditions) of every definition, and of the active ones.
	Patterns, ActivePatterns int
}

// Add adds one definition with n patterns.
func (s *Stats) Add(temp, active bool, patterns int) {
	s.Total++
	s.Patterns += patterns
	if temp {
		s.Temp++
	}
	if active {
		s.Active++
		s.ActivePatterns += patterns
	}
}

// Plus is the sum of two counts.
func (s Stats) Plus(o Stats) Stats {
	return Stats{Total: s.Total + o.Total, Temp: s.Temp + o.Temp, Active: s.Active + o.Active,
		Patterns: s.Patterns + o.Patterns, ActivePatterns: s.ActivePatterns + o.ActivePatterns}
}

// ProfileStats counts the definitions of one world (or one language's share of it): the engine's
// stats capability behind wpmu.stats() (Lua, JS) and Mudlet's getProfileStats.
type ProfileStats struct {
	Triggers, Aliases, Timers, Keys, Scripts Stats
}

// Plus is the sum of two counts.
func (p ProfileStats) Plus(o ProfileStats) ProfileStats {
	return ProfileStats{Triggers: p.Triggers.Plus(o.Triggers), Aliases: p.Aliases.Plus(o.Aliases),
		Timers: p.Timers.Plus(o.Timers), Keys: p.Keys.Plus(o.Keys), Scripts: p.Scripts.Plus(o.Scripts)}
}

// Stats counts the Registry's definitions and timers for world ("" counts every world; a
// definition for every world counts in each) and lang ("" every language). Registry definitions
// are made by scripts at run time, so all of them are temporary. Lines and prompts are triggers
// (each with its Multi patterns), hooks are scripts.
func (r *Registry) Stats(world, lang string) ProfileStats {
	var ps ProfileStats
	for _, d := range r.defs {
		if (world != "" && d.World != "" && d.World != world) || (lang != "" && d.Pattern.Lang != lang) {
			continue
		}
		switch d.Kind {
		case Line, Prompt:
			n := 1
			if d.Multi != nil {
				n += len(d.Multi.Patterns)
			}
			ps.Triggers.Add(true, d.Enabled, n)
		case Alias:
			ps.Aliases.Add(true, d.Enabled, 0)
		case Key:
			ps.Keys.Add(true, d.Enabled, 0)
		case Hook:
			ps.Scripts.Add(true, d.Enabled, 0)
		}
	}
	for _, t := range r.timers {
		if (world != "" && t.def.World != "" && t.def.World != world) || (lang != "" && t.def.Lang != lang) {
			continue
		}
		ps.Timers.Add(true, t.def.Enabled, 0)
	}
	return ps
}
