// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Commands are /package and /mudletrepo, the same in both clients (lang/tf registers them when
// the client has a Manager). Output goes through Options.Output. Without a client Asker, consent
// is a text prompt answered with /package yes or /package no.
type Commands struct {
	m       *Manager
	pending map[string]*pending // world -> the question waiting for an answer
	choice  map[string]*choice  // world -> an uninstall waiting for "here" or "everywhere" (D8)
}

type pending struct {
	c      Consent
	answer func(bool)
}

// Commands returns the manager's command set.
func (m *Manager) Commands() *Commands {
	if m.cmds == nil {
		m.cmds = &Commands{m: m, pending: map[string]*pending{}, choice: map[string]*choice{}}
	}
	return m.cmds
}

func (c *Commands) say(world, s string) { c.m.logf(world, "%s", s) }

// PackageUsage is /package's help line.
const PackageUsage = "% /package [list] [-w <world> | -g | -l] | [-w <world>] -e|-d <pkg> | -g -e|-d <pkg> | -g -x|-i <world> <pkg> | install <name|file|url> [-w <world> | -g | -n] | link <folder|file> [-w <world> | -g] | order <pkg> <n|first|last|before <p>|after <p>> | info <pkg> | update [<pkg>] | pin <pkg> [<version>|off] | rollback <pkg> | suspend|resume <pkg> | uninstall <pkg> [-k] [here|everywhere] | scope <pkg> global|world | needs <pkg> [...] | grants [<pkg>] | grant|revoke <pkg> <capability> | settings <pkg> [<key> [<value>] | <key>=<value> ... | reset [<key>]] | autoadd <pkg> [off|all|<type>,...] | enable|disable|reload <pkg> | cancel|retry|dismiss (a game's package download) | yes | no"

// Confirm implements Asker as a text prompt.
func (c *Commands) Confirm(con Consent, answer func(bool)) {
	if old := c.pending[SafeWorld(con.World)]; old != nil {
		c.say(con.World, "% (the earlier question was dropped: not installed)")
		old.answer(false)
	}
	c.pending[SafeWorld(con.World)] = &pending{c: con, answer: answer}
	c.say(con.World, "% "+con.Title)
	if con.Warn != "" {
		c.say(con.World, "% WARNING: "+con.Warn)
	}
	for _, l := range con.Lines {
		c.say(con.World, "%   "+l)
	}
	if con.Yes != "" || con.No != "" {
		c.say(con.World, "% Type /package yes: "+con.Yes+"; or /package no: "+con.No+".")
		return
	}
	c.say(con.World, "% Type /package yes to go ahead, or /package no.")
}

// Pending reports the question waiting in a world, if any.
func (c *Commands) Pending(world string) (Consent, bool) {
	if p := c.pending[SafeWorld(world)]; p != nil {
		return p.c, true
	}
	return Consent{}, false
}

// Answer answers the question waiting in a world.
func (c *Commands) Answer(world string, yes bool) bool {
	p := c.pending[SafeWorld(world)]
	if p == nil {
		return false
	}
	delete(c.pending, SafeWorld(world))
	p.answer(yes)
	return true
}

func (c *Commands) report(world string) Done {
	return func(msg string, err error) {
		if msg != "" {
			c.say(world, msg)
		}
		if err != nil {
			c.say(world, "% package: "+err.Error())
		}
	}
}

// splitName takes the first word, or a quoted name ("AbandonedRealms - Gui"), off args.
func splitName(args string) (string, string) {
	args = strings.TrimSpace(args)
	if args == "" {
		return "", ""
	}
	if args[0] == '"' || args[0] == '\'' {
		if i := strings.IndexByte(args[1:], args[0]); i >= 0 {
			return args[1 : i+1], strings.TrimSpace(args[i+2:])
		}
	}
	f, rest, _ := strings.Cut(args, " ")
	return f, strings.TrimSpace(rest)
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// Package, its parser and its subcommands are in packagecmd.go.

// MudletRepoUsage is /mudletrepo's help line.
const MudletRepoUsage = "% /mudletrepo [list] | search <words> | info <name> | install <name> | refresh"

// MudletRepo runs "/mudletrepo <args>" for world.
func (c *Commands) MudletRepo(world, args string) {
	sub, rest := splitName(args)
	if world == "" {
		c.say("", "% /mudletrepo works on a world: run it in a world's window (packages are per world).")
		return
	}
	show := func(refresh bool, f func(*RepoIndex)) {
		c.m.RepoIndex(world, refresh, func(ix *RepoIndex, err error) {
			if err != nil {
				c.say(world, "% mudletrepo: "+err.Error())
				return
			}
			f(ix)
		})
	}
	switch strings.ToLower(sub) {
	case "", "list":
		show(false, func(ix *RepoIndex) {
			c.entries(world, ix.Packages, fmt.Sprintf("Mudlet's repository: %d packages", len(ix.Packages)))
		})
	case "refresh":
		show(true, func(ix *RepoIndex) {
			c.say(world, fmt.Sprintf("%% Mudlet's repository: %d packages (updated %s).", len(ix.Packages), ix.Updated))
		})
	case "search", "find":
		if rest == "" {
			c.say(world, MudletRepoUsage)
			return
		}
		show(false, func(ix *RepoIndex) {
			c.entries(world, ix.Search(rest), fmt.Sprintf("Mudlet's repository, %q", rest))
		})
	case "info":
		show(false, func(ix *RepoIndex) {
			e, ok := ix.Find(unquote(rest))
			if !ok {
				c.say(world, "% mudletrepo: no package "+unquote(rest)+" (/mudletrepo search)")
				return
			}
			c.say(world, fmt.Sprintf("%% %s %s by %s: %s", e.Name, e.Version, e.Author, firstLine(e.Title)))
			c.say(world, "%   page: "+SiteURL(e.Name))
			c.say(world, "%   file: "+c.m.repoFileURL(e.Filename))
			for i, l := range strings.Split(strings.TrimSpace(e.Description), "\n") {
				if i >= 15 {
					c.say(world, "%   ...")
					break
				}
				c.say(world, "%   "+l)
			}
		})
	case "install":
		name := unquote(rest)
		if name == "" {
			c.say(world, MudletRepoUsage)
			return
		}
		show(false, func(ix *RepoIndex) {
			e, ok := ix.Find(name)
			if !ok {
				c.say(world, "% mudletrepo: no package "+name+" (/mudletrepo search)")
				return
			}
			c.m.installRepoEntry(Request{World: world, Arg: e.Name}, e, c.report(world))
		})
	default:
		// "/mudletrepo some words" searches
		show(false, func(ix *RepoIndex) {
			c.entries(world, ix.Search(args), fmt.Sprintf("Mudlet's repository, %q", strings.TrimSpace(args)))
		})
	}
}

func (c *Commands) entries(world string, es []RepoEntry, head string) {
	if len(es) == 0 {
		c.say(world, "% "+head+": nothing found.")
		return
	}
	sorted := append([]RepoEntry(nil), es...)
	if !strings.Contains(head, "\"") {
		sort.SliceStable(sorted, func(i, j int) bool { return strings.ToLower(sorted[i].Name) < strings.ToLower(sorted[j].Name) })
	}
	c.say(world, "% "+head+" (unsigned; /mudletrepo install <name>, /mudletrepo info <name>):")
	for _, e := range sorted {
		t := firstLine(e.Title)
		if utf8.RuneCountInString(t) > 70 {
			t = string([]rune(t)[:67]) + "..."
		}
		c.say(world, fmt.Sprintf("%%   %-28s %-9s %s", e.Name, nz(e.Version, "-"), t))
	}
}
