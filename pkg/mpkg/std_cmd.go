// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// /package for the standard's packages. A package of the standard is named namespace/name, and
// the subcommands that take one work as for any other. Where the answer differs (adding trust,
// switching client-wide, information) it is here, with the subcommands only the standard needs:
// search, source, developer and migrate.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/waypointmu/gmcpkg"
)

// StdUsage is the part of /package's help for the standard.
const StdUsage = "% Packages named namespace/name (.mudcpk): the same subcommands, and /package search <words> | source [list] | source add <name> <https address or folder> [<key fingerprint>] | source trust|untrust|remove <name> | developer on|off | migrate (what an upgrade would carry over)"

// stdSubcommand handles the subcommands that are about the standard rather than one package.
func (c *Commands) stdSubcommand(world string, words []string, done Done) bool {
	if len(words) == 0 {
		return false
	}
	switch strings.ToLower(words[0]) {
	case "search":
		c.stdSearch(world, strings.Join(words[1:], " "), done)
	case "source", "sources":
		c.stdSource(world, words[1:], done)
	case "developer":
		c.stdDeveloper(world, words[1:], done)
	case "migrate":
		c.stdMigrate(world, done)
	default:
		return false
	}
	return true
}

func (c *Commands) stdSearch(world, query string, done Done) {
	g, err := c.m.Std()
	if err != nil {
		done("", err)
		return
	}
	type found struct {
		list     []gmcpkg.Listing
		warnings []string
	}
	run(c.m, func(ctx context.Context) (found, error) {
		if err := c.m.connectRepository(ctx); err != nil {
			return found{}, err
		}
		l, w, err := g.Search(ctx, query)
		return found{l, w}, err
	}, func(f found, err error) {
		if err != nil {
			done("", err)
			return
		}
		for _, w := range f.warnings {
			c.say(world, "% "+w)
		}
		if len(f.list) == 0 {
			c.say(world, "% Nothing found. /package source lists the repositories searched; /mudletrepo searches Mudlet's.")
			return
		}
		c.say(world, "% Found (/package install <name>):")
		ids := make([]string, len(f.list))
		for i, x := range f.list {
			ids[i] = x.ID
		}
		names := ShortNames(ids)
		var rows [][]string
		for _, x := range f.list {
			rows = append(rows, []string{names[x.ID], x.Latest, x.Kind, x.Trust, firstLine(nz(x.Title, x.Description))})
		}
		c.table(world, []column{{min: 16}, {drop: 1}, {drop: 3}, {drop: 4}, {drop: 2, min: 16}}, rows)
	})
}

func (c *Commands) stdSource(world string, args []string, done Done) {
	g, err := c.m.Std()
	if err != nil {
		done("", err)
		return
	}
	sub := "list"
	if len(args) > 0 {
		sub, args = strings.ToLower(args[0]), args[1:]
	}
	switch {
	case sub == "list":
		list, err := g.Sources()
		if err != nil {
			done("", err)
			return
		}
		if len(list) == 0 {
			c.say(world, "% No repositories. /package source add <name> <https address or folder>")
			return
		}
		for _, s := range list {
			var tags []string
			if s.TrustCode {
				tags = append(tags, "trusted to run code")
			}
			if s.Disabled {
				tags = append(tags, "off")
			}
			c.say(world, fmt.Sprintf("%%   %-16s %s %s", s.Name, s.Location, strings.Join(tags, ", ")))
		}
	case sub == "add" && len(args) >= 2:
		cfg := gmcpkg.SourceConfig{Name: args[0], Location: args[1]}
		if len(args) > 2 {
			cfg.Fingerprint = args[2]
		}
		run(c.m, func(ctx context.Context) (gmcpkg.SourceInfo, error) { return g.InspectSource(ctx, cfg.Location) }, func(info gmcpkg.SourceInfo, err error) {
			if err != nil {
				done("", err)
				return
			}
			con := Consent{World: world, Kind: KindStd, Name: cfg.Name, Source: cfg.Location,
				Title: fmt.Sprintf("Add the repository %q?", cfg.Name),
				Lines: []string{"At: " + cfg.Location, "Its names: " + strings.Join(info.Namespaces, ", "), "Key fingerprint: " + info.KeyID}}
			if !info.Certified {
				con.Warn = "Nothing certifies this repository: check the key fingerprint with whoever gave you the address."
				cfg.Fingerprint = nz(cfg.Fingerprint, info.KeyID)
			}
			c.m.asker().Confirm(con, func(ok bool) {
				if !ok {
					done("", errors.New("the repository was not added"))
					return
				}
				run(c.m, func(ctx context.Context) (gmcpkg.SourceInfo, error) { return g.AddSource(ctx, cfg) }, func(_ gmcpkg.SourceInfo, err error) {
					if err != nil {
						done("", err)
						return
					}
					done("% Added "+cfg.Name+". Its code runs only if you trust it: /package source trust "+cfg.Name, nil)
				})
			})
		})
	case sub == "remove" && len(args) == 1:
		if err := g.RemoveSource(args[0]); err != nil {
			done("", err)
			return
		}
		c.m.stdChanged()
		c.m.stdRecheck()
		done("% Removed "+args[0]+".", nil)
	case sub == "untrust" && len(args) == 1:
		off := false
		if err := g.SetSource(args[0], gmcpkg.SourceChange{TrustCode: &off}); err != nil {
			done("", err)
			return
		}
		c.m.stdChanged()
		c.m.stdRecheck()
		done("% Code from "+args[0]+" no longer runs.", nil)
	case sub == "trust" && len(args) == 1:
		name := args[0]
		con := Consent{World: world, Kind: KindStd, Name: name, Title: fmt.Sprintf("Trust %q to run code?", name),
			Warn: "Packages from this repository will run their code on your computer on its word alone."}
		c.m.asker().Confirm(con, func(ok bool) {
			if !ok {
				done("", errors.New("not changed"))
				return
			}
			on := true
			if err := g.SetSource(name, gmcpkg.SourceChange{TrustCode: &on}); err != nil {
				done("", err)
				return
			}
			done("% "+name+" is trusted to run code.", nil)
		})
	default:
		c.say(world, StdUsage)
	}
}

func (c *Commands) stdDeveloper(world string, args []string, done Done) {
	switch strings.ToLower(strings.Join(args, " ")) {
	case "off":
		c.m.SetDeveloper(world, false, nil, done)
	case "on":
		c.m.SetDeveloper(world, true, nil, done)
	default:
		c.say(world, StdUsage)
	}
}

func (c *Commands) stdMigrate(world string, done Done) {
	rep, err := c.m.MigrationPreview()
	if err != nil {
		done("", err)
		return
	}
	c.say(world, fmt.Sprintf("%% What an upgrade would carry over (nothing is changed): %d settings files, %d data folders, %d permissions.", rep.Settings, rep.Data, rep.Grants))
	var rows [][]string
	for _, p := range rep.Packages {
		rows = append(rows, []string{p.Action, p.Name, p.Version, p.World, p.Why})
	}
	c.table(world, []column{{drop: 1}, {min: 16}, {drop: 2}, {drop: 3, min: 10}, {drop: 4, min: 12}}, rows)
	for _, n := range rep.Notes {
		c.say(world, "%   "+n)
	}
}

// ---------------------------------------------------------------- per package

// stdSetGlobal switches a package on or off client-wide, with the client-level prompt first.
func (c *Commands) stdSetGlobal(from, id string, on bool, done Done) {
	r, ok := c.m.stdGet("", id)
	if !ok {
		done("", fmt.Errorf("no package %q in your library", id))
		return
	}
	if !on {
		if err := c.m.stdDeactivateGlobal(id); err != nil {
			done("", err)
			return
		}
		done(fmt.Sprintf("%% %s is no longer active client-wide (its excluded worlds are kept).", id), nil)
		return
	}
	if c.m.needsDesktop(r) {
		done("", errNeedsDesktop(id))
		return
	}
	start := func() {
		msg := fmt.Sprintf("%% %s is active client-wide.", id)
		if err := c.m.stdActivateGlobal(id); err != nil {
			done(msg, err)
			return
		}
		done(msg, nil)
	}
	approve := func(then func()) {
		con := Consent{World: from, Kind: KindStd, Name: id, Title: fmt.Sprintf("Run %q CLIENT-WIDE, for every world?", id), Warn: ClientWideWarning,
			Lines: []string{"Package: " + id + " " + r.Version}}
		if r.Entry != nil && r.Entry.Lang == "tf" {
			con.Lines = append(con.Lines, "It is TF: it can do anything you can, run programs, and see every line you type, passwords included.")
		}
		c.m.asker().Confirm(con, func(yes bool) {
			if !yes {
				done("", fmt.Errorf("%s stays as it was: running it client-wide was declined", id))
				return
			}
			then()
		})
	}
	// an extension is client-wide as installed, so its first switching on is the approval
	switch {
	case r.ClientWide && r.Default:
		start()
	case r.ClientWide:
		approve(start)
	default:
		approve(func() {
			if err := c.m.stdSetClientWide(id, true, true); err != nil {
				done("", err)
				return
			}
			start()
		})
	}
}

func (c *Commands) stdUninstall(from, world, id, how string, keep bool, done Done) {
	r, ok := c.m.stdAny(world, id)
	if !ok {
		done("", fmt.Errorf("no package %q in your library", id))
		return
	}
	here := world != "" && stdListed(r, world)
	var others []string
	for _, w := range c.m.stdActiveIn(r) {
		if w != world {
			others = append(others, w)
		}
	}
	if a := stdGlobal(r); a != nil && a.State == StateActive {
		others = append(others, "client-wide")
	}
	if how == "" {
		switch {
		case here && len(others) == 0:
			how = "here"
		case !here && len(others) == 0:
			how = "everywhere"
		case !here:
			done("", fmt.Errorf("%s is not in %s; it is active in %s. /package uninstall %s everywhere removes it from every world and your library", id, nz(world, "this window's world"), strings.Join(others, ", "), id))
			return
		default:
			c.choice[SafeWorld(from)] = &choice{world: world, id: id, keep: keep}
			c.say(from, fmt.Sprintf("%% %s is also active in %s.", id, strings.Join(others, ", ")))
			c.say(from, fmt.Sprintf("%% Uninstall it here only (from %s), or everywhere (and from your library)?", world))
			c.say(from, "% Type /package here, /package everywhere, or /package no.")
			return
		}
	}
	if how == "here" {
		c.m.stdRemoveHere(world, id, done)
		return
	}
	c.m.stdRemoveEverywhere(id, keep, done)
}

// stdInfo adds what only a package of the standard has to /package info.
func (c *Commands) stdInfo(from, world, id string) {
	r, ok := c.m.stdGet(world, id)
	if !ok {
		c.say(from, fmt.Sprintf("%% %s is not in your library.", id))
		return
	}
	add := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			c.say(from, fmt.Sprintf("%%   %-10s %s", k+":", v))
		}
	}
	c.say(from, fmt.Sprintf("%% %s (%s package of the standard)", r.ID, r.Kind))
	add("title", r.Title)
	add("version", r.Version)
	if r.Previous != nil {
		add("previous", r.Previous.Version+" (/package rollback "+r.ID+")")
	}
	origin, source := stdOrigin(r)
	add("from", origin+" "+source)
	add("trust", string(r.Path))
	add("signed by", r.Signer)
	if len(r.UsesCodeOf) > 0 {
		base := strings.Join(r.UsesCodeOf, " and ")
		add("uses code of", base+" (it runs with the rights of "+base+")")
	}
	if r.Entry != nil {
		add("runs", r.Entry.Lang+" "+r.Entry.File)
		for _, sc := range r.Entry.Also {
			add("also runs", sc.Lang+" "+sc.File)
		}
	}
	scope := "world"
	if r.ClientWide {
		scope = "global"
	}
	add("scope", scope+" (may take: "+strings.Join(stdScopes(r), ", ")+")")
	add("library", c.m.stdLibraryState(r))
	add("active in", strings.Join(c.m.stdActiveIn(r), ", "))
	if a := stdGlobal(r); a != nil {
		add("client-wide", map[bool]string{true: "active", false: "inactive"}[a.State == StateActive])
	}
	add("auto-add", map[bool]string{true: RuleText(stdOption[*AutoAddRule](r, "auto_add")), false: ""}[stdOption[*AutoAddRule](r, "auto_add") != nil])
	if r.Pinned {
		add("pinned", r.Version)
	}
	var asks []string
	for _, p := range r.Permissions {
		asks = append(asks, string(engineCap(p.Name)))
	}
	add("may ask", strings.Join(asks, ", "))
	if grants, _ := c.m.stdGrantsOf(world, id); len(grants) > 0 {
		add("allowed", strings.Join(grants, ", "))
	}
	add("settings", c.settingsSummary(world, c.m.stdEntry(r)))
	if st, why := c.m.stdState(world, id); st != "" {
		if why != "" {
			st += ": " + why
		}
		add("state", st)
	}
	if r.Description != "" {
		add("description", firstLine(r.Description))
	}
}

// stdLink links a developer's package folder (one with the standard's manifest) in place.
// It reports whether src is such a folder.
func (c *Commands) stdLink(from, world, src string, done Done) bool {
	return c.m.LinkStdFolder(world, src, done)
}

// LinkStdFolder links a developer's package folder in place when it holds the standard's manifest
// (mudpackage.json): what "/package link <folder>" does, for a window's "Link a folder". It reports
// whether src is such a folder; when it is not, nothing was done and the caller links it as a Mudlet
// folder. Developer mode allows it ("/package developer on"); the package is asked about like any other,
// and a client-level extension runs client-wide.
func (m *Manager) LinkStdFolder(world, src string, done Done) bool {
	world = m.canon(world)
	src, err := m.local(strings.TrimSpace(src))
	if err != nil {
		done("", err)
		return true
	}
	if !fileExists(filepath.Join(src, "mudpackage.json")) {
		return false
	}
	g, err := m.Std()
	if err != nil {
		done("", err)
		return true
	}
	run(m, func(ctx context.Context) (stdPlan, error) {
		p, err := g.PrepareFolder(ctx, src, "", true)
		if err != nil {
			return stdPlan{}, err
		}
		if err := m.managedPlan(stdPlan{p: p}, "replaced by a linked copy"); err != nil {
			return stdPlan{}, err
		}
		// a linked developer folder is the one way a waypointmu/ name needs no signature
		return stdPlan{p: p, developer: true}, nil
	}, func(p stdPlan, err error) {
		if err != nil {
			done("", fmt.Errorf("%w (turn on developer mode first: Preferences > Scripting > Package development, or /package developer on)", err))
			return
		}
		m.stdAsk(Request{World: world}, p, "", done)
	})
	return true
}

// stdAskRollback asks before going back: the older version's code and permissions run again in
// every world, and its data returns to what it was.
func (c *Commands) stdAskRollback(from, id string, done Done) {
	r, ok := c.m.stdAny("", id)
	if !ok || r.Previous == nil {
		done(c.m.stdRollback(id)) // its error says why
		return
	}
	con := Consent{World: from, Kind: KindStd, Name: id,
		Title: fmt.Sprintf("Go back from %s %s to %s?", id, r.Version, r.Previous.Version),
		Lines: []string{"It changes in every world that has it, and is pinned there.", "What it saved since the update goes back to what it was then."}}
	if g, err := c.m.Std(); err == nil {
		if loss, err := g.RollbackLoss("", id); err == nil && len(loss) > 0 {
			for i := range loss {
				loss[i] = nz(loss[i], "client-wide")
			}
			con.Lines = append(con.Lines, "Its saved data is replaced (and set aside, not deleted) in: "+strings.Join(loss, ", "))
		}
	}
	c.m.asker().Confirm(con, func(yes bool) {
		if !yes {
			done("", fmt.Errorf("%s stays at %s", id, r.Version))
			return
		}
		done(c.m.stdRollback(id))
	})
}
