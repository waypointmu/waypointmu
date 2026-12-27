// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"strings"

	"github.com/waypointmu/waypointmu/world"
)

// choices.go: the settings that say what a game or a package may do. A script can assign a TF
// variable in too many ways to stop each (/set, /test x:=y, /unset, ...), so a client reads these
// through Choices: a value stricter than the player's own applies, a looser one does not.

// loosening are those settings: their values from strictest to loosest, and the default.
var loosening = map[string]struct {
	order []string
	def   string
}{
	"mudlet_push":       {[]string{"never", "ask", "automatic"}, "never"},
	"gmcpplus_packages": {[]string{"never", "ask", "automatic"}, "ask"},
	"gmcpplus_signed":   {[]string{"off", "on"}, "on"},
	"speech_packages":   {[]string{"deny", "ask", "allow"}, "allow"},
}

// ChoiceNames are the settings Choices guards.
func ChoiceNames() []string {
	return []string{"gmcpplus_packages", "gmcpplus_signed", "mudlet_push", "speech_packages"}
}

// Guarded reports whether name is one of them.
func Guarded(name string) bool { _, ok := loosening[strings.ToLower(name)]; return ok }

func rank(name, value string) (int, bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "auto" {
		v = "automatic"
	}
	for i, o := range loosening[name].order {
		if o == v {
			return i, true
		}
	}
	return 0, false
}

// Choices remembers what the player chose. Until Arm, only the player's own start-up files have
// run and every value is theirs. The zero value is ready.
type Choices struct {
	armed bool
	m     map[[2]string]string // {world ("" every world), name}
}

// Armed reports whether Arm was called.
func (c *Choices) Armed() bool { return c.armed }

// Arm ends the start-up: from now on only Set and Typed change the player's choices. The caller
// records the values in force with Set first.
func (c *Choices) Arm() { c.armed = true }

// Set records the player's own choice for world ("" every world); value "" forgets it.
func (c *Choices) Set(worldName, name, value string) {
	name = strings.ToLower(name)
	if !Guarded(name) {
		return
	}
	k := [2]string{worldName, name}
	if _, ok := rank(name, value); !ok {
		delete(c.m, k)
		return
	}
	if c.m == nil {
		c.m = map[[2]string]string{}
	}
	i, _ := rank(name, value)
	c.m[k] = loosening[name].order[i]
}

// Typed records the choice a line the player typed makes: /set, /unset or /worldset.
func (c *Choices) Typed(line string) {
	cmd, args, _ := strings.Cut(strings.TrimSpace(line), " ")
	args = strings.TrimSpace(args)
	switch strings.TrimPrefix(strings.TrimPrefix(cmd, "/"), "@") {
	case "set":
		i := strings.IndexAny(args, "= \t")
		if i > 0 {
			if _, ok := rank(strings.ToLower(args[:i]), args[i+1:]); ok {
				c.Set("", args[:i], args[i+1:])
			}
		}
	case "unset":
		c.Set("", args, "")
	case "worldset":
		a, err := world.ParseWorldset(args)
		if err != nil || a.World == "" {
			return
		}
		for _, n := range a.Names {
			c.Set(a.World, n, "")
		}
		for _, p := range a.Pairs {
			c.Set(a.World, p[0], p[1])
		}
	}
}

// Allowed is the player's own choice in force for world.
func (c *Choices) Allowed(worldName, name string) string {
	if v, ok := c.m[[2]string{worldName, name}]; ok {
		return v
	}
	if v, ok := c.m[[2]string{"", name}]; ok {
		return v
	}
	return loosening[name].def
}

// Effective is the value in force when current is what the settings hold now: current, unless it
// is looser than the player's choice; then the player's choice, and held is true.
func (c *Choices) Effective(worldName, name, current string) (value string, held bool) {
	if _, ok := rank(name, current); !ok {
		current = loosening[name].def
	}
	i, _ := rank(name, current)
	current = loosening[name].order[i]
	if !c.armed {
		return current, false
	}
	mine := c.Allowed(worldName, name)
	a, _ := rank(name, current)
	b, _ := rank(name, mine)
	if a > b {
		return mine, true
	}
	return current, false
}

// HeldNotice tells the player why a looser value is not in force and how to choose it.
func HeldNotice(name, current, value string) string {
	return "% " + name + "=" + current + " was not chosen by you at the keyboard (a script, macro or trigger set it): " +
		value + " stays in force. To allow it, type /set " + name + "=" + current + " yourself."
}
