// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/pkg"
)

// /package settings (docs/design/25 6.1, phase H):
//
//	/package settings <pkg> [-w <world> | -g]                 its settings and their values
//	/package settings <pkg> <key>                             one value
//	/package settings <pkg> <key> <value>                     set one (checked against its schema)
//	/package settings <pkg> <key>=<value> [<key>=<value> ...] set several
//	/package settings <pkg> reset [<key> ...]                 back to the defaults
//
// A world package's values are the world's (-w, else the world it is typed in); a client-wide
// package's are the client's, except the settings it keeps per world. A secret is never shown:
// the list and get say only whether it is set.

// settingText is a value for a list: a secret's is never shown.
func settingText(s pkg.SettingSpec, v any, isSet bool) string {
	if s.Secret {
		if isSet {
			return "(secret: set, not shown)"
		}
		return "(secret: not set)"
	}
	t := pkg.Format(v)
	if s.Type == pkg.SettingString {
		t = fmt.Sprintf("%q", t)
	}
	return t
}

// settingKind describes a setting's type: "int, 1 to 9", "choice: plain, fancy".
func settingKind(s pkg.SettingSpec) string {
	k := s.Type
	switch {
	case s.Type == pkg.SettingChoice:
		k += ": " + strings.Join(s.Choices, ", ")
	case s.Range() != "":
		k += ", " + s.Range()
	}
	if s.PerWorld {
		k += ", per world"
	}
	return k
}

func (c *Commands) settings(from, world, id string, args []string) {
	e, specs, err := c.m.settingsSchema(world, id)
	if err != nil {
		c.say(from, "% /package settings: "+err.Error())
		return
	}
	if e.Kind == KindMudlet {
		c.say(from, fmt.Sprintf("%% %s is a Mudlet package: it keeps its settings itself (its files: /package info %s).", e.ID, e.ID))
		return
	}
	if len(specs) == 0 {
		c.say(from, fmt.Sprintf("%% %s declares no settings.", e.ID))
		return
	}
	if world == "" && e.Scope != ScopeGlobal {
		c.say(from, "% /package settings: which world? A world package's settings are kept per world: run it in a world's window, or give -w <world>.")
		return
	}
	where := " in " + world
	if world == "" {
		where = " (client-wide)"
	}
	switch {
	case len(args) == 0:
		c.say(from, fmt.Sprintf("%% %s settings%s:", e.ID, where))
		var rows [][]string
		for _, s := range specs {
			v, isSet, err := c.m.value(e, s, world)
			val := settingText(s, v, isSet)
			if err != nil {
				val = "(per world: -w <world>)"
			} else if !isSet && !s.Secret {
				val += " (default)"
			}
			rows = append(rows, []string{s.Key, val, settingKind(s), s.Label})
		}
		c.table(from, []column{{min: 16}, {min: 16}, {drop: 1, min: 12}, {drop: 2, min: 12}}, rows)
		c.say(from, fmt.Sprintf("%% /package settings %s <key> <value> changes one; reset [<key>] puts the defaults back.", e.ID))
	case strings.EqualFold(args[0], "reset"):
		if err := c.m.ResetSettings(world, e.ID, args[1:]...); err != nil {
			c.say(from, "% /package settings: "+err.Error())
			return
		}
		if len(args) == 1 {
			c.say(from, fmt.Sprintf("%% %s's settings%s are back to their defaults.", e.ID, where))
		} else {
			c.say(from, fmt.Sprintf("%% %s: %s back to the default%s.", e.ID, strings.Join(args[1:], ", "), where))
		}
	case strings.Contains(args[0], "="):
		for _, kv := range args {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				c.say(from, fmt.Sprintf("%% /package settings: %q: give <key>=<value>", kv))
				return
			}
			if !c.setOne(from, world, e.ID, strings.TrimSpace(k), v, where) {
				return
			}
		}
	case len(args) == 1:
		v, s, err := c.m.Setting(world, e.ID, args[0])
		if err != nil {
			c.say(from, "% /package settings: "+err.Error())
			return
		}
		_, isSet, _ := c.m.value(e, s, world)
		c.say(from, fmt.Sprintf("%% %s %s%s: %s", e.ID, s.Key, where, settingText(s, v, isSet)))
	default:
		c.setOne(from, world, e.ID, args[0], strings.Join(args[1:], " "), where)
	}
}

func (c *Commands) setOne(from, world, id, key, text, where string) bool {
	v, err := c.m.SetSettingText(world, id, key, text)
	if err != nil {
		c.say(from, "% /package settings: "+err.Error())
		return false
	}
	_, s, _ := c.m.Setting(world, id, key)
	shown := pkg.Format(v)
	if s.Secret {
		shown = "set (secret: not shown)"
	}
	c.say(from, fmt.Sprintf("%% %s %s%s: %s", id, s.Key, where, shown))
	return true
}

// settingsSummary is /package info's settings line.
func (c *Commands) settingsSummary(world string, e LibEntry) string {
	if e.Kind == KindMudlet {
		return "kept by the package itself"
	}
	_, specs, err := c.m.settingsSchema(world, e.ID)
	switch {
	case err != nil:
		return err.Error()
	case len(specs) == 0:
		return ""
	}
	keys := make([]string, 0, len(specs))
	for _, s := range specs {
		keys = append(keys, s.Key)
	}
	return fmt.Sprintf("%s (/package settings %s)", strings.Join(keys, ", "), e.ID)
}
