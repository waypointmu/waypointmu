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
}

type pending struct {
	c      Consent
	answer func(bool)
}

// Commands returns the manager's command set.
func (m *Manager) Commands() *Commands {
	if m.cmds == nil {
		m.cmds = &Commands{m: m, pending: map[string]*pending{}}
	}
	return m.cmds
}

func (c *Commands) say(world, s string) { c.m.logf(world, "%s", s) }

// PackageUsage is /package's help line.
const PackageUsage = "% /package list | install <repo-name|file|url> | link <folder|file> | enable|disable|reload|uninstall|info <name> | update [name] | grant|revoke <name> <fs:read:path|fs:write:path> | yes | no"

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
	c.say(con.World, "% Type /package yes to install it, or /package no.")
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

// Package runs "/package <args>" for world.
func (c *Commands) Package(world, args string) {
	sub, rest := splitName(args)
	if world == "" && sub != "" && sub != "help" {
		c.say("", "% /package works on a world: run it in a world's window (packages are per world).")
		return
	}
	done := c.report(world)
	switch strings.ToLower(sub) {
	case "", "list", "ls":
		c.list(world)
	case "install", "add":
		if rest == "" {
			c.say(world, PackageUsage)
			return
		}
		c.m.Install(Request{World: world, Arg: unquote(rest)}, done)
	case "link":
		if rest == "" {
			c.say(world, PackageUsage)
			return
		}
		c.m.Link(world, unquote(rest), done)
	case "enable":
		done(c.m.Enable(world, unquote(rest)))
	case "disable":
		done(c.m.Disable(world, unquote(rest)))
	case "reload":
		done(c.m.Reload(world, unquote(rest)))
	case "uninstall", "remove", "rm":
		c.m.Uninstall(world, unquote(rest), done)
	case "info":
		c.info(world, unquote(rest))
	case "update", "upgrade":
		c.m.Update(world, unquote(rest), done)
	case "grant", "revoke":
		name, cp := splitName(rest)
		if name == "" || cp == "" {
			c.say(world, PackageUsage)
			return
		}
		if strings.EqualFold(sub, "grant") {
			done(c.m.Grant(world, name, cp))
		} else {
			done(c.m.Revoke(world, name, cp))
		}
	case "yes", "y":
		if !c.Answer(world, true) {
			c.say(world, "% Nothing is waiting for an answer.")
		}
	case "no", "n":
		if !c.Answer(world, false) {
			c.say(world, "% Nothing is waiting for an answer.")
		}
	default:
		c.say(world, PackageUsage)
	}
}

func (c *Commands) list(world string) {
	recs := c.m.List(world)
	if len(recs) == 0 {
		c.say(world, "% No packages in "+world+". /package install <name|file|url>, /mudletrepo to browse Mudlet's repository.")
		return
	}
	c.say(world, fmt.Sprintf("%% Packages in %s:", world))
	for _, r := range recs {
		state := "enabled"
		if !r.Enabled {
			state = "disabled"
		} else if !c.m.isLoaded(world, r.Name) {
			state = "enabled, not running"
		}
		how := r.Origin
		if r.Linked {
			how = "linked " + r.Path
		}
		c.say(world, fmt.Sprintf("%%   %-24s %-8s %-7s %s (%s)", r.Name, nz(r.Version, "-"), r.Kind, state, how))
	}
}

func (c *Commands) info(world, name string) {
	if name == "" {
		c.say(world, PackageUsage)
		return
	}
	r, ok := c.m.Get(world, name)
	if !ok {
		left := ownedText(c.m.Owned(world, name))
		c.say(world, fmt.Sprintf("%% %s is not installed in %s.%s", name, world, left))
		return
	}
	c.say(world, fmt.Sprintf("%% %s (%s package)", r.Name, r.Kind))
	add := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			c.say(world, fmt.Sprintf("%%   %-10s %s", k+":", v))
		}
	}
	add("title", firstLine(r.Info["title"]))
	add("version", r.Version)
	add("author", firstLine(r.Info["author"]))
	add("from", r.Origin+" "+r.Source)
	add("folder", r.Path)
	add("sha256", r.SHA256)
	add("signed by", r.Signer)
	if r.Kind == KindMudlet && r.Signer == "" {
		add("trust", "unsigned (Mudlet packages carry no signature)")
	}
	state := "enabled"
	if !r.Enabled {
		state = "disabled"
	}
	add("state", state)
	add("installed", r.Installed.Format("2006-01-02 15:04"))
	add("grants", strings.Join(r.Grants, ", "))
	add("depends", r.Info["dependencies"])
	if r.Origin == OriginRepo {
		add("page", SiteURL(r.Name))
	}
	owned := c.m.Owned(world, r.Name)
	var parts []string
	for _, k := range sortedKeys(owned) {
		if owned[k] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", owned[k], k))
		}
	}
	add("running", strings.Join(parts, ", "))
	if d := strings.TrimSpace(r.Info["description"]); d != "" {
		c.say(world, "%   description:")
		for i, l := range strings.Split(d, "\n") {
			if i >= 12 {
				c.say(world, "%     ...")
				break
			}
			c.say(world, "%     "+l)
		}
	}
}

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
