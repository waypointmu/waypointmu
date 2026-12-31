// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// Running the standard's packages. A Lua entry runs in its world's Lua state and a JavaScript
// entry in a realm of its own, both confined to the world; a client-wide package runs once, in
// the client's own context (world ""). A TF entry is a client extension with full access: TF is
// one interpreter for every world.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
)

// TFRunner runs a package's TF file (lang/tf.PackageRunner): what it defines is tagged with
// owner and goes again with UnloadTF.
type TFRunner interface {
	LoadTF(owner, file string) error
	UnloadTF(owner string)
}

var _ gmcpkg.Runner = (*Manager)(nil)
var _ perm.Records = (*Manager)(nil)

func stdRunKey(world, id string) string { return world + "\x00" + id }

func (m *Manager) stdIsLoaded(world, id string) bool {
	return m.stdLoaded[stdRunKey(m.canon(world), id)] != ""
}

// Run starts an installed package in a world ("" client-wide); gmcpkg.Runner.
func (m *Manager) Run(world, id string) error { return m.stdStart(world, id, nil) }

// Stop stops it; gmcpkg.Runner, where world "" means everywhere. Stopping what does not run
// does nothing.
func (m *Manager) Stop(world, id string) error {
	if world == "" {
		m.stdStopAll(id, false)
		return nil
	}
	m.stdStop(world, id, false)
	return nil
}

// Running lists the standard's packages running in a world; gmcpkg.Runner.
func (m *Manager) Running(world string) []string {
	world = m.canon(world) // a package runs under its world's key: an attached world's tab or saved name asks the same
	var out []string
	for k := range m.stdLoaded {
		if w, id, _ := strings.Cut(k, "\x00"); w == world {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// stdStart runs a package unless it runs already. t is the Lua target when the caller has it.
// The error is kept as the activation's state.
func (m *Manager) stdStart(world, id string, t Target) error {
	world = m.canon(world)
	if m.stdIsLoaded(world, id) {
		return nil
	}
	if r, ok := m.stdGet(world, id); ok && r.Entry != nil && !r.Disabled && m.held(world, id, t) {
		return nil // linked.go
	}
	err := m.stdStart1(world, id, t)
	k := stdRunKey(world, id)
	if err != nil {
		m.stdFailed[k] = err
	} else {
		delete(m.stdFailed, k)
	}
	return err
}

func (m *Manager) stdStart1(world, id string, t Target) error {
	if m.o.Stopped != nil && m.o.Stopped(world) {
		return errors.New("scripts are off (/scripts on)")
	}
	r, ok := m.stdGet(world, id)
	if !ok {
		return fmt.Errorf("%s is not installed", id)
	}
	if r.Disabled {
		return fmt.Errorf("%s is suspended everywhere; /package resume %s", id, id)
	}
	if m.needsDesktop(r) {
		return errNeedsDesktop(id)
	}
	if world == "" && r.ClientWide {
		if g, err := m.Std(); err == nil && !g.ForThisHost(r) {
			return fmt.Errorf("%s is not for this client (it targets %s)", id, stdTargetNames(r))
		}
	}
	if r.Entry == nil {
		if r.Kind == "world" || r.Kind == "extension" {
			return fmt.Errorf("%s has no entry this client can run", id)
		}
		return nil // content: nothing to run
	}
	g, err := m.Std()
	if err != nil {
		return err
	}
	loaded, err := g.Load(world, id)
	if err != nil {
		return err
	}
	// a game-bound release runs only at the address it was vouched for, checked each time it is started (L4)
	_, _, _, relayed := ParseRelayWorld(world)
	if _, err := g.CheckVouch(world, id, time.Now(), relayed); err != nil {
		return err
	}
	if !loaded.RunsCode {
		return fmt.Errorf("%s does not run: %s", id, loaded.Why)
	}
	rec := m.stdRecord(r, world)
	rec.Started = func() {
		m.resume(world)
		if m.OnStarted != nil {
			m.OnStarted(world, id)
		}
	}
	rec.Path = loaded.Dir
	rec.Libs = loaded.Libraries
	rec.Modules = LuaModules(loaded.Dir, loaded.Libraries)
	if p, ok := loaded.Manifest.Profiles["gmcp-plus"]; ok && p.File != "" {
		if rec.Subscribe, rec.Listen, err = gmcpDeclared(loaded.Dir, p.File); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
	}
	lang := r.Entry.Lang
	switch {
	case lang == "tf" && world != "":
		return fmt.Errorf("%s is TF, which runs for the whole client: /package -g -e %s", id, id)
	case lang != "tf" && lang != "js" && lang != "lua":
		return fmt.Errorf("%s: this client does not run %s", id, lang)
	}
	// every runtime the package needs is there before any of it runs: making one attaches it, which starts the
	// packages of its language, this one among them
	entry, err := m.stdRuntime(world, r, lang, t)
	if err != nil {
		return err
	}
	for _, sc := range r.Entry.Also {
		if _, err := m.stdRuntime(world, r, sc.Lang, t); err != nil {
			return fmt.Errorf("%s (also %s): %w", id, sc.File, err)
		}
	}
	if m.stdIsLoaded(world, id) {
		return nil // starting the runtime attached it
	}
	k := stdRunKey(world, id)
	run := &stdRun{world: world, id: id, also: r.Entry.Also, t: t}
	// Mudlet-only packages have no host in Lua, so every script of them names the channel itself (abi.PackageChannel)
	if lang != "tf" {
		h, err := m.stdHost(g, world, r)
		if err != nil {
			return err
		}
		h.Screens, h.Official, h.Memory = stdScreens(loaded), m.Official(loaded), m.stdMemory(loaded)
		if !stdWantsMudlet(r) {
			m.channelSeq++
			h.Channel = abi.NewChannel(fmt.Sprintf("%d\x00%s", m.channelSeq, id))
			if len(run.also) > 0 {
				h.Channel.Hold() // until every script has started
			}
		}
		if len(run.also) > 0 {
			// every script sees the same install or upgrade, not the first one only
			prior := h.LastRun()
			h.LastRun = func() string { return prior }
		}
		run.host = h
	}
	run.rec = rec
	if len(run.also) > 0 {
		rec.Failed = func(err error) { m.stdFail(run, err) }
	}
	// a JavaScript entry runs later: the also scripts wait for it, so that they find it listening
	up, marked := false, false
	started := rec.Started
	rec.Started = func() {
		started()
		if up = true; marked {
			m.stdStartAlso(run)
		}
	}
	if err := m.stdLoadScript(run, lang, r.Entry.File, rec, entry); err != nil {
		return err
	}
	m.stdLoaded[k] = lang
	if len(run.also) > 0 {
		m.stdRuns[k] = run
		if run.err != nil { // the entry failed while LoadWPK ran
			err := run.err
			m.stdStop(world, id, false)
			return err
		}
	}
	marked = true
	if lang != "js" || up {
		if err := m.stdStartAlso(run); err != nil {
			return err
		}
	}
	if lang != "js" { // JavaScript says when it has started
		m.resume(world)
	}
	return nil
}

// LuaModules is what require reaches from a package: a library it declared, by the name the
// library provides (and name.part for the library's own files), else the package's own files,
// else, for a library's unprefixed requires, the libraries' files. Nothing outside them, except
// cairn: the client's own (pkg/stdlib) when no library of that name was given to the package,
// and never a file of the package.
func LuaModules(files string, libs []gmcpkg.Library) func(string) ([]byte, error) {
	read := func(dir string, names ...string) ([]byte, bool) {
		for _, n := range names {
			f, err := os.OpenInRoot(dir, filepath.FromSlash(n))
			if err != nil {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(f, 4<<20))
			f.Close()
			if err == nil {
				return b, true
			}
		}
		return nil, false
	}
	return func(name string) ([]byte, error) {
		rel := strings.ReplaceAll(name, ".", "/")
		for _, l := range libs {
			if l.Lang != "lua" {
				continue
			}
			root := path.Dir(l.Module)
			if name == l.Name {
				if b, ok := read(l.Dir, l.Module); ok {
					return b, nil
				}
			}
			if rest, ok := strings.CutPrefix(rel, l.Name+"/"); ok {
				if b, ok := read(l.Dir, path.Join(root, rest)+".lua", path.Join(root, rest, "init.lua"), rel+".lua", rel+"/init.lua"); ok {
					return b, nil
				}
			}
		}
		if stdlib.Is(name) {
			// one copy for the whole library: a newer one given to the package is not mixed with ours
			if !slices.ContainsFunc(libs, func(l gmcpkg.Library) bool { return l.Lang == "lua" && l.Name == stdlib.Name }) {
				if b, ok := stdlib.Lua(name); ok {
					return b, nil
				}
			}
			return nil, fmt.Errorf("module %q is not in this cairn", name)
		}
		if b, ok := read(files, rel+".lua", rel+"/init.lua"); ok {
			return b, nil
		}
		for _, l := range libs {
			if b, ok := read(l.Dir, path.Join(path.Dir(l.Module), rel)+".lua", rel+".lua"); ok && l.Lang == "lua" {
				return b, nil
			}
		}
		return nil, fmt.Errorf("module %q is not in the package or a library it declares", name)
	}
}

// StdHost is what a running package of the standard asks the manager for.
type StdHost struct {
	// Channel names the running package's private events (wpmu.pkg.raise), the same for every script of it.
	Channel    *abi.Channel
	ClientWide bool
	// Screens says the package may show its own web page (stdScreens; docs/adr/0006).
	Screens bool
	// Official says it is the client's own (Official): it may hold the capabilities perm.OfficialOnly
	// names and run programs the player allowed (wpmu.exec).
	Official bool
	// Memory is the script memory, in bytes, an official package's manifest asks for above the
	// player's script_memory (stdMemory). 0: the ordinary limit.
	Memory  int64
	Allowed func(permission string) bool // the standard's names: send, lines, input, ui:commands (client-wide only; a world package's commands use input)
	// Ask puts a declared, unanswered "input" or "ui:commands" to the player in the client's own
	// prompt. True: allowed, or the question is open (nothing is delivered until a yes).
	Ask     func(permission string) bool
	Storage *gmcpkg.Storage
	// Breached is called (once, off the failing call) when the runtime switched the package off after
	// repeated hard breaches: the manager records it, so the list says so and a restart does not run it
	// again; only an explicit enable does.
	Breached   func()
	Linked     Linked        // what its code reaches of linked packages (linked.go)
	LastRun    func() string // the version that ran last, "" never
	SetLastRun func(version string)
}

// stdScreens says a loaded package may show its own web page inside a client (docs/adr/0006): one
// of ours, signed by a key the built-in root certifies for c/waypointmu/*, or a folder the player
// linked with developer mode on. Every library running in its realm must pass the same test.
func stdScreens(l gmcpkg.Loaded) bool {
	if !l.RunsCode {
		return false
	}
	folder := l.Record.Linked != "" && l.Record.Path == gmcpkg.Developer
	if !folder && !(strings.HasPrefix(l.Record.ID, reservedNamespace) && l.Record.Path == gmcpkg.Sole) {
		return false
	}
	return !slices.ContainsFunc(l.Libraries, func(lib gmcpkg.Library) bool { return !strings.HasPrefix(lib.ID, reservedNamespace) })
}

// Official reports whether a loaded package is WaypointMU's own, the highest trust tier
// (docs/design/28-client-level-packages.md): signed for c/waypointmu/* by a key the built-in root
// certifies (SignedByWaypointMU), with every library it runs from c/waypointmu/* too; or a folder
// the player linked in developer mode. Where the copy came from does not matter: the registry, a
// file, the program or an installer. Official is trust, not permission: nothing is held beyond
// what the manifest declares. A signing key that is revoked or has expired is judged by Load
// (RunsCode), so it is judged here too.
func (m *Manager) Official(l gmcpkg.Loaded) bool {
	if !l.RunsCode {
		return false
	}
	if l.Record.Linked != "" && l.Record.Path == gmcpkg.Developer {
		return true
	}
	return m.officialRecord(l.Record) &&
		!slices.ContainsFunc(l.Libraries, func(lib gmcpkg.Library) bool { return !strings.HasPrefix(lib.ID, reservedNamespace) })
}

func (m *Manager) officialRecord(r gmcpkg.Installed) bool { return m.SignedByWaypointMU(r) }

// partOfProduct reports whether a package is one of WaypointMU's that came with the program or that
// an installer put in a shared folder. It grants no trust beyond Official; it says what counts as
// built in, and whose declared "on in every world" is heard at install.
func (m *Manager) partOfProduct(r gmcpkg.Installed) bool {
	return strings.HasPrefix(r.ID, reservedNamespace) && r.Path == gmcpkg.Sole && (r.Shared != "" || slices.Contains(m.o.Std.Shipped, r.ID))
}

// lastRunFile, beside a package's storage, keeps the version that ran last.
const lastRunFile = "last-run"

func (m *Manager) stdHost(g *gmcpkg.Manager, world string, r gmcpkg.Installed) (*StdHost, error) {
	st, err := g.Storage(world, r.ID)
	if err != nil {
		return nil, err
	}
	id, file := r.ID, filepath.Join(st.Dir, lastRunFile)
	var breached func()
	if world != "" { // a client-wide package has no world to be switched off in
		breached = func() { _ = m.MarkBreached(world, id) }
	}
	return &StdHost{
		ClientWide: world == "" && r.ClientWide,
		Storage:    st,
		Breached:   breached,
		Linked:     stdLinked{m, world, id},
		Allowed: func(permission string) bool {
			if m.stdMay(g, world, id, permission) {
				return true
			}
			// a yes for this session only is kept by the client's permission manager
			if strings.HasPrefix(permission, gmcpkg.EnginePlatform+"/gmcp:") && engineCap(permission) != perm.GMCPSupports {
				// GMCP, decided by Decide as for JavaScript: a send from the declaration and the
				// install answer; the rest a package has in its own world (stdImplicit)
				pm := m.o.Perms
				return pm != nil && pm() != nil && pm().Check(m.stdPrincipal(world, id), engineCap(permission)) == perm.Allow
			}
			pm := m.stdAsks(permission)
			return pm != nil && pm.Check(m.stdPrincipal(world, id), engineCap(permission)) == perm.Allow
		},
		Ask: func(permission string) bool { return m.stdAskUse(world, id, permission) },
		LastRun: func() string {
			b, err := os.ReadFile(file)
			if err != nil {
				return ""
			}
			return strings.TrimSpace(string(b))
		},
		SetLastRun: func(v string) {
			if v == "" {
				_ = os.Remove(file)
				return
			}
			// the folder is gone when the package was removed with its data
			if _, err := os.Stat(st.Dir); err == nil {
				_ = os.WriteFile(file, []byte(v+"\n"), 0o600)
			}
		},
	}, nil
}

// stdAsksAndRestarts: asked when first used, by calls that answer at once and so fail until the
// player says yes. The package is started again then, so that what it asked for is done.
func stdAsksAndRestarts(permission string) bool {
	switch engineCap(permission) {
	case perm.UIArrangement, perm.UITheme, perm.InputModes, perm.UIBar:
		return strings.HasPrefix(permission, gmcpkg.EnginePlatform+"/")
	}
	return false
}

// stdAsks is the client's permission manager when permission is one asked at first use.
func (m *Manager) stdAsks(permission string) *perm.Manager {
	if m.o.Perms == nil || permission != "input" && permission != "ui:commands" && !stdAsksAndRestarts(permission) {
		return nil
	}
	return m.o.Perms()
}

// stdAskUse asks the player about a permission a package uses for the first time: once at a
// time, through the client's own prompt, and only for what the package declared (Decide).
func (m *Manager) stdAskUse(world, id, permission string) bool {
	// what is already held (given at install, or by WaypointMU's signature) is not asked about
	if g, err := m.Std(); err == nil && m.stdMay(g, world, id, permission) {
		return true
	}
	pm := m.stdAsks(permission)
	if pm == nil {
		return false
	}
	p, c := m.stdPrincipal(world, id), engineCap(permission)
	switch pm.Check(p, c) {
	case perm.Allow:
		return true
	case perm.Deny:
		return false
	}
	k := stdRunKey(world, id) + "\x00" + permission
	if m.stdPending[k] {
		return true
	}
	why := ""
	if r, ok := m.stdGet(world, id); ok {
		for _, d := range r.Permissions {
			if d.Name == permission {
				why = d.Reason
			}
		}
	}
	if m.stdPending == nil {
		m.stdPending = map[string]bool{}
	}
	m.stdPending[k] = true
	answered, granted, returned := false, false, false
	pm.Request(p, c, why, func(ok bool) {
		delete(m.stdPending, k)
		answered, granted = true, ok
		run := stdRunKey(world, id)
		if ok && returned && stdAsksAndRestarts(permission) {
			if m.stdRestart == nil {
				m.stdRestart = map[string]bool{}
			}
			m.stdRestart[run] = true
		}
		// started again once, when the last of this package's questions is answered
		for other := range m.stdPending {
			if strings.HasPrefix(other, run+"\x00") {
				return
			}
		}
		if m.stdRestart[run] {
			delete(m.stdRestart, run)
			if _, err := m.stdReload(world, id); err != nil {
				m.logf(world, "%% %s could not be started again: %v", id, err)
			}
		}
	})
	returned = true
	return !answered || granted
}

// MaySend reports whether what owner ("pkg:<id>", "ext:<id>") put on screen may send its command
// to world when the player uses it: for a package of the standard only with "send". Anyone else's
// is decided as before. The clients ask it for every command a widget runs.
func (m *Manager) MaySend(world, owner string) bool {
	id, ok := strings.CutPrefix(owner, "pkg:")
	if !ok {
		if id, ok = strings.CutPrefix(owner, "ext:"); !ok {
			return true
		}
		world = ""
	}
	if !IsStdID(id) {
		return true
	}
	if _, ok := m.stdGet(world, id); !ok {
		return true
	}
	g, err := m.Std()
	if err != nil {
		return false
	}
	return m.stdMay(g, world, id, "send")
}

func stdWantsMudlet(r gmcpkg.Installed) bool {
	mudlet := false
	for _, t := range r.Targets {
		switch t.Platform {
		case gmcpkg.EnginePlatform, "waypointmu-client", "gnext":
			return false
		case "mudlet":
			mudlet = true
		}
	}
	return mudlet
}

// stdStop removes what a package made from its runtimes.
func (m *Manager) stdStop(world, id string, uninstall bool) { m.stdDrop(world, id, uninstall, false) }

// stdDrop is stdStop; luaGone says the world's Lua state is closed or new, so nothing is unloaded from it.
func (m *Manager) stdDrop(world, id string, uninstall, luaGone bool) {
	k := stdRunKey(world, id)
	lang := m.stdLoaded[k]
	run := m.stdRuns[k]
	delete(m.stdRuns, k)
	delete(m.waiting, k)
	delete(m.stdLoaded, k)
	delete(m.stdFailed, k)
	if lang == "" {
		return
	}
	if run != nil {
		if run.host != nil && run.host.Channel != nil {
			run.host.Channel.Close()
		}
		for i := len(run.started) - 1; i >= 0; i-- {
			m.stdUnloadScript(world, id, run.started[i], uninstall, luaGone)
		}
	}
	m.stdUnloadScript(world, id, lang, uninstall, luaGone)
}

func (m *Manager) stdUnloadScript(world, id, lang string, uninstall, luaGone bool) {
	rec := Record{Name: id, Kind: KindStd, World: world, Lang: lang}
	switch lang {
	case "tf":
		if m.o.TF != nil {
			m.o.TF.UnloadTF(rec.Owner())
		}
	case "js":
		if jt := m.jsTarget(world); jt != nil {
			jt.Unload(rec, uninstall)
		}
	default:
		if luaGone {
			return
		}
		var t Target
		if world == "" {
			if m.o.Global != nil {
				t = m.o.Global()
			}
		} else {
			t = m.target(world)
		}
		if t != nil {
			t.Unload(rec, uninstall)
		}
	}
}

// stdRunningIn are the places ("" client-wide) a package runs now.
func (m *Manager) stdRunningIn(id string) []string {
	var out []string
	for k := range m.stdLoaded {
		if w, i, _ := strings.Cut(k, "\x00"); i == id {
			out = append(out, w)
		}
	}
	slices.Sort(out)
	return out
}

func (m *Manager) stdStopAll(id string, uninstall bool) []string {
	in := m.stdRunningIn(id)
	for _, w := range in {
		m.stdStop(w, id, uninstall)
	}
	return in
}

// stdAttach runs a world's packages of t's language, as Attach does for the others.
func (m *Manager) stdAttach(world string, t Target) {
	js := isJSTarget(t)
	if !js {
		// a new Lua state: what was loaded into the old one is gone
		m.stdForgetLua(world)
	}
	if world == "" || len(m.stdRecords()) == 0 {
		return
	}
	m.stdAutoAdd(world, m.gameType(world))
	g, err := m.Std()
	if err != nil {
		m.logf(world, "%% packages: %v", err)
		return
	}
	list, err := g.Autostart(world)
	if err != nil {
		m.logf(world, "%% packages: %v", err)
		return
	}
	// a package on by default through its manifest is on here without a stored choice, so the store's autostart list
	// does not name it: the records as read (declaredDefault) do
	raw := map[string]bool{}
	for _, r := range m.stdRecordsRaw() {
		raw[r.ID] = r.Default
	}
	for _, r := range m.stdRecords() {
		if r.Default && !raw[r.ID] && r.Kind == "world" && !r.ClientWide && !r.Disabled && r.ActiveIn(world) && !slices.ContainsFunc(list, func(a gmcpkg.Installed) bool { return a.ID == r.ID }) {
			list = append(list, r)
		}
	}
	var due []string
	for _, a := range list {
		r, ok := m.stdGet(world, a.ID)
		if !ok || !stdListed(r, world) || r.Entry == nil || !stdUses(*r.Entry, js) {
			continue
		}
		if a := r.Worlds[world]; a.Reason == reasonBreached {
			continue
		}
		due = append(due, r.ID)
	}
	step, end := m.loading(world, len(due))
	defer end()
	var lt Target
	if !js {
		lt = t
	}
	for _, id := range due {
		step()
		if err := m.stdStart(world, id, lt); err != nil {
			m.logf(world, "%% package %s: %v", id, err)
		}
	}
}

// StartClientWide runs the client-wide packages that are switched on. A client calls it once
// its scripting is ready; calling it again starts only what is not running.
func (m *Manager) StartClientWide() {
	var due []string
	for _, r := range m.stdRecords() {
		g := stdGlobal(r)
		if g == nil || !inForce(*g) || r.Disabled || r.Entry == nil || !r.StartsIn("") && !r.Default && len(g.Included) == 0 {
			continue
		}
		if m.o.Stopped != nil && m.o.Stopped("") {
			return
		}
		// the folder may be shared with the other client: what was installed only for that one is not run here
		if g, err := m.Std(); err == nil && !g.ForThisHost(r) || m.needsDesktop(r) {
			continue
		}
		if !m.stdIsLoaded("", r.ID) {
			due = append(due, r.ID)
		}
	}
	step, end := m.loading("", len(due))
	defer end()
	for _, id := range due {
		step()
		if err := m.stdStart("", id, nil); err != nil {
			m.logf("", "%% package %s: %v", id, err)
		}
	}
}

// stdRecheck stops what may no longer run, after trust changed (a repository no longer
// trusted or removed, developer mode off) or a version was swapped.
func (m *Manager) stdRecheck() {
	g, err := m.Std()
	if err != nil {
		return
	}
	defer m.relinked()
	for k := range m.stdLoaded {
		world, id, _ := strings.Cut(k, "\x00")
		l, err := g.Load(world, id)
		switch {
		case err != nil:
			m.stdStop(world, id, false)
			m.stdFailed[k] = err
		case !l.RunsCode:
			m.stdStop(world, id, false)
			m.stdFailed[k] = fmt.Errorf("stopped: %s", l.Why)
			m.logf(world, "%% package %s was stopped: %s.", id, l.Why)
		}
	}
}

// ScriptsStopped is the kill switch (/scripts off) for a world, or with "" for the whole
// client: the packages running outside the Lua state (which the client closes) are stopped,
// and what was loaded is forgotten, so that it runs again when scripts are on.
func (m *Manager) ScriptsStopped(world string) {
	for k := range m.stdLoaded {
		w, id, _ := strings.Cut(k, "\x00")
		if world != "" && w != world {
			continue
		}
		m.stdDrop(w, id, false, true) // the client closes the Lua states itself
	}
	if world == "" {
		for w := range m.loaded {
			delete(m.loaded, w)
		}
		return
	}
	delete(m.loaded, SafeWorld(world))
}

// ---------------------------------------------------------------- memory

// MaxOfficialScriptMemory is the most script memory a manifest may ask for.
const MaxOfficialScriptMemory = 256 << 20

// stdMemory is what a loaded package's manifest asks for with attributes.script_memory_mb, up to
// MaxOfficialScriptMemory. Only the client's own packages (Official) are given it.
func (m *Manager) stdMemory(l gmcpkg.Loaded) int64 {
	if !m.Official(l) {
		return 0
	}
	return requestedMemory(l.Manifest.Attributes)
}

func requestedMemory(attributes map[string]any) int64 {
	mb, ok := attributes["script_memory_mb"].(float64)
	if !ok || !(mb >= 1) {
		return 0
	}
	return int64(min(mb, MaxOfficialScriptMemory>>20)) << 20
}

// ---------------------------------------------------------------- permissions

// engineCap is a permission of the standard in the engine's words.
func engineCap(name string) perm.Capability {
	switch name {
	case "send":
		return perm.SessionSend
	case "lines":
		return perm.SessionLines
	}
	return perm.Capability(strings.TrimPrefix(name, gmcpkg.EnginePlatform+"/"))
}

// stdImplicit is what the engine gives every package in its own world without a declaration
// (perm's implicit list without send and lines, which the standard asks a package to declare).
func stdImplicit(c perm.Capability) bool {
	if _, send := perm.GMCPSendName(c); send {
		return false // sending GMCP to the game is declared, like send and lines
	}
	switch c {
	case perm.UIWorld, perm.Store, perm.Media, perm.FetchGamePacks:
		return true
	}
	return strings.HasPrefix(string(c), "gmcp:") && c != perm.GMCPSupports
}

// permNames are the names a capability can have in a package's manifest and grants. The standard
// itself defines a few names bare (ui:client, ui:menu, ui:commands, worlds:all), so gmcpkg's
// EnginePermission gives those without the engine's prefix; a package written for the engine
// declares and is granted them with the prefix (waypointmu-engine/ui:client). Both mean the one
// capability.
func permNames(c perm.Capability) []string {
	a, b := gmcpkg.EnginePermission(string(c)), gmcpkg.EnginePlatform+"/"+string(c)
	if a == b {
		return []string{a}
	}
	return []string{a, b}
}

// grantName is the name to record an answer under: the one the package declares, else the standard's.
func grantName(r gmcpkg.Installed, c perm.Capability) string {
	names := permNames(c)
	for _, n := range names {
		if slices.ContainsFunc(r.Permissions, func(p gmcpkg.Permission) bool { return p.Name == n }) {
			return n
		}
	}
	// a declared blank form (ui:bar) answers a question about one target of it (ui:bar:input.above)
	for _, p := range r.Permissions {
		if strings.HasPrefix(p.Name, gmcpkg.EnginePlatform+"/") && perm.Covers(engineCap(p.Name), c) {
			return p.Name
		}
	}
	return names[0]
}

// blankOf is the blank form that covers a targeted capability in perm.Covers (ui:bar covers
// ui:bar:input.above), which the standard's own coverage rules do not know.
func blankOf(c perm.Capability) (perm.Capability, bool) {
	for _, b := range []perm.Capability{perm.UISlot, perm.UIBar, perm.UIOverlayOther} {
		if strings.HasPrefix(string(c), string(b)+":") {
			return b, true
		}
	}
	return "", false
}

// stdAllowed reports whether the package may use c: it declared and was granted c under either
// of its names, or the blank form that covers it.
func stdAllowed(g *gmcpkg.Manager, world, id string, c perm.Capability) bool {
	caps := []perm.Capability{c}
	if b, ok := blankOf(c); ok {
		caps = append(caps, b)
	}
	for _, x := range caps {
		for _, n := range permNames(x) {
			if ok, err := g.Allowed(world, id, n); err == nil && ok {
				return true
			}
		}
	}
	return false
}

// stdSendAllowed reports whether the package declared gmcp:<name> for c, or a prefix of it that
// covers it, and was granted that.
func stdSendAllowed(g *gmcpkg.Manager, r gmcpkg.Installed, p perm.Principal, c perm.Capability) bool {
	for _, d := range r.Permissions {
		dc := engineCap(d.Name)
		if !strings.HasPrefix(string(dc), "gmcp:") || dc == perm.GMCPSupports || !perm.Covers(dc, c) {
			continue
		}
		if ok, err := g.Allowed(p.World, p.ID, d.Name); err == nil && ok {
			return true
		}
	}
	return false
}

func stdDeclares(r gmcpkg.Installed, c perm.Capability) bool {
	return slices.ContainsFunc(r.Permissions, func(p gmcpkg.Permission) bool { return perm.Covers(engineCap(p.Name), c) })
}

// Decide implements perm.Records: a package of the standard may use what it declared and the
// player allowed.
func (m *Manager) Decide(p perm.Principal, c perm.Capability) (perm.Decision, bool) {
	if !IsStdID(p.ID) {
		return 0, false
	}
	r, ok := m.stdGet(p.World, p.ID)
	if !ok {
		return perm.Deny, true
	}
	g, err := m.Std()
	if err != nil {
		return perm.Deny, true
	}
	if c == perm.SessionCapture {
		// a quiet read sends commands and reads the answers: it takes both of the standard's
		// permissions, and neither one alone
		for _, name := range []string{"send", "lines"} {
			if !m.stdMay(g, p.World, p.ID, name) {
				return perm.Deny, true
			}
		}
		return perm.Allow, true
	}
	// sending GMCP is decided as the gmcp:<name> the package declares: its declaration (or a
	// declared prefix that covers it) and the player's yes at install
	sendName, isSend := perm.GMCPSendName(c)
	if isSend {
		c = perm.GMCP(sendName)
		if stdSendAllowed(g, r, p, c) || m.signedAllows(g, r, p.World, c) {
			return perm.Allow, true
		}
		return perm.Deny, true
	}
	if stdAllowed(g, p.World, p.ID, c) {
		return perm.Allow, true
	}
	grants, err := g.Grants()
	if err != nil {
		return perm.Deny, true
	}
	for _, x := range grants {
		if x.ID == p.ID && x.Signer == r.Signer && (x.Where == p.World || x.Where == "*") && !x.Allowed && perm.Covers(engineCap(x.Permission), c) {
			return perm.Deny, true
		}
	}
	switch {
	case m.signedAllows(g, r, p.World, c):
		return perm.Allow, true
	case stdImplicit(c):
		return perm.Allow, true
	case stdDeclares(r, c):
		return perm.Ask, true
	}
	return perm.Deny, true
}

// Remember implements perm.Records: a "yes, always" is kept with the package.
func (m *Manager) Remember(p perm.Principal, c perm.Capability, world string) (bool, error) {
	if !IsStdID(p.ID) {
		return false, nil
	}
	g, err := m.Std()
	if err != nil {
		return true, err
	}
	yes := true
	name := gmcpkg.EnginePermission(string(c))
	if r, ok := m.stdGet(p.World, p.ID); ok {
		name = grantName(r, c)
	}
	defer m.stdChanged()
	return true, g.SetGrant("", p.ID, world, name, &yes)
}

// StdGrants are the remembered yes answers of the standard's packages, as the clients' list of
// granted permissions shows them.
func (m *Manager) StdGrants() []perm.Grant {
	if len(m.stdRecords()) == 0 {
		return nil
	}
	g, err := m.Std()
	if err != nil {
		return nil
	}
	all, err := g.Grants()
	if err != nil {
		return nil
	}
	var out []perm.Grant
	for _, x := range all {
		if x.Allowed {
			out = append(out, perm.Grant{World: x.Where, Subject: x.ID, Key: x.Signer, Cap: engineCap(x.Permission), Remember: true})
		}
	}
	return out
}

// ForgetGrant takes back one answer of a package of the standard: it is asked again.
func (m *Manager) ForgetGrant(world, id string, c perm.Capability) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	defer m.stdChanged()
	// a signed package holds what nobody answered: taking one back there is a "no"
	var v *bool
	if r, ok := m.stdGet(world, id); ok && m.SignedByWaypointMU(r) && stdDeclares(r, c) {
		no := false
		v = &no
	}
	for _, n := range permNames(c) {
		if err := g.SetGrant("", id, world, n, v); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) stdPrincipal(world, id string) perm.Principal {
	p := perm.Principal{Kind: perm.WorldPkg, ID: id, World: world}
	r, ok := m.stdGet(world, id)
	if !ok {
		return p
	}
	p.Hash = nz(r.Signer, "sha256:"+r.Archive)
	p.Pushed = strings.HasPrefix(r.Origin, "game:")
	if world == "" && r.ClientWide {
		p.Kind = perm.Extension
		// only what runs client-wide can be official; a linked folder needs developer mode on
		p.Official = m.officialRecord(r) || r.Linked != "" && r.Path == gmcpkg.Developer
	}
	return p
}

func stdTargetNames(r gmcpkg.Installed) string {
	var out []string
	for _, t := range r.Targets {
		out = append(out, t.Platform)
	}
	return strings.Join(out, ", ")
}
