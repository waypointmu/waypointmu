// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/paths"
	"github.com/waypointmu/waypointmu/pkg"
)

// shippedFile records, per package, the newest version InstallShipped has put in this data folder.
const shippedFile = "shipped.json"

// InstallShipped installs a signed package that came with the client (its archive embedded in the
// program), without a question and without the network. It is for packages that are part of the
// product, as much as the program itself: the install still checks the signature against the
// built-in root. It is part of the client, so it is fully trusted: the permissions it declares are granted
// (once per shipped version, so a user who later revokes one is not overruled at the next start).
//
// It installs when the package is not installed yet (never, or removed under the earlier rule that
// kept a removed package removed) or an older version is. A package that comes with the client is
// never removed, only disabled (stdDisableHere). A newer version already installed (from the repository, say) is never replaced. Later versions
// come from the repository by the usual update. Call it on the loop; done is called on it, with
// an empty message when there was nothing to do.
func (m *Manager) InstallShipped(archive []byte, done Done) {
	p, err := gmcpkg.Open(archive)
	if err != nil {
		done.call("", fmt.Errorf("a shipped package cannot be read: %w", err))
		return
	}
	id, ver := p.Manifest.ID, p.Manifest.Version
	if m.o.Std.NoScreens && desktopOnly(p.Manifest.Kind, permissionNames(p.Manifest.Permissions)) {
		done.call("", nil) // it came with the desktop client, which a terminal can find on the same machine
		return
	}
	// a package that took over from an earlier id retires it, once the new one is in place
	inner := done
	done = func(msg string, err error) {
		if err == nil {
			if said := m.retireRenamed(id); said != "" {
				msg = strings.TrimSpace(msg + "\n" + said)
			}
		}
		inner.call(msg, err)
	}
	m.migrateRemoved()
	// a client-level extension the player removed stays removed until a newer one ships; a world package
	// is never removed (it is disabled), so one that is missing is put back
	managed := m.IsManaged(id)
	if v, ok := m.readShipped()[id]; ok && p.Manifest.Kind != "world" && gmcpkg.InRange(v, ">="+ver) && !managed {
		done.call("", nil)
		return
	}
	// a managed package is the build's copy, whichever is newer: one that differs (a newer one, or one
	// linked from a folder) is taken out first, keeping its data and the player's switches, and put back below
	var swapped *gmcpkg.Installed
	var swappedRunning []string
	oldVer := ""
	if r, ok := m.stdGet("", id); ok {
		oldVer = r.Version
		if managed && gmcpkg.InRange(r.Version, ">="+ver) && (r.Version != ver || r.Linked != "") {
			g, err := m.Std()
			if err != nil {
				done.call("", err)
				return
			}
			swappedRunning = m.stdStopAll(id, false)
			if _, err := g.Uninstall("", id, gmcpkg.RemoveOptions{KeepData: true}); err != nil {
				for _, w := range swappedRunning { // nothing was removed: run it again
					_ = m.stdStart(w, id, nil)
				}
				done.call("", fmt.Errorf("%s: the copy that came with the app could not replace %s: %w", id, r.Version, err))
				return
			}
			rr := r
			swapped = &rr
		}
	}
	if r, ok := m.stdGet("", id); ok && gmcpkg.InRange(r.Version, ">="+ver) {
		m.grantShipped(id, p.Manifest.Permissions)
		if m.officialRecord(r) {
			m.shippedClientWide(id, p.Manifest)
		}
		m.writeShipped(id, r.Version)
		done.call("", nil)
		return
	}
	dir := filepath.Join(m.o.DataDir, "cache", "shipped")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		done.call("", err)
		return
	}
	file := filepath.Join(dir, strings.ReplaceAll(id, "/", "-")+"-"+ver+".mudcpk")
	if err := os.WriteFile(file, archive, 0o600); err != nil {
		done.call("", err)
		return
	}
	_, had := m.stdGet("", id)
	had = had || swapped != nil
	run(m, func(ctx context.Context) ([]gmcpkg.Installed, error) {
		g, err := m.Std()
		if err != nil {
			return nil, err
		}
		return g.Seed(ctx, []string{file})
	}, func(got []gmcpkg.Installed, err error) {
		os.Remove(file)
		if err != nil {
			done.call("", fmt.Errorf("%s: %w", id, err))
			return
		}
		// What was running is the old copy: stop it, and run the new one where it ran. (A normal
		// install does the same: stdCommit.) Without this the user keeps the old version in memory
		// until the next start, and sees the old page.
		var was []string
		if len(got) > 0 {
			was = m.stdStopAll(id, false)
		}
		if swapped != nil {
			was = append(was, swappedRunning...)
			m.restoreChoices(*swapped)
		}
		if managed && oldVer != "" && oldVer != ver {
			m.logf("", "%% managed package %s: %s replaced by %s, the version that came with the app.", id, oldVer, ver)
		}
		m.grantShipped(id, p.Manifest.Permissions)
		if r, ok := m.stdGet("", id); ok && m.officialRecord(r) {
			m.shippedClientWide(id, p.Manifest)
		}
		if !had {
			for _, r := range got {
				m.shippedWorldOff(r)
			}
		}
		for _, w := range was {
			if err := m.stdStart(w, id, nil); err != nil {
				m.logf(w, "%% package %s: %v", id, err)
			}
		}
		m.writeShipped(id, ver)
		m.stdChanged()
		if len(got) == 0 {
			done.call("", nil)
			return
		}
		done.call("% "+id+" "+ver+" came with the client and is installed.", nil)
	})
}

// OrderShipped puts a set of shipped archives in dependency order: a package comes after the
// shipped packages it requires, so installing them one by one never meets a requirement that a later
// member of the same set would have met (a package needing a newer version of another that ships
// beside it). Otherwise the order given is kept. A cycle is not followed forever: its members keep
// the order they came in. An archive that cannot be read keeps its place; the install reports it.
func OrderShipped(archives [][]byte) [][]byte {
	type node struct {
		id   string
		deps []string
	}
	nodes := make([]node, len(archives))
	byID := map[string]int{}
	for i, b := range archives {
		p, err := gmcpkg.Open(b)
		if err != nil {
			continue
		}
		n := node{id: p.Manifest.ID}
		for _, r := range p.Manifest.Requires {
			n.deps = append(n.deps, r.ID)
		}
		for _, e := range p.Manifest.Entries {
			for _, r := range e.Libraries {
				n.deps = append(n.deps, r.ID)
			}
		}
		nodes[i] = n
		if _, dup := byID[n.id]; !dup {
			byID[n.id] = i
		}
	}
	out := make([][]byte, 0, len(archives))
	state := make([]int, len(archives)) // 0 new, 1 on the stack, 2 placed
	var visit func(i int)
	visit = func(i int) {
		if state[i] != 0 {
			return
		}
		state[i] = 1
		for _, d := range nodes[i].deps {
			if j, ok := byID[d]; ok && j != i {
				visit(j)
			}
		}
		state[i] = 2
		out = append(out, archives[i])
	}
	for i := range archives {
		visit(i)
	}
	return out
}

// InstallShippedSet installs the packages that came with the client in dependency order, one after the
// other (each waits for the one before it), so a package whose dependency ships in the same set, newer
// than the installed copy, finds it in place. A package that still fails after the rest are in is tried
// once more, and only then reported: each is called for every message and every final failure, with the
// package's id (what could be read of it), and done once, last, with the failures. Call it on the loop.
func (m *Manager) InstallShippedSet(archives [][]byte, each func(id, msg string, err error), done func(failed []string)) {
	set := OrderShipped(archives)
	idOf := func(b []byte) string {
		if p, err := gmcpkg.Open(b); err == nil {
			return p.Manifest.ID
		}
		return ""
	}
	var pass func(list [][]byte, retry bool)
	pass = func(list [][]byte, retry bool) {
		var failed [][]byte
		var errs []error
		var next func(i int)
		next = func(i int) {
			if i == len(list) {
				switch {
				case len(failed) == 0:
					if done != nil {
						done(nil)
					}
				case !retry && len(failed) < len(set):
					// something got installed meanwhile: what failed may succeed now
					pass(failed, true)
				default:
					var ids []string
					for k, b := range failed {
						id := idOf(b)
						ids = append(ids, id)
						if each != nil {
							each(id, "", errs[k])
						}
					}
					if done != nil {
						done(ids)
					}
				}
				return
			}
			m.InstallShipped(list[i], func(msg string, err error) {
				if err != nil {
					failed, errs = append(failed, list[i]), append(errs, err)
				} else if msg != "" && each != nil {
					each(idOf(list[i]), msg, nil)
				}
				next(i + 1)
			})
		}
		next(0)
	}
	pass(set, false)
}

// RestoreShipped installs a package that comes with the client from the copy the program carries, with
// no network and no question: for one that is missing (InstallShipped does the same at every start; this
// is the Package Manager's button for when that did not run, in safe mode say). Call it on the loop.
func (m *Manager) RestoreShipped(archive []byte, done Done) {
	p, err := gmcpkg.Open(archive)
	if err != nil {
		done.call("", fmt.Errorf("a shipped package cannot be read: %w", err))
		return
	}
	m.InstallShipped(archive, func(msg string, err error) {
		if err == nil && msg == "" {
			if _, ok := m.stdGet("", p.Manifest.ID); ok {
				msg = "% " + p.Manifest.ID + " is installed."
			}
		}
		done.call(msg, err)
	})
}

// migrateRemoved changes the "removed from this world" marks the earlier rule left on packages that
// come with the client into "disabled": still the player's own explicit off (it wins over the widget
// rules), but the package is a normal one that Enable switches on. It says so once, when it did.
func (m *Manager) migrateRemoved() {
	g, err := m.Std()
	if err != nil {
		return
	}
	var fixed []string
	for _, r := range m.stdRecords() {
		if r.World != "" || !slices.Contains(m.o.Std.Shipped, r.ID) || r.Kind != "world" {
			continue
		}
		changed := false
		for w, a := range r.Worlds {
			if a.Reason == reasonRemoved {
				a.Reason = reasonDisabled
				if g.Activate("", r.ID, w, a) == nil {
					changed = true
				}
			}
		}
		if changed {
			fixed = append(fixed, r.ID)
		}
	}
	if len(fixed) > 0 {
		m.stdChanged()
		m.logf("", "%% %s came with WaypointMU and cannot be removed: what you removed is now disabled (Enable switches it on).", strings.Join(fixed, ", "))
	}
}

// libs is the library index of the data folder (packages.json), the other half of what a library's
// record in the standard's state says.
func (m *Manager) libs() *pkg.Libs {
	return &pkg.Libs{Home: m.o.DataDir, Layers: paths.System().SystemShares()}
}

// retiredWPK is where the standard keeps what was carried over from .wpk and .gnpk packages.
const retiredWPK = "_wpk/"

// dropWPK takes the installed .wpk packages out of every world's list: the format is retired.
// A folder linked for development stays, and so does every package's data.
func (m *Manager) dropWPK() {
	for _, world := range m.WorldNames() {
		ix := m.index(world)
		var gone []string
		ix.Packages = slices.DeleteFunc(ix.Packages, func(r *Record) bool {
			if r.Kind != KindWPK || r.Linked {
				return false
			}
			gone = append(gone, r.Name)
			return true
		})
		if len(gone) == 0 {
			continue
		}
		if err := m.save(world); err != nil {
			m.logf(world, "%% packages: the old .wpk packages could not be removed: %v", err)
			continue
		}
		m.logf(world, "%% packages: removed %s (.wpk packages are retired)", strings.Join(gone, ", "))
	}
}

// HealLibraries completes a library install that was left half done: a record of the standard that
// is newer than (or missing from) the library index is put in the index from its stored archive, so
// the package manager and the scripts agree on the version. It says so once, when it did. Call it on
// the loop; done is called on it, with an empty message when nothing needed repair.
func (m *Manager) HealLibraries(done Done) {
	if m.o.DataDir == "" {
		done.call("", nil)
		return
	}
	// opening the folder upgraded it from an older release: the .wpk packages go with that, once
	upgrade := false
	if g, err := m.Std(); err == nil && g.Upgraded() {
		upgrade = true
		m.dropWPK()
	}
	run(m, func(context.Context) ([]string, error) {
		g, err := m.Std()
		if err != nil {
			return nil, err
		}
		list, err := g.List()
		if err != nil {
			return nil, err
		}
		if upgrade {
			for _, r := range list {
				if strings.HasPrefix(r.ID, retiredWPK) {
					if _, err := g.Uninstall(r.World, r.ID, gmcpkg.RemoveOptions{KeepData: true}); err != nil {
						return nil, err
					}
				}
			}
		}
		return m.libs().Heal(g)
	}, func(got []string, err error) {
		if len(got) > 0 {
			m.stdChanged()
			m.libraryChanged()
			m.logf("", "%% library index repaired: %s", strings.Join(got, ", "))
			done.call("% The library index was brought up to date with what was installed: "+strings.Join(got, ", ")+".", err)
			return
		}
		done.call("", err)
	})
}

// AdoptShared brings the packages installed in the shared folders (the administrator's, the distribution's, and
// the data folder's own: what an installer put there) that are for this client into the account: they are read
// where they are, nothing is copied, and a package for another program (the desktop client's, say) is not this
// client's and is passed over. What is part of the product (signed by the built-in root) is run as the client's
// own, like a shipped package: its permissions are granted once, and a client-level extension runs client-wide.
// The account can still switch it off. Call it on the loop; done is called on it, with an empty message when there
// was nothing to do.
func (m *Manager) AdoptShared(done Done) {
	if !m.hasSharedIndex() {
		done.call("", nil)
		return
	}
	before := map[string]bool{}
	for _, r := range m.stdRecords() {
		if r.World == "" {
			before[r.ID] = true
		}
	}
	run(m, func(ctx context.Context) ([]gmcpkg.Installed, error) {
		g, err := m.Std()
		if err != nil {
			return nil, err
		}
		return g.AdoptShared(ctx)
	}, func(got []gmcpkg.Installed, err error) {
		if err != nil {
			done.call("", fmt.Errorf("the packages installed for everyone: %w", err))
			return
		}
		if len(got) == 0 {
			done.call("", nil)
			return
		}
		g, gerr := m.Std()
		var said []string
		for _, r := range got {
			if pkg.LibraryRecord(r) {
				// a library the engine boots with: listed from the index like any other, never run as a package
				_ = m.stdSetOption(r.ID, pkg.LibOption, true)
				continue
			}
			if m.needsDesktop(r) {
				continue // the desktop client's: not granted, run or announced here
			}
			if m.officialRecord(r) {
				m.grantShipped(r.ID, r.Permissions)
				if gerr == nil {
					if l, err := g.Load("", r.ID); err == nil {
						m.shippedClientWide(r.ID, l.Manifest)
					}
				}
			}
			if said2 := m.retireRenamed(r.ID); said2 != "" {
				said = append(said, said2)
			}
			who := "for everyone"
			if r.Shared == paths.LayerUser {
				who = "in your data folder, by the installer"
			}
			on := " and is on."
			if !before[r.ID] && m.shippedWorldOff(r) {
				on = "; switch it on in a world to run it there (Package Manager, Widget Manager)."
			}
			said = append(said, "% "+r.ID+" "+r.Version+" is installed "+who+on)
		}
		m.stdChanged()
		done.call(strings.Join(said, "\n"), nil)
	})
}

// shippedWorldOff is the policy for a package for worlds that came with the program (or that an
// installer put in a shared folder) and is new to this account: it is available, not active by
// default in any world. The Widget Manager and the Package Manager decide where it runs, so a
// shipped Chat or Map never starts in a world the player did not give it to. A library, a
// client-wide package and an extension keep what their install gave them, and so does a package
// the account already had (the callers leave those out): nothing the player has is flipped. The
// package that declares attributes["waypointmu-client"].activeByDefault keeps its default (on). The
// manifest's own autorun flag is left as it is: with no world active it starts nothing. It
// reports whether it switched the default off.
func (m *Manager) shippedWorldOff(r gmcpkg.Installed) bool {
	if r.Kind != "world" || r.ClientWide || r.World != "" || !r.Default || pkg.LibraryRecord(r) || ActiveByDefaultDeclared(r.Attributes) {
		return false
	}
	g, err := m.Std()
	if err != nil {
		return false
	}
	if err := g.SetDefault(r.ID, false, r.Order); err != nil {
		m.logf("", "%% %s could not be set to start off: %v", r.ID, err)
		return false
	}
	m.stdChanged()
	return true
}

// hasSharedIndex says whether any shared folder has anything installed.
func (m *Manager) hasSharedIndex() bool {
	for _, l := range pkg.SharedLayers(m.o.DataDir) {
		if l.Stamp() != "" {
			return true
		}
	}
	return false
}

// shippedRenames are the shipped packages that came under a new id, by the new id: the ids they
// replace. The object editor was c/waypointmu/object-editor until 1.1.5, and is
// c/waypointmu/object-editor-client from then on (the repository files c/waypointmu/object-editor as a
// package for a world). A new id is a new package to the package manager, so without this an
// earlier install keeps its copy, no longer one of the client's own (it is not in the shipped list),
// beside the new one: two entries in the Package Manager and the Tools menu, both registering the
// same screen and command.
var shippedRenames = map[string][]string{
	"c/waypointmu/object-editor-client": {"c/waypointmu/object-editor"},
}

// retireRenamed removes the copies of the packages id replaces: only a client-wide extension, which
// is what the old id was (a package of that id for a world is another package and stays). What the
// old copy stored moves to the new one when that has stored nothing of its own, and the old id's
// record in shipped.json goes, so a later start does not take it for a removal by the user. It
// returns what to tell the user, "" when nothing was retired. Call it on the loop.
func (m *Manager) retireRenamed(id string) string {
	var said []string
	for _, old := range shippedRenames[id] {
		g, r, err := m.stdNeed(old)
		if err != nil || r.Kind != "extension" || !r.ClientWide {
			continue
		}
		m.moveStored(g, old, id)
		var rerr error
		m.stdRemoveEverywhere(old, false, func(_ string, e error) { rerr = e })
		if rerr != nil {
			m.logf("", "%% %s could not be removed (it was replaced by %s): %v", old, id, rerr)
			continue
		}
		s := m.readShipped()
		delete(s, old)
		m.saveShipped(s)
		said = append(said, "% "+old+" was replaced by "+id+" and is removed.")
	}
	return strings.Join(said, "\n")
}

// moveStored copies what a package stored under its old id (its storage file) to the new id's
// folder, unless the new one has stored something already.
func (m *Manager) moveStored(g *gmcpkg.Manager, from, to string) {
	a, err := g.Storage("", from)
	if err != nil {
		return
	}
	b, err := g.Storage("", to)
	if err != nil {
		return
	}
	const name = "storage.json"
	if _, err := os.Stat(filepath.Join(b.Dir, name)); err == nil {
		return
	}
	data, err := os.ReadFile(filepath.Join(a.Dir, name))
	if err != nil {
		return
	}
	if os.MkdirAll(b.Dir, 0o700) == nil {
		_ = os.WriteFile(filepath.Join(b.Dir, name), data, 0o600)
	}
}

// grantShipped allows every permission a shipped package declares, in every world.
func (m *Manager) grantShipped(id string, perms []gmcpkg.Permission) {
	g, err := m.Std()
	if err != nil {
		return
	}
	yes := true
	for _, pm := range perms {
		_ = g.SetGrant("", id, "*", pm.Name, &yes)
	}
	m.stdChanged()
}

// shippedClientWide runs a shipped client-level extension client-wide with no client-level
// question: it is part of the client (the caller has checked it is official). An earlier copy
// that ran per world (the object editor before it became an extension) moves up with it. It is
// only ever what the manifest says: a package not written for client-wide use is left as it is.
func (m *Manager) shippedClientWide(id string, man gmcpkg.Manifest) {
	if man.Kind != "extension" || !man.Allows("global") {
		return
	}
	g, err := m.Std()
	if err != nil {
		return
	}
	if err := g.SetClientWide(id, true); err != nil {
		m.logf("", "%% %s could not be set to run for the whole client: %v", id, err)
		return
	}
	m.stdChanged()
}

func (m *Manager) readShipped() map[string]string {
	out := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(m.o.DataDir, shippedFile)); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (m *Manager) writeShipped(id, ver string) {
	s := m.readShipped()
	s[id] = ver
	m.saveShipped(s)
}

func (m *Manager) saveShipped(s map[string]string) {
	if b, err := json.MarshalIndent(s, "", " "); err == nil {
		_ = os.WriteFile(filepath.Join(m.o.DataDir, shippedFile), b, 0o644)
	}
}

// restoreChoices puts back what the player chose about a package whose record was taken out and installed
// again (a managed package swapped for the build's copy): where it is switched on and whether it is off.
func (m *Manager) restoreChoices(r gmcpkg.Installed) {
	g, err := m.Std()
	if err != nil {
		return
	}
	for w, a := range r.Worlds {
		_ = g.Activate("", r.ID, w, a)
	}
	if r.Disabled {
		_ = g.Disable("", r.ID, nz(r.DisabledBy, "user"))
	}
}
