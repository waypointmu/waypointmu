// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/session"
)

// /package (docs/design/25 6.1, phase D), the same in wpmu and the WaypointMU Client's input line.
// Packages live in one library per machine and run where they are activated: in worlds (-w
// <world> -e|-d, the current world when -w is left out) or client-wide (-g -e|-d). The older
// spellings keep working: enable/disable <name> are -e/-d in the current world, install/link/
// reload/update/grant/revoke/info as before.
//
// Decisions (25 section 9) that shape it: there is no "every world" activation (D2); a package
// reaches every world, or the worlds of some game types, by its auto-add rule (/package autoadd).
// Adding a package another world's game delivered shows that notice first (D3). Uninstalling a
// package other worlds also run asks "here only, or everywhere?" (D8; a script's uninstall acts
// in its own world only). Whoever types /package is the user and may do all of it. It always acts
// on this computer, for attached (relayed) worlds too (25 5.3, owner revision): a relay's own
// packages are managed on the relay, and displays only read them (front/remote, pkg.req).

// ClientWideWarning is the client-level prompt's warning (25 7.2), shown before a package runs
// client-wide.
const ClientWideWarning = "This is not a package for one game. Client-wide, it runs once for your whole client and can see and act in EVERY world you play, including what you type there. Run it client-wide only if you trust it with all your worlds."

// pkgArgs is a parsed /package command line.
type pkgArgs struct {
	sub    string
	pos    []string
	world  string // -w
	global bool   // -g
	lib    bool   // -l
	noAct  bool   // -n
	keep   bool   // -k
	enable string // -e
	disabl string // -d
	excl   string // -x <world>
	incl   string // -i <world>
}

// packageSubs are /package's subcommands (and the older spellings).
var packageSubs = map[string]string{
	"list": "list", "ls": "list", "install": "install", "add": "install", "link": "link",
	"enable": "enable", "disable": "disable", "reload": "reload", "uninstall": "uninstall", "remove": "uninstall", "rm": "uninstall",
	"info": "info", "update": "update", "upgrade": "update", "pin": "pin", "rollback": "rollback",
	"suspend": "suspend", "resume": "resume", "order": "order", "scope": "scope", "needs": "needs",
	"grants": "grants", "grant": "grant", "revoke": "revoke", "settings": "settings", "autoadd": "autoadd",
	"yes": "yes", "y": "yes", "no": "no", "n": "no", "here": "here", "everywhere": "everywhere", "help": "help",
}

// tokens splits a command line into words; "..." and '...' keep spaces.
func tokens(s string) []string {
	var out []string
	var cur strings.Builder
	in, quote, any := false, byte(0), false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case in && ch == quote:
			in = false
		case in:
			cur.WriteByte(ch)
		case ch == '"' || ch == '\'':
			in, quote, any = true, ch, true
		case ch == ' ' || ch == '\t':
			if cur.Len() > 0 || any {
				out = append(out, cur.String())
				cur.Reset()
				any = false
			}
		default:
			cur.WriteByte(ch)
		}
	}
	if cur.Len() > 0 || any {
		out = append(out, cur.String())
	}
	return out
}

// parsePackageArgs parses /package's arguments.
func parsePackageArgs(args string) (pkgArgs, error) {
	var a pkgArgs
	ts := tokens(args)
	val := func(i *int, flag string) (string, error) {
		if *i+1 >= len(ts) || ts[*i+1] == "" {
			return "", fmt.Errorf("%s needs a value", flag)
		}
		*i++
		return ts[*i], nil
	}
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		if len(t) < 2 || t[0] != '-' || (t[1] >= '0' && t[1] <= '9') {
			a.pos = append(a.pos, t)
			continue
		}
		var err error
		switch t {
		case "-g":
			a.global = true
		case "-l":
			a.lib = true
		case "-n":
			a.noAct = true
		case "-k":
			a.keep = true
		case "-w":
			a.world, err = val(&i, t)
		case "-e":
			a.enable, err = val(&i, t)
		case "-d":
			a.disabl, err = val(&i, t)
		case "-x":
			a.excl, err = val(&i, t)
		case "-i":
			a.incl, err = val(&i, t)
		case "-r":
			return a, errors.New("-r: a relay's packages are managed on the relay itself (its own /package); here /package acts on this computer, attached worlds included")
		case "-a":
			return a, errors.New("-a (every world) is gone: give the package an auto-add rule instead, /package autoadd <pkg> all")
		default:
			return a, fmt.Errorf("unknown option %s", t)
		}
		if err != nil {
			return a, err
		}
	}
	if len(a.pos) > 0 {
		if s, ok := packageSubs[strings.ToLower(a.pos[0])]; ok {
			a.sub, a.pos = s, a.pos[1:]
			if len(a.pos) == 0 {
				a.pos = nil
			}
		}
	}
	if a.enable != "" && a.disabl != "" {
		return a, errors.New("-e and -d together: activate or deactivate, not both")
	}
	if a.excl != "" && a.incl != "" {
		return a, errors.New("-x and -i together: exclude or include, not both")
	}
	if a.sub == "" && len(a.pos) > 0 && a.enable == "" && a.disabl == "" && a.excl == "" && a.incl == "" {
		return a, fmt.Errorf("unknown subcommand %q", a.pos[0])
	}
	return a, nil
}

// arg is positional argument i ("" when there is none).
func (a pkgArgs) arg(i int) string {
	if i < len(a.pos) {
		return a.pos[i]
	}
	return ""
}

// Package runs "/package <args>" for world (the world the command was typed in; "" none).
func (c *Commands) Package(world, args string) {
	if c.stdSubcommand(world, tokens(args), c.report(world)) {
		return
	}
	a, err := parsePackageArgs(args)
	if err != nil {
		c.say(world, "% /package: "+err.Error())
		c.say(world, PackageUsage)
		return
	}
	// the world it acts on: -w, else the one it was typed in
	target := world
	if a.world != "" {
		w, ok := c.m.World(a.world)
		if !ok {
			c.say(world, fmt.Sprintf("%% /package: no world %q (/package -l lists the library, /world lists worlds).", a.world))
			return
		}
		target = w
	}
	done := c.report(world)
	needWorld := func() bool {
		if target == "" {
			c.say(world, "% /package: which world? Run it in a world's window, or give -w <world> (-g for client-wide, -l for the library).")
			return false
		}
		return true
	}
	needPkg := func(i int) (string, bool) {
		if p := a.arg(i); p != "" {
			return p, true
		}
		c.say(world, PackageUsage)
		return "", false
	}

	switch {
	case a.enable != "" || a.disabl != "":
		if a.sub != "" {
			c.say(world, PackageUsage)
			return
		}
		id, on := a.enable, true
		if id == "" {
			id, on = a.disabl, false
		}
		if a.global {
			c.setGlobal(world, id, on, done)
			return
		}
		if !needWorld() {
			return
		}
		if on {
			c.activate(target, world, id, done)
		} else {
			c.deactivate(target, world, id, done)
		}
		return
	case (a.excl != "" || a.incl != "") && a.sub != "autoadd":
		if a.sub != "" {
			c.say(world, PackageUsage)
			return
		}
		id, ok := needPkg(0)
		if !ok {
			return
		}
		c.exclude(world, id, nz(a.excl, a.incl), a.excl != "", a.global, done)
		return
	}

	switch a.sub {
	case "", "list":
		switch {
		case a.lib:
			c.listLibrary(world)
		case a.global:
			c.listGlobal(world)
		case target == "":
			c.listLibrary(world)
		default:
			c.list(world, target)
		}
	case "help":
		c.say(world, PackageUsage)
		c.say(world, StdUsage)
	case "install":
		src := strings.Join(a.pos, " ")
		if src == "" {
			c.say(world, PackageUsage)
			return
		}
		if c.libExtension(world, src) {
			place := target
			if a.global {
				place = ""
			} else if target == "" && !a.noAct && !needWorld() {
				return
			}
			c.installExtension(world, place, src, !a.noAct, done)
			return
		}
		switch {
		case a.global && (IsStdID(src) || IsStdFile(src)):
			c.m.Install(Request{World: target, Arg: src, LibraryOnly: true}, func(msg string, err error) {
				done(msg, err)
				if err == nil {
					c.say(world, "% Switch it on client-wide with /package -g -e <namespace/name>.")
				}
			})
		case a.noAct || a.global:
			q := Request{World: target, Arg: src, LibraryOnly: true}
			if !a.global {
				c.m.Install(q, done)
				return
			}
			c.m.Install(q, func(msg string, err error) {
				if err != nil {
					done(msg, err)
					return
				}
				c.say(world, msg)
				id := c.m.InstalledID(src)
				if id == "" {
					done("", errors.New("installed, but which package it is could not be told; /package -l, then /package -g -e <pkg>"))
					return
				}
				c.setGlobal(world, id, true, done)
			})
		default:
			if !needWorld() {
				return
			}
			c.m.Install(Request{World: target, Arg: src}, done)
		}
	case "link":
		src := strings.Join(a.pos, " ")
		if src == "" {
			c.say(world, PackageUsage)
			return
		}
		if c.stdLink(world, target, expandHome(src), done) {
			return
		}
		if a.global {
			c.linkGlobal(world, src, done)
			return
		}
		if !needWorld() {
			return
		}
		c.m.Link(target, src, done)
	case "enable":
		id, ok := needPkg(0)
		if !ok {
			return
		}
		if a.global {
			c.setGlobal(world, id, true, done)
			return
		}
		if !needWorld() {
			return
		}
		c.activate(target, world, id, done)
	case "disable":
		id, ok := needPkg(0)
		if !ok {
			return
		}
		if a.global {
			c.setGlobal(world, id, false, done)
			return
		}
		if !needWorld() {
			return
		}
		c.deactivate(target, world, id, done)
	case "reload":
		id, ok := needPkg(0)
		if !ok || !needWorld() {
			return
		}
		done(c.m.Reload(target, id))
	case "uninstall":
		id, ok := needPkg(0)
		if !ok {
			return
		}
		how := strings.ToLower(a.arg(1))
		if how != "" && how != "here" && how != "everywhere" {
			c.say(world, "% /package uninstall <pkg> [-k] [here|everywhere]")
			return
		}
		c.uninstall(world, target, id, how, a.keep, done)
	case "here", "everywhere":
		ch := c.choice[SafeWorld(world)]
		if ch == nil {
			c.say(world, "% Nothing is waiting for an answer.")
			return
		}
		delete(c.choice, SafeWorld(world))
		c.uninstall(world, ch.world, ch.id, a.sub, ch.keep || a.keep, done)
	case "info":
		id, ok := needPkg(0)
		if !ok {
			return
		}
		c.info(world, target, id)
	case "update":
		if !needWorld() {
			return
		}
		c.m.Update(target, strings.Join(a.pos, " "), done)
	case "pin":
		id, ok := needPkg(0)
		if !ok {
			return
		}
		v := a.arg(1)
		switch {
		case strings.EqualFold(v, "off"):
			v = ""
		case v == "":
			v = c.runningVersion(target, id)
			if v == "" {
				done("", fmt.Errorf("pin %s to which version? (/package info %s lists them)", id, id))
				return
			}
		}
		done(c.m.Pin(id, v))
	case "rollback":
		id, ok := needPkg(0)
		if !ok || !needWorld() {
			return
		}
		if IsStdID(id) {
			c.stdAskRollback(world, id, done)
			return
		}
		done(c.m.Rollback(target, id))
	case "suspend", "resume":
		id, ok := needPkg(0)
		if !ok {
			return
		}
		var msg string
		var err error
		if a.sub == "suspend" {
			msg, err = c.m.Suspend(id, "user")
		} else {
			msg, err = c.m.Resume(id)
		}
		if err == nil || msg != "" {
			c.m.libraryChanged()
		}
		done(msg, err)
	case "order":
		if !needWorld() {
			return
		}
		c.order(world, target, a.pos, done)
	case "scope":
		id, ok := needPkg(0)
		if !ok {
			return
		}
		var in []string
		if a.world != "" {
			in = []string{target}
		}
		c.scope(world, id, strings.ToLower(a.arg(1)), in, done)
	case "needs":
		id, ok := needPkg(0)
		if !ok {
			return
		}
		c.needs(world, target, a.world != "", id, a.pos[1:], done)
	case "grants":
		if !needWorld() {
			return
		}
		c.grants(world, target, a.arg(0))
	case "grant", "revoke":
		id, cp := a.arg(0), a.arg(1)
		if id == "" || cp == "" {
			c.say(world, PackageUsage)
			return
		}
		if !needWorld() {
			return
		}
		if a.sub == "grant" {
			done(c.m.Grant(target, id, cp))
		} else {
			done(c.m.Revoke(target, id, cp))
		}
	case "settings":
		id, ok := needPkg(0)
		if !ok {
			return
		}
		w := target
		if a.global {
			w = ""
		}
		c.settings(world, w, id, a.pos[1:]) // settingscmd.go
	case "autoadd":
		id, ok := needPkg(0)
		if !ok {
			return
		}
		if a.excl != "" || a.incl != "" {
			c.exclude(world, id, nz(a.excl, a.incl), a.excl != "", false, done)
			return
		}
		c.autoAdd(world, id, strings.Join(a.pos[1:], " "), done)
	case "yes", "no":
		if !c.Answer(world, a.sub == "yes") {
			if a.sub == "no" && c.choice[SafeWorld(world)] != nil {
				delete(c.choice, SafeWorld(world))
				c.say(world, "% Nothing was uninstalled.")
				return
			}
			c.say(world, "% Nothing is waiting for an answer.")
		}
	default:
		c.say(world, PackageUsage)
	}
}

// InstalledID is the library id an install of src made (the newest entry whose version came
// from src, or whose id is src), "" when it cannot be told.
func (m *Manager) InstalledID(src string) string {
	abs := expandHome(strings.TrimSpace(src))
	if p, err := filepath.Abs(abs); err == nil && fileExists(p) {
		abs = p
	}
	best, id := LibVersion{}, ""
	for _, e := range m.lib.Entries() {
		for _, v := range e.Versions {
			if (v.Source == abs || v.Source == src || strings.EqualFold(e.ID, src)) && v.Installed.After(best.Installed) {
				best, id = *v, e.ID
			}
		}
	}
	return id
}

// runningVersion is the version world runs of a package, else the library's newest.
func (c *Commands) runningVersion(world, id string) string {
	if world != "" {
		if r, ok := c.m.Get(world, id); ok && !r.Linked {
			return nz(r.Version, r.LibKey)
		}
	}
	if e, ok := c.m.lib.Entry(id); ok {
		if v := e.Newest(); v != nil && !v.Linked {
			return nz(v.Version, v.Key)
		}
	}
	return ""
}

// ---------------------------------------------------------------- activate (D3), client-wide

// activate adds a library package to world (or runs one it has again). A package another
// world's game delivered shows that notice first (D3), and a Mudlet package the install
// prompt's warning, since adding it gives it this world.
func (c *Commands) activate(world, from, id string, done Done) {
	if IsStdID(id) {
		done(c.m.stdEnable(world, id))
		return
	}
	if e, inLib := c.m.lib.Entry(id); (!inLib || e.Kind == KindExtension) && ActivatedByUser(id) && c.extension(from, id) {
		c.switchExtension(world, id, true, done)
		return
	}
	if r, ok := c.m.Get(world, id); ok {
		done(c.m.Enable(world, r.Name))
		return
	}
	e, ok := c.m.lib.Entry(id)
	if !ok {
		done("", fmt.Errorf("no package %q in your library or in %s; /package install %s", id, world, id))
		return
	}
	notice := c.m.AdoptionNotice(world, e.ID)
	if notice == "" && e.Kind != KindMudlet {
		c.m.Activate(world, e.ID, ActivateOptions{}, done)
		return
	}
	con := Consent{World: from, Kind: e.Kind, Name: e.ID, Title: fmt.Sprintf("Add %q to %s?", e.ID, world)}
	var warn []string
	if notice != "" {
		warn = append(warn, notice)
	}
	if e.Kind == KindMudlet {
		warn = append(warn, MudletWarning)
	}
	con.Warn = strings.Join(warn, " ")
	if v := e.Newest(); v != nil {
		con.Source, con.SHA256 = v.Source, v.SHA256
		con.Lines = append(con.Lines, "From your package library: "+e.ID+verText(v.Version))
		if v.Source != "" {
			con.Lines = append(con.Lines, "Installed from: "+v.Source)
		}
		if v.SHA256 != "" {
			con.Lines = append(con.Lines, "sha256 "+v.SHA256)
		}
	}
	c.m.asker().Confirm(con, func(yes bool) {
		if !yes {
			done("", fmt.Errorf("not added: %s was declined", e.ID))
			return
		}
		c.m.Activate(world, e.ID, ActivateOptions{}, done)
	})
}

// approveGlobal makes sure a package may run client-wide: the client-level prompt (7.2) is
// asked unless the user approved it before; then is called with the outcome.
func (c *Commands) approveGlobal(from string, e LibEntry, then func(error)) {
	if e.Kind != KindMudlet && e.Kind != KindWPK {
		then(nil)
		return
	}
	if e.Scope == ScopeGlobal && !e.GlobalApproved.IsZero() {
		then(nil)
		return
	}
	if !allowsScope(e, ScopeGlobal) {
		then(c.m.SetScope(e.ID, ScopeGlobal, true)) // its error says why
		return
	}
	con := Consent{World: from, Kind: e.Kind, Name: e.ID, Title: fmt.Sprintf("Run %q CLIENT-WIDE, for every world?", e.ID), Warn: ClientWideWarning}
	if v := e.Newest(); v != nil {
		con.Source, con.SHA256 = v.Source, v.SHA256
		con.Lines = append(con.Lines, "Package: "+e.ID+verText(v.Version)+" ("+e.Kind+")")
		if v.Signer == "" {
			con.Lines = append(con.Lines, "Nobody has checked this code (it is not signed).")
		}
	}
	con.Lines = append(con.Lines, "To run it in one world instead: /package -w <world> -e "+e.ID)
	c.m.asker().Confirm(con, func(yes bool) {
		if !yes {
			then(fmt.Errorf("%s stays as it was: running it client-wide was declined", e.ID))
			return
		}
		then(c.m.SetScope(e.ID, ScopeGlobal, true))
	})
}

// setGlobal activates or deactivates a package client-wide; a client extension is switched as
// /extensions does.
func (c *Commands) setGlobal(from, id string, on bool, done Done) {
	if IsStdID(id) {
		c.stdSetGlobal(from, id, on, done)
		return
	}
	e, inLib := c.m.lib.Entry(id)
	if (!inLib || e.Kind == KindExtension) && c.extension(from, id) {
		s := LoadExtSwitches(c.m.o.DataDir)
		if err := s.Set("", id, on); err != nil {
			done("", err)
			return
		}
		c.m.o.Extensions.ExtensionSwitched("", id, on)
		c.m.libraryChanged()
		done(fmt.Sprintf("%% %s is %s client-wide.", id, map[bool]string{true: "on", false: "off"}[on]), nil)
		return
	}
	if !inLib {
		done("", fmt.Errorf("no package %q in your library", id))
		return
	}
	if !on {
		if _, ok := c.m.acts.Get("", e.ID); !ok {
			done("", fmt.Errorf("%s is not active client-wide", e.ID))
			return
		}
		if err := c.m.DeactivateGlobal(e.ID); err != nil {
			done("", err)
			return
		}
		c.m.libraryChanged()
		done(fmt.Sprintf("%% %s is no longer active client-wide (its excluded worlds are kept).", e.ID), nil)
		return
	}
	c.approveGlobal(from, e, func(err error) {
		if err != nil {
			done("", err)
			return
		}
		if err := c.m.ActivateGlobal(e.ID); err != nil {
			done("", err)
			return
		}
		c.m.libraryChanged()
		msg := fmt.Sprintf("%% %s is active client-wide.", e.ID)
		if e.Kind == KindMudlet || e.Kind == KindWPK {
			msg += " It waits until this client can run client-wide packages."
		}
		done(msg, nil)
	})
}

// extension reports whether id is one of the client's extensions.
func (c *Commands) extension(world, id string) bool {
	if c.m.o.Extensions == nil {
		return false
	}
	for _, x := range c.m.o.Extensions.Extensions(world) {
		if strings.EqualFold(x.ID, id) {
			return true
		}
	}
	return false
}

// exclude excludes a world from (or includes it again in) a package's client-wide activation, or
// its auto-add rule when it has no client-wide activation (globalOnly: -g was given).
func (c *Commands) exclude(from, id, worldName string, excluded, globalOnly bool, done Done) {
	w, ok := c.m.World(worldName)
	if !ok {
		done("", fmt.Errorf("no world %q", worldName))
		return
	}
	verb := map[bool]string{true: "excluded from", false: "included again in"}[excluded]
	if IsStdID(id) {
		var err error
		if r, ok := c.m.stdGet("", id); ok && (r.ClientWide || globalOnly) {
			err = c.m.stdExclude(id, w, excluded)
		} else {
			err = c.m.SetAutoAddExcluded(id, w, excluded)
		}
		if err != nil {
			done("", err)
			return
		}
		c.m.libraryChanged()
		done(fmt.Sprintf("%% %s is %s %s.", w, verb, id), nil)
		return
	}
	e, inLib := c.m.lib.Entry(id)
	if (!inLib || e.Kind == KindExtension) && c.extension(from, id) {
		s := LoadExtSwitches(c.m.o.DataDir)
		var err error
		if excluded {
			err = s.Set(w, id, false)
		} else {
			err = s.Clear(w, id)
		}
		if err != nil {
			done("", err)
			return
		}
		c.m.o.Extensions.ExtensionSwitched(w, id, s.Enabled(w, id))
		c.m.libraryChanged()
		done(fmt.Sprintf("%% %s is %s %s.", w, verb, id), nil)
		return
	}
	if !inLib {
		done("", fmt.Errorf("no package %q in your library", id))
		return
	}
	if _, ok := c.m.acts.Get("", e.ID); ok || globalOnly {
		if err := c.m.SetGlobalExcluded(e.ID, w, excluded); err != nil {
			done("", err)
			return
		}
		c.m.libraryChanged()
		done(fmt.Sprintf("%% %s is %s %s's client-wide activation.", w, verb, e.ID), nil)
		return
	}
	if !e.AutoAdd.On() && excluded {
		done("", fmt.Errorf("%s is neither active client-wide nor added by a rule; /package -w %s -d %s deactivates it there", e.ID, w, e.ID))
		return
	}
	if err := c.m.lib.SetAutoAddExcluded(e.ID, w, excluded); err != nil {
		done("", err)
		return
	}
	c.m.libraryChanged()
	msg := fmt.Sprintf("%% %s is %s %s's auto-add rule.", w, verb, e.ID)
	if !excluded {
		if added := c.m.GameTypeSettled(w, c.m.gameType(w)); len(added) > 0 {
			msg += " Added there now."
		}
	}
	done(msg, nil)
}

// linkGlobal links a folder as a client-wide package (the client-level prompt first).
func (c *Commands) linkGlobal(from, src string, done Done) {
	abs, err := filepath.Abs(expandHome(strings.TrimSpace(src)))
	if err != nil {
		done("", err)
		return
	}
	a, err := ReadFolder(abs)
	if err != nil {
		done("", err)
		return
	}
	lv, err := c.m.lib.AddLinked(a.Name, KindMudlet, abs, LibVersion{Version: a.Info["version"], Source: abs, Origin: OriginLink, Info: a.Info, Installed: c.m.o.Now().UTC()})
	if err != nil {
		done("", err)
		return
	}
	c.m.libraryChanged()
	c.say(from, fmt.Sprintf("%% Linked %s from %s into your package library (%s).", a.Name, abs, nz(lv.Version, "linked")))
	c.setGlobal(from, a.Name, true, done)
}

// scope changes a package's scope (25 2.1), as a re-activation (Manager.Rescope): to global
// behind the client-level prompt, it leaves its worlds and runs client-wide; to world, it leaves
// its client-wide activation and is added to the -w world when one is given.
func (c *Commands) scope(from, id, to string, worlds []string, done Done) {
	if IsStdID(id) {
		r, ok := c.m.stdGet("", id)
		switch {
		case !ok:
			done("", fmt.Errorf("no package %q in your library", id))
		case to == "":
			scope := ScopeWorld
			if r.ClientWide {
				scope = ScopeGlobal
			}
			done(fmt.Sprintf("%% %s runs with %s scope (it may take: %s).", id, scope, strings.Join(stdScopes(r), ", ")), nil)
		case to == ScopeWorld:
			c.m.stdRescope(id, ScopeWorld, false, worlds, done)
		default:
			c.stdSetGlobal(from, id, true, done)
		}
		return
	}
	e, ok := c.m.lib.Entry(id)
	if !ok {
		done("", fmt.Errorf("no package %q in your library", id))
		return
	}
	switch to {
	case "":
		done(fmt.Sprintf("%% %s runs with %s scope (it may take: %s).", e.ID, e.Scope, strings.Join(scopesOf(e), ", ")), nil)
	case ScopeWorld:
		c.m.Rescope(e.ID, ScopeWorld, false, worlds, done)
	case ScopeGlobal, "client", "client-wide":
		if a, ok := c.m.acts.Get("", e.ID); ok && a.State == StateActive && e.Scope == ScopeGlobal && !e.GlobalApproved.IsZero() {
			done(fmt.Sprintf("%% %s already runs client-wide.", e.ID), nil)
			return
		}
		c.approveGlobal(from, e, func(err error) {
			if err != nil {
				done("", err)
				return
			}
			c.m.Rescope(e.ID, ScopeGlobal, true, nil, done)
		})
	default:
		done("", fmt.Errorf("scope is global or world, not %q", to))
	}
}

func scopesOf(e LibEntry) []string {
	var out []string
	for _, s := range []string{ScopeWorld, ScopeGlobal} {
		if allowsScope(e, s) {
			out = append(out, s)
		}
	}
	return out
}

// ---------------------------------------------------------------- uninstall (D8)

// choice is an uninstall waiting for "here" or "everywhere".
type choice struct {
	world, id string
	keep      bool
}

// uninstall removes a package from world ("here"), or everywhere and from the library. Asked
// with neither while other worlds or a client-wide activation also use it, it asks which (D8).
func (c *Commands) uninstall(from, world, id, how string, keep bool, done Done) {
	if IsStdID(id) {
		c.stdUninstall(from, world, id, how, keep, done)
		return
	}
	e, inLib := c.m.lib.Entry(id)
	inWorld := false
	if world != "" {
		_, inWorld = c.m.Get(world, id)
	}
	if how == "" {
		var others []string
		if inLib {
			for _, w := range c.m.activeIn(e.ID) {
				if SafeWorld(w) != SafeWorld(world) {
					others = append(others, w)
				}
			}
			if g, ok := c.m.acts.Get("", e.ID); ok && g.State == StateActive {
				others = append(others, "client-wide")
			}
		}
		switch {
		case inWorld && len(others) == 0:
			how = "here"
		case !inWorld && inLib && len(others) == 0:
			how = "everywhere" // in the library only
		case !inWorld && inLib:
			done("", fmt.Errorf("%s is not in %s; it is active in %s. /package uninstall %s everywhere removes it from every world and your library", id, nz(world, "this window's world"), strings.Join(others, ", "), id))
			return
		case !inWorld:
			done("", fmt.Errorf("no package %q in %s or in your library", id, nz(world, "this client")))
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
		if !inWorld {
			done("", fmt.Errorf("no package %q in %s (/package list)", id, nz(world, "this world")))
			return
		}
		c.m.RemoveFromWorld(world, id, done)
		return
	}
	if !inLib {
		done("", fmt.Errorf("no package %q in your library", id))
		return
	}
	c.m.UninstallEverywhere(e.ID, keep, func(msg string, err error) {
		c.m.libraryChanged()
		done(msg, err)
	})
}

// ---------------------------------------------------------------- order

// order moves a package in a world's order: <pkg> <n|first|last|before <p>|after <p>>.
func (c *Commands) order(from, world string, pos []string, done Done) {
	if len(pos) < 2 {
		c.say(from, "% /package order [-w <world>] <pkg> <n|first|last|before <pkg>|after <pkg>>")
		return
	}
	id := pos[0]
	r, ok := c.m.Get(world, id)
	if !ok {
		done("", fmt.Errorf("no package %q in %s (/package list)", id, world))
		return
	}
	var others []string
	for _, x := range c.m.List(world) {
		if x.Name != r.Name {
			others = append(others, x.Name)
		}
	}
	find := func(name string) int {
		for i, x := range others {
			if strings.EqualFold(x, name) {
				return i
			}
		}
		return -1
	}
	n := 0
	switch w := strings.ToLower(pos[1]); w {
	case "first":
		n = 1
	case "last":
		n = len(others) + 1
	case "before", "after":
		if len(pos) < 3 {
			c.say(from, "% /package order <pkg> before|after <pkg>")
			return
		}
		i := find(pos[2])
		if i < 0 {
			done("", fmt.Errorf("no package %q in %s", pos[2], world))
			return
		}
		n = i + 1
		if w == "after" {
			n = i + 2
		}
	default:
		v, err := strconv.Atoi(w)
		if err != nil || v < 1 {
			done("", fmt.Errorf("a position is a number from 1, first, last, before <pkg> or after <pkg>; not %q", pos[1]))
			return
		}
		n = v
	}
	if err := c.m.Order(world, r.Name, n); err != nil {
		done("", err)
		return
	}
	var names []string
	for i, x := range c.m.List(world) {
		names = append(names, fmt.Sprintf("%d %s", i+1, x.Name))
	}
	done(fmt.Sprintf("%% Order in %s: %s. It applies when the world's scripts load next.", world, strings.Join(names, ", ")), nil)
}

// ---------------------------------------------------------------- needs, grants, auto-add

// NeedsOverride is the override /package needs and pkg.req needs write (16 2.5, 25 4.1):
// a module's implementation (wpmu, mudlet, any, mudlet|wpmu, optionally @<range>) per Lua module,
// or a mode for every module: "mudlet" (Mudlet's own library for this package), "wpmu"
// (WaypointMU's own, cairn and mudlet-compat; lualib.go) or "isolate" (its
// own copy of every module, shared with no other package).
type NeedsOverride struct {
	Mode string            `json:"mode,omitempty"`
	Lua  map[string]string `json:"lua,omitempty"`
}

// ParseNeeds reads an override (nil: none).
func ParseNeeds(raw json.RawMessage) (NeedsOverride, error) {
	var n NeedsOverride
	if len(raw) == 0 || string(raw) == "null" {
		return n, nil
	}
	err := json.Unmarshal(raw, &n)
	return n, err
}

// validImpl checks a module implementation: wpmu, mudlet, any or a list of them, with an
// optional @version range.
func validImpl(v string) bool {
	impl, rng, _ := strings.Cut(v, "@")
	if strings.ContainsAny(rng, " \t\"'") {
		return false
	}
	for _, x := range strings.Split(impl, "|") {
		switch x {
		case "wpmu", "mudlet", "any":
		default:
			return false
		}
	}
	return impl != ""
}

// ApplyNeeds applies /package needs arguments (<module>=<impl>, mudlet, isolate, reset) to an
// override; it returns nil for an empty override.
func ApplyNeeds(old json.RawMessage, args []string) (json.RawMessage, error) {
	n, err := ParseNeeds(old)
	if err != nil {
		return nil, err
	}
	for _, a := range args {
		switch l := strings.ToLower(a); {
		case l == "reset":
			n = NeedsOverride{}
		case l == LuaMudlet || l == LuaWPMU || l == "isolate":
			n.Mode = l
		case strings.Contains(a, "="):
			k, v, _ := strings.Cut(a, "=")
			k, v = strings.TrimSpace(k), strings.ToLower(strings.TrimSpace(v))
			if k == "" || len(k) > 64 || strings.ContainsAny(k, " \t") {
				return nil, fmt.Errorf("%q is not a module name", k)
			}
			if v == "" || v == "reset" {
				delete(n.Lua, k)
				continue
			}
			if !validImpl(v) {
				return nil, fmt.Errorf("%s=%s: a module's implementation is wpmu, mudlet, any or a list such as mudlet|wpmu, with an optional @<version range>", k, v)
			}
			if n.Lua == nil {
				n.Lua = map[string]string{}
			}
			n.Lua[k] = v
		default:
			return nil, fmt.Errorf("%q: give <module>=<implementation>, mudlet, wpmu, isolate or reset", a)
		}
	}
	if n.Mode == "" && len(n.Lua) == 0 {
		return nil, nil
	}
	return json.Marshal(n)
}

// NeedsText shows an override in one line.
func NeedsText(raw json.RawMessage) string {
	n, err := ParseNeeds(raw)
	if err != nil {
		return "(unreadable: " + err.Error() + ")"
	}
	var parts []string
	if n.Mode != "" {
		parts = append(parts, n.Mode)
	}
	keys := make([]string, 0, len(n.Lua))
	for k := range n.Lua {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, k+"="+n.Lua[k])
	}
	if len(parts) == 0 {
		return "none (what the package declares)"
	}
	return strings.Join(parts, " ")
}

// needs shows or sets a package's runtime needs override: for every world, or with -w for one.
func (c *Commands) needs(from, world string, oneWorld bool, id string, args []string, done Done) {
	e, ok := c.m.lib.Entry(id)
	if !ok {
		done("", fmt.Errorf("no package %q in your library", id))
		return
	}
	var rec *Record
	if world != "" {
		if r, ok := c.m.Get(world, e.ID); ok {
			rec = &r
		}
	}
	if len(args) == 0 {
		c.say(from, fmt.Sprintf("%% %s: runtime needs override for every world: %s", e.ID, NeedsText(e.Needs)))
		if rec != nil {
			c.say(from, fmt.Sprintf("%%   in %s: %s", world, NeedsText(rec.Needs)))
		}
		c.say(from, "%   Its auto-require list and load position are shown once this client resolves runtimes.")
		return
	}
	if oneWorld {
		if rec == nil {
			done("", fmt.Errorf("no package %q in %s", e.ID, world))
			return
		}
		n, err := ApplyNeeds(rec.Needs, args)
		if err != nil {
			done("", err)
			return
		}
		if err := c.m.SetWorldNeeds(world, e.ID, n); err != nil {
			done("", err)
			return
		}
		done(fmt.Sprintf("%% %s's needs in %s: %s. It applies when the world's scripts load next.", e.ID, world, NeedsText(n)), nil)
		return
	}
	n, err := ApplyNeeds(e.Needs, args)
	if err != nil {
		done("", err)
		return
	}
	if err := c.m.SetNeeds(e.ID, n); err != nil {
		done("", err)
		return
	}
	c.m.libraryChanged()
	done(fmt.Sprintf("%% %s's needs in every world: %s. It applies when each world's scripts load next.", e.ID, NeedsText(n)), nil)
}

// grants lists the grants of one package, or of every package, in world.
func (c *Commands) grants(from, world, id string) {
	recs := c.m.List(world)
	if id != "" {
		r, ok := c.m.Get(world, id)
		if !ok {
			c.say(from, fmt.Sprintf("%% No package %q in %s.", id, world))
			return
		}
		recs = []Record{r}
	}
	any := false
	for _, r := range recs {
		if r.Kind == KindStd {
			r.Grants, _ = c.m.stdGrantsOf(world, r.Name)
		}
		if len(r.Grants) == 0 && id == "" {
			continue
		}
		any = true
		c.say(from, fmt.Sprintf("%% %s in %s: %s", r.Name, world, nz(strings.Join(r.Grants, ", "), "no grants beyond its own folder")))
	}
	if !any {
		c.say(from, fmt.Sprintf("%% No package in %s holds a grant beyond its own folder.", world))
	}
}

// RuleText shows an auto-add rule.
func RuleText(r *AutoAddRule) string {
	s := "off"
	switch {
	case r == nil:
	case r.All:
		s = "all worlds"
	case len(r.GameTypes) > 0:
		s = "worlds of game type " + strings.Join(r.GameTypes, ", ")
	}
	if r != nil && len(r.Excluded) > 0 {
		s += " (not " + strings.Join(r.Excluded, ", ") + ")"
	}
	return s
}

// ParseRule reads off, all or <type>[,<type>...] (nil: off).
func ParseRule(s string) (*AutoAddRule, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "":
		return nil, errors.New("give off, all or game types (" + gameTypeHint() + ")")
	case "off", "none":
		return nil, nil
	case "all", "*", "every", "everywhere":
		return &AutoAddRule{All: true}, nil
	}
	r := &AutoAddRule{}
	for _, t := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		if !validRuleType(t) {
			return nil, fmt.Errorf("%q is not a game type or family (%s)", t, gameTypeHint())
		}
		r.GameTypes = addKey(r.GameTypes, t)
	}
	return r, nil
}

// autoAdd shows or sets a package's auto-add rule (25 1.1a, D2). Turning one on lists the worlds
// it adds the package to now and asks once.
func (c *Commands) autoAdd(from, id, spec string, done Done) {
	e, ok := c.m.lib.Entry(id)
	if (!ok || e.Kind == KindExtension) && ActivatedByUser(id) && c.extension(from, id) {
		c.extensionRule(from, id, spec, done)
		return
	}
	if !ok {
		done("", fmt.Errorf("no package %q in your library", id))
		return
	}
	if strings.TrimSpace(spec) == "" {
		done(fmt.Sprintf("%% %s's auto-add rule: %s.", e.ID, RuleText(e.AutoAdd)), nil)
		return
	}
	rule, err := ParseRule(spec)
	if err != nil {
		done("", err)
		return
	}
	set := func() {
		if err := c.m.lib.SetAutoAdd(e.ID, rule); err != nil {
			done("", err)
			return
		}
		c.m.libraryChanged()
		e2, _ := c.m.lib.Entry(e.ID)
		msg := fmt.Sprintf("%% %s's auto-add rule: %s.", e.ID, RuleText(e2.AutoAdd))
		if rule.On() {
			var added []string
			for _, w := range c.m.WorldNames() {
				if n := c.m.GameTypeSettled(w, c.m.gameType(w)); len(n) > 0 {
					added = append(added, w)
				}
			}
			if len(added) > 0 {
				msg += " Added to " + strings.Join(added, ", ") + "."
			}
			msg += " New worlds that match get it too."
		}
		done(msg, nil)
	}
	if !rule.On() {
		set()
		return
	}
	if err := ruleAllowed(e); err != nil {
		done("", err)
		return
	}
	var worlds []string
	for _, w := range c.m.WorldNames() {
		if _, has := c.m.Get(w, e.ID); has {
			continue
		}
		r := *rule
		if e.AutoAdd != nil {
			r.Excluded = e.AutoAdd.Excluded
		}
		if r.Matches(w, c.m.gameType(w)) {
			worlds = append(worlds, w)
		}
	}
	if len(worlds) == 0 && e.Kind != KindMudlet {
		set()
		return
	}
	con := Consent{World: from, Kind: e.Kind, Name: e.ID, Title: fmt.Sprintf("Add %q to every matching world (%s)?", e.ID, RuleText(rule))}
	if e.Kind == KindMudlet {
		con.Warn = MudletWarning
	}
	if len(worlds) > 0 {
		con.Lines = append(con.Lines, "It is added now to: "+strings.Join(worlds, ", "))
	} else {
		con.Lines = append(con.Lines, "No world matches now.")
	}
	con.Lines = append(con.Lines, "Each world runs its own copy, confined to that world, and new worlds that match get it too.")
	c.m.asker().Confirm(con, func(yes bool) {
		if !yes {
			done("", fmt.Errorf("%s's rule stays %s", e.ID, RuleText(e.AutoAdd)))
			return
		}
		set()
	})
}

// ruleAllowed is SetAutoAdd's check, before anything is asked.
func ruleAllowed(e LibEntry) error {
	if e.Kind != KindMudlet && e.Kind != KindWPK {
		return fmt.Errorf("%s is a %s, not a package worlds run", e.ID, e.Kind)
	}
	if e.Trust == TrustGame {
		return fmt.Errorf("%s was delivered by a game: it cannot be added to worlds by a rule", e.ID)
	}
	return nil
}

// ---------------------------------------------------------------- listing

func (c *Commands) list(from, world string) {
	recs := c.m.List(world)
	if len(recs) == 0 {
		c.say(from, "% No packages in "+world+". /package install <name|file|url>, /package -l for your library, /mudletrepo to browse Mudlet's repository.")
	} else {
		c.say(from, fmt.Sprintf("%% Packages in %s, in load order:", world))
		for i, r := range recs {
			st, why := c.m.ActivationState(world, r.Name)
			if why != "" && st != ActRunning {
				st += ": " + why
			}
			how := r.Origin
			if r.Linked {
				how = "linked " + r.Path
			}
			if len(r.AdoptedFrom) > 0 {
				how += ", delivered by the game of " + strings.Join(r.AdoptedFrom, ", ")
			} else if r.Trust == TrustGame {
				how += ", delivered by this world's game"
			}
			if r.Origin == "rule" {
				how = "added by its rule"
			}
			c.say(from, fmt.Sprintf("%%   %2d %-24s %-8s %-7s %s (%s)", i+1, r.Name, nz(r.Version, "-"), r.Kind, st, how))
		}
	}
	var here []string
	for _, a := range c.m.acts.List("") {
		if a.On(world) {
			here = append(here, a.ID)
		}
	}
	if len(here) > 0 {
		c.say(from, "%   Client-wide packages acting here: "+strings.Join(here, ", "))
	}
}

func (c *Commands) listGlobal(from string) {
	acts := c.m.acts.List("")
	exts := []ExtInfo{}
	if c.m.o.Extensions != nil {
		exts = c.m.o.Extensions.Extensions("")
	}
	if len(acts) == 0 && len(exts) == 0 {
		c.say(from, "% Nothing is active client-wide. /package -g -e <pkg> activates a library package client-wide.")
		return
	}
	c.say(from, "% Client-wide:")
	seen := map[string]bool{}
	for _, a := range acts {
		seen[strings.ToLower(a.ID)] = true
		st := "active"
		if a.State != StateActive {
			st = "inactive"
			if len(a.Included) > 0 {
				st += ", runs in " + strings.Join(a.Included, ", ")
			}
		}
		line := fmt.Sprintf("%%   %-24s %s", a.ID, st)
		if len(a.Excluded) > 0 {
			line += " (not " + strings.Join(a.Excluded, ", ") + ")"
		}
		c.say(from, line)
	}
	for _, x := range exts {
		if seen[strings.ToLower(x.ID)] {
			continue
		}
		c.say(from, fmt.Sprintf("%%   %-24s %s (extension)", x.ID, map[bool]string{true: "on", false: "off"}[x.Global]))
	}
}

func (c *Commands) listLibrary(from string) {
	items := c.m.LibraryItems()
	if len(items) == 0 {
		c.say(from, "% Your package library is empty. /package install <name|file|url>.")
		return
	}
	c.say(from, "% Your package library:")
	for _, it := range items {
		ver := "-"
		if v := it.Newest(); v != nil {
			ver = nz(v.Version, v.Key)
		}
		where := "-"
		var parts []string
		if len(it.ActiveIn) > 0 {
			parts = append(parts, strings.Join(it.ActiveIn, ", "))
		}
		if it.Global != nil && it.Global.State == StateActive {
			g := "client-wide"
			if len(it.Global.Excluded) > 0 {
				g += " (not " + strings.Join(it.Global.Excluded, ", ") + ")"
			}
			parts = append(parts, g)
		}
		if len(parts) > 0 {
			where = strings.Join(parts, "; ")
		}
		var tags []string
		if it.Trust == TrustGame {
			tags = append(tags, "game")
		}
		if it.Trust == TrustOfficial {
			tags = append(tags, "built-in")
		}
		if it.Pinned != "" {
			tags = append(tags, "pinned "+it.Pinned)
		}
		if it.AutoAdd.On() {
			tags = append(tags, "rule: "+RuleText(it.AutoAdd))
		}
		tag := ""
		if len(tags) > 0 {
			tag = " [" + strings.Join(tags, "; ") + "]"
		}
		c.say(from, fmt.Sprintf("%%   %-24s %-8s %-9s %-6s %-10s %s%s", it.ID, ver, it.Kind, it.Scope, it.State, where, tag))
	}
}

func (c *Commands) info(from, world, name string) {
	if IsStdID(name) {
		c.stdInfo(from, world, name)
		return
	}
	e, inLib := c.m.lib.Entry(name)
	var r Record
	inWorld := false
	if world != "" {
		r, inWorld = c.m.Get(world, name)
	}
	if !inLib && !inWorld {
		left := ""
		if world != "" {
			left = ownedText(c.m.Owned(world, name))
		}
		c.say(from, fmt.Sprintf("%% %s is not in your library%s.%s", name, map[bool]string{true: " or in " + world, false: ""}[world != ""], left))
		return
	}
	add := func(k, v string) {
		if strings.TrimSpace(v) != "" {
			c.say(from, fmt.Sprintf("%%   %-10s %s", k+":", v))
		}
	}
	if inLib {
		c.say(from, fmt.Sprintf("%% %s (%s package)", e.ID, e.Kind))
		add("scope", e.Scope+" (may take: "+strings.Join(scopesOf(e), ", ")+")")
		add("trust", e.Trust)
		add("library", c.m.LibraryState(e.ID))
		var vs []string
		for _, v := range c.m.Versions(e.ID) {
			s := nz(v.Version, v.Key)
			if v.Linked {
				s += " (linked " + v.Path + ")"
			}
			if len(v.OriginWorlds) > 0 {
				s += " (delivered by the game of " + strings.Join(v.OriginWorlds, ", ") + ")"
			}
			vs = append(vs, s)
		}
		add("versions", strings.Join(vs, ", "))
		add("active in", strings.Join(c.m.activeIn(e.ID), ", "))
		if g, ok := c.m.acts.Get("", e.ID); ok {
			s := map[bool]string{true: "active", false: "inactive"}[g.State == StateActive]
			if len(g.Excluded) > 0 {
				s += " (not " + strings.Join(g.Excluded, ", ") + ")"
			}
			add("client-wide", s)
		}
		add("auto-add", map[bool]string{true: RuleText(e.AutoAdd), false: ""}[e.AutoAdd != nil])
		add("pinned", e.Pinned)
		if e.Suspended {
			add("suspended", "by "+e.SuspendedBy)
		}
		if len(e.Needs) > 0 {
			add("needs", NeedsText(e.Needs))
		}
		add("settings", c.settingsSummary(world, e))
	} else {
		c.say(from, fmt.Sprintf("%% %s (%s package)", r.Name, r.Kind))
	}
	if !inWorld {
		return
	}
	c.say(from, fmt.Sprintf("%%   in %s:", world))
	add("title", firstLine(r.Info["title"]))
	add("version", r.Version)
	add("author", firstLine(r.Info["author"]))
	add("from", r.Origin+" "+r.Source)
	add("folder", r.Path)
	add("sha256", r.SHA256)
	add("signed by", r.Signer)
	if r.Kind == KindMudlet && r.Signer == "" {
		add("signature", "unsigned (Mudlet packages carry no signature)")
	}
	st, why := c.m.ActivationState(world, r.Name)
	if why != "" {
		st += ": " + why
	}
	add("state", st)
	if len(r.AdoptedFrom) > 0 {
		add("adopted", "delivered by the game of "+strings.Join(r.AdoptedFrom, ", "))
	}
	add("installed", r.Installed.Format("2006-01-02 15:04"))
	add("grants", strings.Join(r.Grants, ", "))
	if len(r.Needs) > 0 {
		add("needs here", NeedsText(r.Needs))
	}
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
		c.say(from, "%   description:")
		for i, l := range strings.Split(d, "\n") {
			if i >= 12 {
				c.say(from, "%     ...")
				break
			}
			c.say(from, "%     "+l)
		}
	}
}

// gameTypeHint lists what a rule may name: every game kind, the families and other.
func gameTypeHint() string {
	var n []string
	for _, k := range session.GameKinds {
		n = addKey(n, k.Family)
	}
	return strings.TrimSuffix(session.GameTypeNames(), ", auto") + "; families: " + strings.Join(n, ", ")
}

// ---------------------------------------------------------------- packages that are client extensions

// deactivate takes a package out of action in world; a package the user activates that is a
// client extension (cmcp-0.2) is switched off there.
func (c *Commands) deactivate(world, from, id string, done Done) {
	if e, inLib := c.m.lib.Entry(id); (!inLib || e.Kind == KindExtension) && ActivatedByUser(id) && c.extension(from, id) {
		c.switchExtension(world, id, false, done)
		return
	}
	done(c.m.Deactivate(world, id))
}

// switchExtension activates (or deactivates) an extension the user activates in one world, or
// in every world when world is "" (its "all worlds" rule); the client applies it now
// (ExtensionSwitched: cmcp-0.2 declares CMCP to a connected world with Core.Supports.Add, or
// withdraws it).
func (c *Commands) switchExtension(world, id string, on bool, done Done) {
	s := LoadExtSwitches(c.m.o.DataDir)
	if err := s.Set(world, id, on); err != nil {
		done("", err)
		return
	}
	if c.m.o.Extensions != nil {
		c.m.o.Extensions.ExtensionSwitched(world, id, s.Enabled(world, id))
	}
	c.m.libraryChanged()
	where := "in every world (its auto-add rule is all worlds; /package -x <world> " + id + " leaves one out)"
	if world != "" {
		where = "in " + world
	}
	state := map[bool]string{true: "active", false: "off"}[on]
	msg := fmt.Sprintf("%% %s is %s %s.", id, state, where)
	if on && id == CmcpPackage {
		msg += " A connected world declares CMCP now; the others when they connect."
	}
	done(msg, nil)
}

// libExtension reports whether name is a client extension shipped as a script library (cmcp-0.2,
// wpmu-ui): /package install fetches it through the client's library store, not the package
// registry.
func (c *Commands) libExtension(from, name string) bool {
	return c.m.o.Libraries != nil && !isURL(name) && !fileExists(expandHome(name)) && c.extension(from, name)
}

// installExtension installs a client extension that is a script library (asking first, with its
// version, size and licence; an explicit install asks again even after an earlier "not now"),
// then the libraries its manifest needs, then activates it: in world, or in every world when
// world is "" (-g). activate false (-n) installs only.
func (c *Commands) installExtension(from, world, id string, activate bool, done Done) {
	l := c.m.o.Libraries
	then := func(dir string) {
		if err := CheckExtManifest(id, dir); err != nil {
			done("", err)
			return
		}
		c.installNeeds(from, id, dir, func(note string) {
			if !activate || !ActivatedByUser(id) {
				msg := "% " + id + " is installed."
				if ActivatedByUser(id) {
					msg += " /package -e " + id + " activates it in a world, -g -e in every world."
				}
				done(strings.TrimSpace(msg+" "+note), nil)
				return
			}
			c.switchExtension(world, id, true, func(msg string, err error) {
				if err != nil {
					done(msg, err)
					return
				}
				done(strings.TrimSpace("% "+id+" is installed. "+strings.TrimPrefix(msg, "% ")+" "+note), nil)
			})
		})
	}
	if l.Usable(id) {
		then(c.extensionDir(from, id))
		return
	}
	l.Lookup(id, func(mi pkg.Missing, err error) {
		if err != nil {
			done("", fmt.Errorf("%s could not be looked up: %v", id, err))
			return
		}
		con := Consent{World: from, Kind: KindExtension, Name: id, Title: fmt.Sprintf("Install %s?", id),
			Source: mi.Release.URL, SHA256: mi.Release.SHA256, Size: mi.Release.Size}
		if mi.Entry.Title != "" {
			con.Lines = append(con.Lines, mi.Entry.Title)
		}
		con.Lines = append(con.Lines, fmt.Sprintf("%s %s, %d KiB, %s", id, mi.Release.Version, (mi.Release.Size+1023)/1024, nz(mi.Release.Licence, mi.Entry.Licence)))
		if mi.Release.URL != "" {
			con.Lines = append(con.Lines, "From: "+mi.Release.URL)
		}
		if activate && ActivatedByUser(id) {
			w := world
			if w == "" {
				w = "every world"
			}
			con.Lines = append(con.Lines, "It is activated in "+w+" once installed.")
		}
		c.m.asker().Confirm(con, func(yes bool) {
			if !yes {
				done("", fmt.Errorf("not installed: %s was declined", id))
				return
			}
			l.Fetch(mi, func(f pkg.Found, err error) {
				if err != nil {
					done("", fmt.Errorf("%s was not installed: %v", id, err))
					return
				}
				then(nz(f.Dir, c.extensionDir(from, id)))
			})
		})
	})
}

// extensionDir is where the client loads an installed extension from ("" unknown).
func (c *Commands) extensionDir(from, id string) string {
	if c.m.o.Extensions == nil {
		return ""
	}
	for _, x := range c.m.o.Extensions.Extensions(from) {
		if strings.EqualFold(x.ID, id) {
			return x.Dir
		}
	}
	return ""
}

// installNeeds installs the libraries an extension's manifest needs (25 4.5: wpmu-ui comes only
// as such a dependency), each with its own question; next gets a note about any left missing.
func (c *Commands) installNeeds(from, id, dir string, next func(note string)) {
	m, _ := ReadExtManifest(dir)
	var missing []string
	for _, n := range m.Needs.Libs {
		if n = strings.TrimSpace(n); n != "" && !c.m.o.Libraries.Usable(n) {
			missing = append(missing, n)
		}
	}
	var step func(i int, left []string)
	step = func(i int, left []string) {
		if i == len(missing) {
			if len(left) == 0 {
				next("")
				return
			}
			next(fmt.Sprintf("It needs %s, not installed (/lib install %s).", strings.Join(left, ", "), strings.Join(left, " ")))
			return
		}
		n := missing[i]
		c.m.o.Libraries.Offer(n, id+" needs the "+n+" library.", func(r string) {
			if r != "installed" && r != "ok" {
				left = append(left, n)
			}
			step(i+1, left)
		})
	}
	step(0, nil)
}

// extensionRule is /package autoadd for an extension the user activates (cmcp-0.2): its rule is
// "all worlds" (its every-world activation on) or off (only the worlds it was added to by hand).
func (c *Commands) extensionRule(from, id, spec string, done Done) {
	s := LoadExtSwitches(c.m.o.DataDir)
	text := func() string {
		if s.GlobalOn(id) {
			if ex := excludedOf(s, id); len(ex) > 0 {
				return "all worlds (not " + strings.Join(ex, ", ") + ")"
			}
			return "all worlds"
		}
		return "off"
	}
	if strings.TrimSpace(spec) == "" {
		done(fmt.Sprintf("%% %s's auto-add rule: %s.", id, text()), nil)
		return
	}
	rule, err := ParseRule(spec)
	if err != nil {
		done("", err)
		return
	}
	if rule != nil && !rule.All {
		done("", fmt.Errorf("%s's rule is all worlds or off (game types are not offered for it)", id))
		return
	}
	if err := s.Set("", id, rule != nil); err != nil {
		done("", err)
		return
	}
	if c.m.o.Extensions != nil {
		c.m.o.Extensions.ExtensionSwitched("", id, rule != nil)
	}
	c.m.libraryChanged()
	done(fmt.Sprintf("%% %s's auto-add rule: %s.", id, text()), nil)
}

// excludedOf lists the worlds an extension is switched off in.
func excludedOf(s *ExtSwitches, id string) []string {
	var out []string
	for w, sw := range s.Worlds {
		if on, ok := sw[id]; ok && !on {
			out = append(out, w)
		}
	}
	sort.Strings(out)
	return out
}
