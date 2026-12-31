// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// Installing and updating the standard's packages: the manager prepares a plan off the loop,
// the player is asked with the same dialog or text prompt as for any package, and the plan is
// committed with exactly what they agreed to.
//
// The c/waypointmu/* namespace is reserved: such a package is taken only when it is certified
// under the configured root, by its repository or by its own signature. This matters most for
// the replacement of a package in a retired format, which inherits the old one's grants,
// settings and data: only a certified repository may supply it.

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg"
)

// reservedNamespace is the namespace only the configured root vouches for.
const reservedNamespace = "c/waypointmu/"

type stdPlan struct {
	p         *gmcpkg.Pending
	main      gmcpkg.Change
	developer bool
}

func (m *Manager) connectRepository(ctx context.Context) error {
	m.reg.conn.Lock() // a listing and the details read with it connect at the same time
	defer m.reg.conn.Unlock()
	err := (&pkg.Libs{Home: m.o.DataDir, HTTP: m.o.Std.HTTP}).Connect(ctx)
	if errors.Is(err, pkg.ErrNoRepository) {
		return nil
	}
	return err
}

// certifiedSource reports whether a source's repository is certified under the configured root.
func certifiedSource(ctx context.Context, g *gmcpkg.Manager, name string) bool {
	sources, err := g.Sources()
	if err != nil || name == "" {
		return false
	}
	for _, s := range sources {
		if s.Name == name {
			if s.Unverified {
				return false
			}
			info, err := g.InspectSource(ctx, s.Location)
			return err == nil && info.Certified
		}
	}
	return false
}

// checkReserved refuses a plan that would put in place a c/waypointmu/* package nothing the
// configured root vouches for.
func checkReserved(ctx context.Context, g *gmcpkg.Manager, p *gmcpkg.Pending) error {
	for _, c := range p.Plan.Changes {
		if c.Action == gmcpkg.ActionRefused || !strings.HasPrefix(c.ID, reservedNamespace) {
			continue
		}
		ok := certifiedSource(ctx, g, c.Source)
		if c.Source == "" {
			ok = c.Trust == gmcpkg.Sole // an opened file the root's key signed
		}
		if c.Replaces != "" {
			ok = certifiedSource(ctx, g, c.Source)
			if c.Source == "" { // already installed: it must have come from a certified listing
				r, err := g.Get("", c.ID)
				ok = err == nil && r.Listed
			}
		}
		if !ok {
			return fmt.Errorf("%s is refused: the waypointmu/ names are reserved for packages certified by the root this client trusts", c.ID)
		}
	}
	return nil
}

// stdPrepare plans an install by name, file or address. It blocks: call it off the loop.
func (m *Manager) stdPrepare(ctx context.Context, arg string) (stdPlan, error) {
	var out stdPlan
	g, err := m.Std()
	if err != nil {
		return out, err
	}
	ov, err := g.Overview()
	if err != nil {
		return out, err
	}
	if IsStdFile(arg) || isURL(arg) {
		// what it needs may come from the configured repository; without it the file still opens
		_ = m.connectRepository(ctx)
		if out.p, err = g.PrepareFiles(ctx, gmcpkg.FileRequest{Paths: []string{arg}, NoActivate: true}); err != nil {
			return out, err
		}
		// developer mode runs what nothing vouches for, after saying so
		if ov.Developer {
			unchecked := slices.ContainsFunc(out.p.Plan.Changes, func(c gmcpkg.Change) bool {
				return c.HasCode && !c.Trust.RunsCode() && !c.CanTrustFile
			})
			// the same file again: installed while developer mode was off, it does not run yet
			if unchecked || len(out.p.Plan.Changes) == 0 {
				p, err := g.PrepareFiles(ctx, gmcpkg.FileRequest{Paths: []string{arg}, NoActivate: true, Unverified: true})
				if err != nil {
					return out, err
				}
				if unchecked || slices.ContainsFunc(p.Plan.Changes, func(c gmcpkg.Change) bool {
					r, ok := m.stdGet("", c.ID)
					return c.HasCode && ok && !r.Path.RunsCode()
				}) {
					out.p, out.developer = p, true
				}
			}
		}
	} else {
		if err := m.connectRepository(ctx); err != nil {
			return out, err
		}
		if out.p, err = g.PrepareInstall(ctx, gmcpkg.Request{ID: arg, NoActivate: true}); err != nil {
			return out, err
		}
	}
	if err := checkReserved(ctx, g, out.p); err != nil {
		return out, err
	}
	// a file or an address names no id until it is read: the plan says whether it touches a managed package
	return out, m.managedPlan(out, "installed or changed")
}

// stdInstall installs a package by name, file or address, asking first.
func (m *Manager) stdInstall(q Request, arg string, done Done) {
	if !isURL(arg) && IsStdFile(arg) {
		abs, err := filepath.Abs(arg)
		if err != nil {
			done.call("", err)
			return
		}
		arg = abs
	}
	key := "\x00std\x00" + arg
	if m.busy[key] {
		done.call("", fmt.Errorf("%s is still being installed", arg))
		return
	}
	m.busy[key] = true
	finish := Done(func(msg string, err error) {
		delete(m.busy, key)
		if err != nil {
			m.step(StepEvent{Arg: arg, Step: StepFailed, Error: err.Error()})
		} else {
			m.step(StepEvent{Arg: arg, Step: StepDone, Detail: msg})
		}
		done.call(msg, err)
	})
	m.step(StepEvent{Arg: arg, Step: StepResolving})
	run(m, func(ctx context.Context) (stdPlan, error) { return m.stdPrepare(ctx, arg) }, func(p stdPlan, err error) {
		if err != nil {
			finish("", fmt.Errorf("%s: %w", arg, err))
			return
		}
		from := ""
		if IsStdFile(arg) || isURL(arg) {
			from = arg
		}
		for _, c := range p.p.Plan.Changes {
			if c.Action != gmcpkg.ActionRefused {
				m.step(StepEvent{Arg: arg, Step: StepDownloaded, ID: c.ID, Title: c.Title, Version: c.Version, Dependency: c.Dependency, Size: int64(c.Download)})
			}
		}
		m.stdAsk(q, p, from, finish)
	})
}

// stdAsk shows a plan and commits it on yes.
func (m *Manager) stdAsk(q Request, plan stdPlan, from string, done Done) {
	if err := m.managedPlan(plan, "installed or changed"); err != nil {
		done.call("", err)
		return
	}
	changes := plan.p.Plan.Changes
	if err := m.refuseDesktop(changes); err != nil {
		done.call("", err)
		return
	}
	if !plan.p.Plan.Installable() {
		for _, c := range changes {
			if c.Action == gmcpkg.ActionRefused {
				done.call("", errors.New(nz(c.File, c.ID)+": "+c.Error))
				return
			}
		}
		// nothing to change: it is installed already
		id := nz(q.Arg, from)
		if healed := m.healLibrary(); healed != "" {
			done.call(healed, nil)
			return
		}
		if r, ok := m.stdGet("", id); ok && !q.LibraryOnly && q.World != "" && r.Kind == "world" && !r.ClientWide {
			done.call(m.stdEnable(q.World, id))
			return
		}
		done.call("% "+id+" is installed already; there is nothing to change.", nil)
		return
	}
	i := slices.IndexFunc(changes, func(c gmcpkg.Change) bool { return !c.Dependency && c.Action != gmcpkg.ActionRefused })
	if i < 0 {
		i = len(changes) - 1
	}
	main := changes[i]
	con := m.stdConsentText(q, plan, main, from)
	m.step(StepEvent{Arg: nz(q.Arg, from), Step: StepAsking, ID: main.ID, Title: main.Title, Detail: con.Title})
	m.askerFor(q.Asker).Confirm(con, func(yes bool) {
		if !yes {
			done.call("", fmt.Errorf("not installed: %s was declined", main.ID))
			return
		}
		m.stdCommit(q, plan, main, from, done)
	})
}

// stdConsentText is the question for a plan, from the manager's own reading of the packages.
func (m *Manager) stdConsentText(q Request, plan stdPlan, main gmcpkg.Change, from string) Consent {
	verb := "Install"
	switch main.Action {
	case gmcpkg.ActionUpdate:
		verb = "Update"
	case gmcpkg.ActionOlder:
		verb = "Go back to an older"
	}
	where := q.where()
	clientOnly := main.Kind == "extension"
	switch {
	case clientOnly:
		where = "your library (it runs client-wide: switch it on after)"
	case main.Kind != "world":
		where = "your library"
	}
	if q.upgrade() {
		where = "every world that has it"
	}
	c := Consent{World: q.World, Kind: KindStd, Name: main.ID, Source: nz(from, main.Source), Size: int64(main.Download),
		Title: fmt.Sprintf("%s %q %s (%s) in %s?", verb, nz(main.Title, main.ID), main.Version, main.ID, where)}
	add := func(format string, a ...any) { c.Lines = append(c.Lines, fmt.Sprintf(format, a...)) }
	warn0 := ""
	if main.Action == gmcpkg.ActionOlder && m.SignedByWaypointMU(gmcpkg.Installed{ID: main.ID, Path: main.Trust}) {
		warn0 = main.ID + " is WaypointMU's: an older release of it runs with the same trust as the current one, faults since fixed included."
	}
	if from != "" {
		add("From: %s", from)
	} else if main.Source != "" {
		add("From the repository %s", main.Source)
	}
	if main.Replaces != "" {
		add("Replaces the retired-format package; your choices, settings, data and the permissions it also asks for move over")
	}
	if main.From != "" {
		add("Replaces version %s", main.From)
	}
	if main.Description != "" {
		add("%s", firstLine(main.Description))
	}
	if main.Publisher != "" {
		add("Publisher: %s", main.Publisher)
	}
	if main.Signer != "" {
		add("Signed with key %.16s (%s)", main.Signer, main.Trust)
	} else {
		add("Not signed (%s)", main.Trust)
	}
	if main.Scan != "" {
		add("%s", main.Scan)
	}
	for _, x := range plan.p.Plan.Changes {
		if s := inputFlowLine(x.InputFlow); s != "" {
			add("%s", s)
		}
	}
	if main.License != "" {
		add("Licence: %s", main.License)
	}
	for _, x := range plan.p.Plan.Changes {
		if x.Converted != nil {
			c.Lines = append(c.Lines, convertedLines(x)...)
		}
	}
	var warn []string
	if warn0 != "" {
		warn = append(warn, warn0)
	}
	for _, x := range plan.p.Plan.Changes {
		if x.Dependency {
			add("Also installs %s %s", x.ID, x.Version)
		}
		for _, ask := range x.Permissions {
			how := "asked when it is first used"
			switch {
			case ask.Granted:
				how = "already allowed"
			case stdInstallGrants(ask.Name) || ask.Name == "media":
				how = "allowed by installing"
			}
			add("May ask to %s (%s): %s", engineWording(ask.Name), how, ask.Reason)
		}
		if x.Takeover != nil && x.Replaces == "" {
			warn = append(warn, x.ID+" COMES FROM SOMEONE ELSE than the installed one: it does not get that one's data, settings or permissions.")
		}
		if len(x.UsesCodeOf) > 0 {
			base := strings.Join(x.UsesCodeOf, " and ")
			add("%s uses the code of %s, which runs with the rights of %s", x.ID, base, base)
		}
		switch {
		case x.NeedsRun && !x.FullAccess:
			warn = append(warn, x.ID+" runs its code (in a sandbox).")
		case x.NeedsRun:
			warn = append(warn, x.ID+" runs with FULL access to this computer, in every world: it is not sandboxed.")
		case x.CanTrustFile:
			warn = append(warn, "Nobody you trust vouches for "+x.ID+": saying yes trusts its author's key for it, and runs its code.")
			if x.OldSigner != "" {
				warn = append(warn, "ITS AUTHOR KEY CHANGED since you last trusted it.")
			}
		case x.HasCode && !x.Trust.RunsCode():
			warn = append(warn, x.ID+" is installed but its code will NOT run: nothing vouches for it.")
		}
	}
	if slices.ContainsFunc(plan.p.Plan.Changes, func(x gmcpkg.Change) bool { return x.HasCode && x.Trust == gmcpkg.DataOnly }) && m.trustListExpired() {
		add("Note: there is no current trust list, so certificates and approvals do not count until it is refreshed.")
	}
	if plan.developer {
		warn = append(warn, "Developer mode: this file is not checked at all.")
	}
	for _, w := range plan.p.Plan.Warnings {
		add("Note: %s", w)
	}
	c.Warn = strings.Join(warn, " ")
	return c
}

// stdInstallGrants reports a declared permission that saying yes to the install question gives.
// The rest are asked for at first use. gmcp:supports is among them: a widget asks the game for its
// data as it starts, before there is anything the player could be asked about.
func stdInstallGrants(name string) bool {
	if n, ok := strings.CutPrefix(name, gmcpkg.EnginePlatform+"/gmcp:"); ok && n != "supports" {
		return true // sending a GMCP message the package names (or a prefix of them)
	}
	return name == "send" || name == "lines" || name == gmcpkg.EnginePermission(string(perm.GMCPSupports)) ||
		strings.HasPrefix(name, gmcpkg.EnginePlatform+"/command:")
}

func engineWording(name string) string {
	if name == "worlds:all" {
		// what a package hears of your typing is "input", asked separately
		return "see and act in EVERY world you play"
	}
	return perm.Wording(engineCap(name))
}

// stdCommit puts an agreed plan in place, switches the package on where it was asked for, and
// puts the old version back if the new one does not start.
func (m *Manager) stdCommit(q Request, plan stdPlan, main gmcpkg.Change, from string, done Done) {
	if err := m.managedPlan(plan, "installed or changed"); err != nil {
		done.call("", err)
		return
	}
	g, err := m.Std()
	if err != nil {
		done.call("", err)
		return
	}
	approve := gmcpkg.Approval{Grant: map[string][]string{}}
	for _, c := range plan.p.Plan.Changes {
		// only the certified replacement of a retired package inherits what another had: a
		// different author's package of the same name starts with nothing
		if c.Replaces != "" {
			approve.TakeOver = append(approve.TakeOver, c.ID)
		}
		if c.NeedsRun {
			approve.Run = append(approve.Run, c.ID)
		}
		if c.CanTrustFile {
			approve.TrustFile = append(approve.TrustFile, c.ID)
		}
		for _, ask := range c.Permissions {
			if stdInstallGrants(ask.Name) {
				approve.Grant[c.ID] = append(approve.Grant[c.ID], ask.Name)
			}
		}
	}
	// what the person chose before, which an update would otherwise set again
	old, had := m.stdGet("", main.ID)
	// stop what changes, and what uses a library that changes, so it loads the new one
	running := map[string][]string{}
	var changed []string
	for _, c := range plan.p.Plan.Changes {
		running[c.ID] = m.stdStopAll(c.ID, false)
		if c.Action != gmcpkg.ActionNew {
			changed = append(changed, c.ID)
		}
	}
	for _, id := range m.stdDependants(changed) {
		if _, done := running[id]; !done {
			running[id] = m.stdStopAll(id, false)
		}
	}
	restart := func() []error {
		var errs []error
		for id, worlds := range running {
			for _, w := range worlds {
				if err := m.stdStart(w, id, nil); err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", id, err))
				}
			}
		}
		return errs
	}
	for _, c := range plan.p.Plan.Changes {
		if c.Action != gmcpkg.ActionRefused {
			m.step(StepEvent{Arg: nz(q.Arg, from), Step: StepInstalling, ID: c.ID, Title: c.Title, Version: c.Version, Dependency: c.Dependency})
		}
	}
	installed, err := plan.p.Commit(approve)
	m.stdChanged()
	if err != nil {
		restart()
		done.call("", fmt.Errorf("%s was not installed: %w", main.ID, err))
		return
	}
	installed = m.dropManagedDeps(g, main.ID, installed)
	for _, r := range installed {
		if loaded, err := g.Load(r.World, r.ID); err == nil && len(loaded.Manifest.Scopes) > 0 {
			_ = m.stdSetOption(r.ID, "scopes", loaded.Manifest.Scopes)
		}
		switch {
		case r.ID == main.ID && main.Replaces != "":
		case r.ID == main.ID && from != "":
			_ = m.stdSetOption(r.ID, "from", from)
		case r.ID == main.ID:
			_ = m.stdSetOption(r.ID, "from", nil)
		}
		// a package that may be used either way starts out as a world package
		if r.ClientWide && r.Kind != "extension" && !(had && old.ID == r.ID && old.ClientWide) {
			_ = g.SetClientWide(r.ID, false)
			m.stdChanged()
		}
	}
	// a library is listed from the library index, not from the records: both are written together
	var ids []string
	for _, r := range installed {
		ids = append(ids, r.ID)
	}
	if _, err := m.libs().Record(g, ids...); err != nil {
		restart()
		done.call("", fmt.Errorf("%s was installed but could not be put in the library index: %w", main.ID, err))
		return
	}
	m.stdChanged()
	now, ok := m.stdGet("", main.ID)
	if !ok {
		// the records hide libraries, so the state itself says whether it was installed
		r, err := g.Get("", main.ID)
		if err != nil {
			done.call("", fmt.Errorf("%s was not installed", main.ID))
			return
		}
		now = r
	}
	msg := fmt.Sprintf("%% Installed %s %s.", now.ID, now.Version)
	errs := restart()
	if len(errs) > 0 && had && now.Previous != nil {
		for id := range running {
			m.stdStopAll(id, false)
		}
		if _, err := g.Revert("", main.ID, false); err == nil {
			// what the update moved along goes back too
			for _, id := range changed {
				if r, ok := m.stdGet("", id); ok && id != main.ID && r.Previous != nil && !slices.ContainsFunc(plan.p.Plan.Changes, func(c gmcpkg.Change) bool { return c.ID == id && c.Version != r.Version }) {
					_, _ = g.Revert("", id, false)
				}
			}
			m.stdChanged()
			restart()
			m.libraryChanged()
			done.call("", fmt.Errorf("the new %s did not start (%w); the installed version was put back", main.ID, errors.Join(errs...)))
			return
		}
	}
	m.libraryChanged()
	switch {
	case q.upgrade() || main.Replaces != "":
	case now.Kind == "extension":
		msg += fmt.Sprintf(" It runs client-wide: /package -g -e %s switches it on.", now.ID)
	case now.Kind == "world" && !q.LibraryOnly && q.World != "":
		// the world's choice first, so that a runtime that starts now loads it once
		m.step(StepEvent{Arg: nz(q.Arg, from), Step: StepActivating, ID: now.ID, Detail: q.World})
		if err := m.stdChoose(now.ID, q.World, yes(), ""); err != nil {
			done.call(msg, err)
			return
		}
		m.libraryChanged()
		if err := m.stdStart(q.World, now.ID, nil); err != nil {
			done.call(msg+" It is active in "+q.World+", but: "+err.Error()+".", nil)
			return
		}
		msg += " It is active in " + q.World + "."
	default:
		// installed with no world, and on by default (or on by the player's earlier choice): it is on in every open
		// world that follows the default, so it starts there now, not at the world's next connect
		var started []string
		if now.Kind == "world" && !q.LibraryOnly && q.World == "" && m.o.Worlds != nil {
			for _, w := range m.o.Worlds() {
				if !m.PackageActivation(w, now.ID).Active {
					continue
				}
				m.step(StepEvent{Arg: nz(q.Arg, from), Step: StepActivating, ID: now.ID, Detail: w})
				if err := m.stdStart(w, now.ID, nil); err != nil {
					errs = append(errs, fmt.Errorf("%s in %s: %w", now.ID, w, err))
					continue
				}
				started = append(started, w)
			}
		}
		if len(started) > 0 {
			m.libraryChanged()
			msg += " It is active in " + strings.Join(started, ", ") + "."
		} else {
			msg += " It is in your library."
		}
	}
	done.call(msg, errors.Join(errs...))
}

// stdUpdate brings a package up to date from where it came.
func (m *Manager) stdUpdate(world, id string, done Done) {
	if err := m.managedErr(id, "updated"); err != nil {
		done.call("", err)
		return
	}
	g, r, err := m.stdNeed(id)
	if err != nil {
		// a library that packages brought with them is not in the package list
		lib, ok := m.stdDependency(world, id)
		if !ok {
			done.call("", err)
			return
		}
		if g, err = m.Std(); err != nil {
			done.call("", err)
			return
		}
		r = lib
	}
	if r.Linked != "" {
		done.call(m.stdReload(world, id))
		return
	}
	if r.Pinned {
		done.call(fmt.Sprintf("%% %s is pinned to %s; /package pin %s off lets it update.", id, r.Version, id), nil)
		return
	}
	from := stdOption[string](r, "from")
	q := Request{World: world, Origin: "update", Arg: id}
	run(m, func(ctx context.Context) (stdPlan, error) {
		var out stdPlan
		var err error
		if from != "" {
			return m.stdPrepare(ctx, from)
		}
		if err := m.connectRepository(ctx); err != nil {
			return out, err
		}
		if r.Shared != "" {
			// a copy installed for everyone (or that came with the client) is not changed: the newer
			// release lands in this account's own layer and is used instead of it
			if out.p, err = g.PrepareInstall(ctx, gmcpkg.Request{ID: id, NoActivate: true}); err != nil {
				return out, err
			}
			return out, checkReserved(ctx, g, out.p)
		}
		if out.p, err = g.PrepareUpdate(ctx, "", id); err != nil {
			return out, err
		}
		return out, checkReserved(ctx, g, out.p)
	}, func(p stdPlan, err error) {
		if err != nil {
			done.call("", fmt.Errorf("%s: %w", id, err))
			return
		}
		if len(p.p.Plan.Changes) == 0 {
			done.call(fmt.Sprintf("%% %s %s is the newest.", id, r.Version), nil)
			return
		}
		m.stdAsk(q, p, from, done)
	})
}

// ---------------------------------------------------------------- the retired formats

// retiredNote says what to do about a package installed from a .wpk or .gnpk.
func retiredNote(id string) string {
	return fmt.Sprintf("%s was installed in the retired .wpk format and no longer runs; /package update %s installs its .mudcpk replacement, keeping your choices, settings and data", id, id)
}

// retired reports whether a record of the earlier library came from a .wpk or .gnpk.
func (m *Manager) retired(r Record) bool {
	if r.Kind != KindWPK {
		return false
	}
	if r.Origin == OriginRegistry {
		return true
	}
	e, ok := m.lib.Entry(r.Name)
	if !ok {
		return false
	}
	v := e.Version(r.LibKey)
	return v != nil && v.Origin == OriginRegistry
}

// replaceRetired installs the replacement of a package in a retired format. The earlier data
// is first copied into the standard's folder (nothing of it is changed or removed), then the
// replacement takes over the copy's choices, settings, data, grants and pin. The earlier entry
// is only marked as replaced, so that it is no longer listed.
func (m *Manager) replaceRetired(world, name string, done Done) {
	e, ok := m.lib.Entry(name)
	if !ok {
		done.call("", fmt.Errorf("no package %q in your library", name))
		return
	}
	g, err := m.Std()
	if err != nil {
		done.call("", err)
		return
	}
	if _, err := m.migrate(false); err != nil {
		done.call("", fmt.Errorf("%s: copying the earlier data: %w", e.ID, err))
		return
	}
	old := gmcpkg.HostID(gmcpkg.FormatWPK, e.ID)
	id := gmcpkg.ReplacementID(e.ID)
	run(m, func(ctx context.Context) (stdPlan, error) {
		var out stdPlan
		var err error
		if err := m.connectRepository(ctx); err != nil {
			return out, err
		}
		if out.p, err = g.PrepareUpdate(ctx, "", old); err != nil {
			return out, err
		}
		if !slices.ContainsFunc(out.p.Plan.Changes, func(c gmcpkg.Change) bool { return c.ID == id && c.Replaces == old }) {
			return out, fmt.Errorf("no replacement %s could be planned", id)
		}
		return out, checkReserved(ctx, g, out.p)
	}, func(p stdPlan, err error) {
		if err != nil {
			done.call("", fmt.Errorf("%s: %w", e.ID, err))
			return
		}
		// a replacement is asked about however little the plan changes
		i := slices.IndexFunc(p.p.Plan.Changes, func(c gmcpkg.Change) bool { return c.ID == id })
		main := p.p.Plan.Changes[i]
		q := Request{World: world, Origin: "update", Arg: id}
		m.askerFor(nil).Confirm(m.stdConsentText(q, p, main, ""), func(yes bool) {
			if !yes {
				done.call("", fmt.Errorf("not replaced: %s was declined", e.ID))
				return
			}
			m.stdCommit(q, p, main, "", func(msg string, err error) {
				if err != nil {
					done.call(msg, err)
					return
				}
				if err := m.lib.Update(e.ID, func(x *LibEntry) error { x.ReplacedBy = id; return nil }); err != nil {
					done.call(msg, err)
					return
				}
				m.libraryChanged()
				for _, w := range m.activeStdWorlds(id) {
					if _, attached := m.loaded[SafeWorld(w)]; attached || w == world {
						_ = m.stdStart(w, id, nil)
					}
				}
				done.call(fmt.Sprintf("%% %s is replaced by %s, with your choices, settings and data.", e.ID, id), nil)
			})
		})
	})
}

func (m *Manager) activeStdWorlds(id string) []string {
	r, ok := m.stdGet("", id)
	if !ok {
		return nil
	}
	return m.stdActiveIn(r)
}

// stdDependants are the packages that need any of ids, directly or through another.
func (m *Manager) stdDependants(ids []string) []string {
	seen := map[string]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	var out []string
	for grew := true; grew; {
		grew = false
		for _, r := range m.stdRecords() {
			if !seen[r.ID] && slices.ContainsFunc(r.Requires, func(l gmcpkg.Lock) bool { return seen[l.ID] }) {
				seen[r.ID], grew = true, true
				out = append(out, r.ID)
			}
		}
	}
	return out
}

// stdDependency is the record of something a package requires: the listed one, else the library
// index's. A library installed as a dependency is listed there and not with the packages
// (stdRecordsRaw), and it still updates with the packages that use it.
func (m *Manager) stdDependency(world, id string) (gmcpkg.Installed, bool) {
	if r, ok := m.stdGet(world, id); ok {
		return r, true
	}
	g, err := m.Std()
	if err != nil {
		return gmcpkg.Installed{}, false
	}
	list, err := g.List()
	if err != nil {
		return gmcpkg.Installed{}, false
	}
	world = m.canon(world)
	var shared gmcpkg.Installed
	found := false
	for _, r := range list {
		if r.ID != id || r.Foreign != nil || !stdOption[bool](r, pkg.LibOption) {
			continue
		}
		if r.World == world {
			return r, true
		}
		if r.World == "" {
			shared, found = r, true
		}
	}
	return shared, found
}

// stdLibrariesOf are the libraries that the packages among recs need.
func (m *Manager) stdLibrariesOf(recs []Record) []string {
	var out []string
	for _, rec := range recs {
		r, ok := m.stdGet("", rec.Name)
		if rec.Kind != KindStd || !ok {
			continue
		}
		for _, l := range r.Requires {
			if dep, ok := m.stdDependency(l.World, l.ID); ok && dep.Kind == "library" && !slices.Contains(out, dep.ID) {
				out = append(out, dep.ID)
			}
		}
	}
	return out
}

// healLibrary says "installed already" only of what the library index really has: a library the
// state has at a version the index lacks is completed instead. It returns the message when it did.
func (m *Manager) healLibrary() string {
	g, err := m.Std()
	if err != nil {
		return ""
	}
	got, err := m.libs().Heal(g)
	if err != nil || len(got) == 0 {
		return ""
	}
	m.stdChanged()
	m.libraryChanged()
	return "% The library index was brought up to date with what was installed: " + strings.Join(got, ", ") + "."
}

// Registry lists what the configured repositories offer that fits this host (the signed index is
// fetched and checked against the root first, as an install does), with each listing's trust. It
// does file and network I/O: call it off the loop; ctx bounds the wait.
func (m *Manager) Registry(ctx context.Context) ([]gmcpkg.Listing, []string, error) {
	g, err := m.Std()
	if err != nil {
		return nil, nil, err
	}
	if err := m.connectRepository(ctx); err != nil {
		return nil, nil, err
	}
	return g.Search(ctx, "")
}

// convertedLines is what the player is told of a converted package, beside what it may ask to do.
func convertedLines(x gmcpkg.Change) []string {
	v := x.Converted
	out := []string{fmt.Sprintf("%s was CONVERTED from a %s package. Nobody vouches for it.", x.ID, v.Source),
		"Original author: " + nz(v.Author, "not known")}
	if v.Address != "" {
		out = append(out, "Original: "+v.Address)
	}
	if v.SourceSHA == "" {
		out = append(out, "What could not be converted: not known")
	} else {
		out = append(out, "Original file, SHA-256: "+v.SourceSHA)
		if len(v.Unconverted) == 0 {
			out = append(out, "Everything was converted.")
		}
	}
	for _, u := range v.Unconverted {
		s := "Could not be converted: " + u.What
		if u.File != "" {
			s += " (" + u.File + ")"
		}
		out = append(out, s)
	}
	if len(v.Found) > 0 {
		words := make([]string, len(v.Found))
		for i, n := range v.Found {
			words[i] = engineWording(n)
		}
		out = append(out, "The scan found it can: "+strings.Join(words, "; "))
	}
	return out
}

// inputFlowLine says what the scans found a package does with what the player types, "" when they say nothing or it
// does not touch it. It claims no more than they show: an unknown flow is never called local.
func inputFlowLine(f *gmcpkg.InputFlow) string {
	if f == nil || len(f.UsedFor) == 0 {
		return ""
	}
	if f.Certainty != gmcpkg.FlowTraced {
		return "What you type: we can't tell what it does with it."
	}
	if len(f.LeavesBy) == 0 {
		return "What you type: nothing found leaving."
	}
	words := map[string]string{"game_command": "the game, as commands", "rewritten_line": "the game, in place of your line",
		"gmcp": "the game, over GMCP", "msdp": "the game, over MSDP", "file": "a file", "storage": "its own storage",
		"settings": "its settings", "package_scripts": "its other scripts", "notification": "a notification",
		"local_log": "a log on this computer", "display": "the screen", "input_box": "the input box"}
	var to []string
	for _, w := range f.LeavesBy {
		if host, ok := strings.CutPrefix(w, "net:"); ok {
			to = append(to, host)
		} else if words[w] != "" {
			to = append(to, words[w])
		} else {
			to = append(to, w)
		}
	}
	return "What you type: it sends it to " + strings.Join(to, "; ") + "."
}
