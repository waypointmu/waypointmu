// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
	"github.com/waypointmu/waypointmu/vfs"
)

// Packages: the layer is the runtime the package manager (pkg/mpkg) loads Mudlet packages into
// (it implements mpkg.Target), and Mudlet's package functions (installPackage, getPackages, ...)
// reach the manager through Options.Packages.

// PackageHost is the package manager as the layer uses it (*mpkg.Manager implements it).
type PackageHost interface {
	Attach(world string, t mpkg.Target)
	Detach(world string)
	List(world string) []mpkg.Record
	Install(q mpkg.Request, done mpkg.Done)
	Link(world, p string, done mpkg.Done)
	Uninstall(world, name string, done mpkg.Done)
	Reload(world, name string) (string, error)
	Access(world, name, p string, write bool) error
	Offer(world string, o mpkg.GameOffer)
}

var _ mpkg.Target = (*Layer)(nil)

// PkgSettingsSource is the optional part of PackageHost behind wpmu.pkg.settings
// (*mpkg.Manager implements it; docs/design/25 phase H).
type PkgSettingsSource interface {
	PackageSettings(world, owner string) (*mpkg.PackageSettings, bool)
}

var (
	_ lua.PkgSettings     = (*mpkg.PackageSettings)(nil)
	_ lua.PkgSettingsHost = (*Layer)(nil)
)

// PkgSettings implements lua.PkgSettingsHost: a package's own settings in the layer's world,
// from the package manager.
func (m *Layer) PkgSettings(world, owner string) (lua.PkgSettings, bool) {
	src, ok := m.opts.Packages.(PkgSettingsSource)
	if !ok {
		return nil, false
	}
	if world == "" {
		world = m.opts.World
	}
	ps, ok := src.PackageSettings(world, owner)
	if !ok || ps == nil {
		return nil, false
	}
	return ps, true
}

// Mudlet implements mpkg.Target: the layer runs when Mudlet's library loaded.
func (m *Layer) Mudlet() bool { return m.ok() }

// LoadMudlet implements mpkg.Target: the package's documents become permanent items owned by
// rec.Owner(), its folder is shown to its scripts at /profile/<name>, its variables are restored,
// its scripts run (in tree order) and its timers start; install then raises sysInstall and
// sysInstallPackage. Items that do not compile are reported and the rest load, as in Mudlet.
func (m *Layer) LoadMudlet(rec mpkg.Record, a *mpkg.Archive, install bool) error {
	if !m.ok() {
		return ErrNotInstalled
	}
	defer m.uiRateExempt()() // loading, its install events and its sysLoadEvent (limits.go)
	owner, world := rec.Owner(), m.opts.World
	m.pkgLoading++
	loading := true
	done := func() {
		if loading {
			loading = false
			m.pkgLoading--
		}
	}
	defer done()
	m.removeOwnedAll(owner)
	if m.pkgDirs == nil {
		m.pkgDirs = map[string]vfs.FS{}
	}
	// /profile/<name>: for an installed package, the world's copy-on-write view over its
	// library copy (its writes are this world's alone, docs/design/25 1.4); a linked one's folder
	d, err := mpkg.OpenView(rec)
	if err != nil {
		return fmt.Errorf("%s: %w", rec.Name, err)
	}
	if d != nil {
		m.pkgDirs[rec.Name] = d
	}
	var errs []string
	var docs []*mpkg.Doc
	for _, name := range a.DocNames() {
		docs = append(docs, a.Docs[name])
	}
	// each kind's items in a folder named after the package, as Mudlet's XMLimport puts them
	var scripts, timers []*pitem
	for _, f := range packageFolders(rec.Name, owner, docs) {
		p := m.addItem(nil, f, &errs)
		switch f.Kind {
		case mpkg.KindScript:
			scripts = append(scripts, p)
		case mpkg.KindTimer:
			timers = append(timers, p)
		}
	}
	for _, d := range docs {
		m.setVariables(d.Variables)
	}
	errs = append(errs, m.runScripts(scripts, world)...)
	m.armTimers(timers)
	m.markDirty()
	done() // what its install events change is the package's own doing
	if install {
		m.raise(world, "sysInstall", glua.LString(rec.Name))
		// a sysInstall handler can have taken the package away again: then it is not announced
		if m.stillInstalled(rec.Name) {
			m.raise(world, "sysInstallPackage", glua.LString(rec.Name), glua.LString(rec.Source))
		}
	}
	if !m.attaching {
		// installed, enabled or reloaded while the world runs: the package hears the
		// sysLoadEvent it would hear at the next start (only it), so a UI it builds then shows now
		m.raiseOwned(owner, "sysLoadEvent")
	}
	m.emit()
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// LoadWPK implements mpkg.Target: a Lua .wpk world package's entry runs under its owner in an
// environment of its own, which reads the Mudlet globals through to the shared Mudlet table. Its
// gnext is its own (bound to the package, with the manifest's <subscribe> list), and start(gnext)
// runs in the record's world once the entry has loaded.
func (m *Layer) LoadWPK(rec mpkg.Record, src []byte) error {
	if rec.Lang != "lua" {
		return fmt.Errorf("%s is a %s package; only Lua world packages run from /package so far", rec.Name, rec.Lang)
	}
	if rec.Std != nil {
		// a package written for this engine runs as in any world, not in Mudlet's globals
		return loadStd(m.r, rec, src)
	}
	owner := rec.Owner()
	env := m.r.NewPackageEnv(owner, m.env)
	m.r.SetSubscribe(owner, rec.Subscribe)
	m.r.SetListen(owner, rec.Listen)
	end := m.uiRateExempt()
	err := m.r.Run(env, owner, "@"+rec.Name+"/"+rec.Entry, string(src))
	if err == nil {
		err = m.r.StartPackage(owner, rec.World)
	}
	end()
	m.emit()
	return err
}

// Unload implements mpkg.Target: uninstall raises sysUninstall and sysUninstallPackage first (the
// package can clean up), then everything rec.Owner() made goes: its rules, items, temp triggers,
// timers, keys, event handlers, buttons and windows, and its folder mount.
func (m *Layer) Unload(rec mpkg.Record, uninstall bool) {
	if !m.ok() {
		return
	}
	if uninstall {
		m.raise(m.opts.World, "sysUninstall", glua.LString(rec.Name))
		m.raise(m.opts.World, "sysUninstallPackage", glua.LString(rec.Name))
	}
	m.r.EndPackage(rec.Owner(), uninstall)
	m.pkgLoading++
	m.r.Unload(rec.Owner()) // the runtime's rules, then UnloadOwner here
	m.removeOwnedAll(rec.Owner())
	m.pkgLoading--
	m.emit()
}

// Owned implements mpkg.Target.
func (m *Layer) Owned(owner string) map[string]int {
	if !m.ok() {
		return nil
	}
	return m.ownedCounts(owner)
}

// removeOwnedAll removes every window, item, handler and mount owner has.
func (m *Layer) removeOwnedAll(owner string) {
	if len(m.RemoveOwned(owner)) > 0 {
		m.markDirty()
	}
	m.removeOwnedItems(owner)
	if name, ok := strings.CutPrefix(owner, "pkg:"); ok {
		if d, ok := m.pkgDirs[name].(io.Closer); ok {
			_ = d.Close()
		}
		delete(m.pkgDirs, name)
	}
}

// ---------------------------------------------------------------- event handlers by owner

// handler is a C-level event handler (registerAnonymousEventHandler before Other.lua replaced it,
// and the event handlers of package scripts).
type handler struct {
	fn     glua.LValue
	owner  string
	script *pitem // a package script's handler: only while the script is enabled
}

func (m *Layer) addHandler(ev string, fn glua.LValue, owner string, script *pitem) {
	m.handlers[ev] = append(m.handlers[ev], handler{fn: fn, owner: owner, script: script})
}

// ownLuaHandlers wraps Mudlet's Lua registerAnonymousEventHandler (Other.lua) so a handler a
// package registers runs as the package and is killed when it goes.
func (m *Layer) ownLuaHandlers() {
	L := m.L
	orig, ok := m.env.RawGetString("registerAnonymousEventHandler").(*glua.LFunction)
	if !ok {
		return
	}
	m.env.RawSetString("registerAnonymousEventHandler", L.NewFunction(func(L *glua.LState) int {
		owner := m.owner()
		n := L.GetTop()
		args := make([]glua.LValue, n)
		for i := range n {
			args[i] = L.Get(i + 1)
		}
		pkgOwned := strings.HasPrefix(owner, "pkg:")
		if pkgOwned && n >= 2 {
			switch f := args[1].(type) {
			case *glua.LFunction, glua.LString:
				args[1] = L.NewFunction(func(L *glua.LState) int {
					fn := m.resolveHandler(f)
					if fn == nil {
						return 0
					}
					cargs := make([]glua.LValue, L.GetTop())
					for i := range cargs {
						cargs[i] = L.Get(i + 1)
					}
					v, _ := m.call(lua.CallHandler, owner, m.world(), fn, cargs...)
					L.Push(v)
					return 1
				})
			}
		}
		top := L.GetTop()
		L.Push(orig)
		for _, a := range args {
			L.Push(a)
		}
		L.Call(len(args), glua.MultRet)
		nret := L.GetTop() - top
		if pkgOwned && nret > 0 {
			if id, ok := L.Get(top + 1).(glua.LNumber); ok {
				if m.luaHandlers == nil {
					m.luaHandlers = map[string][]glua.LNumber{}
				}
				m.luaHandlers[owner] = append(m.luaHandlers[owner], id)
				if ev, ok := args[0].(glua.LString); ok {
					if wrapped, ok := args[1].(*glua.LFunction); ok {
						if m.luaOwned == nil {
							m.luaOwned = map[string][]ownedHandler{}
						}
						m.luaOwned[owner] = append(m.luaOwned[owner], ownedHandler{event: string(ev), id: id, fn: wrapped})
					}
				}
			}
		}
		return nret
	}))
}

// ownedHandler is a Lua-level handler a package registered (its wrapped function).
type ownedHandler struct {
	event string
	id    glua.LNumber
	fn    *glua.LFunction
}

// raiseOwned delivers an event to one owner's handlers only: a package enabled or reloaded while
// the world runs hears sysLoadEvent again, so a UI it builds then comes back, without every other
// package building its UI twice.
func (m *Layer) raiseOwned(owner, event string, args ...glua.LValue) {
	for _, h := range append([]ownedHandler(nil), m.luaOwned[owner]...) {
		if h.event == event {
			_, _ = m.call(lua.CallHandler, owner, m.opts.World, h.fn, append([]glua.LValue{glua.LString(event)}, args...)...)
		}
	}
	for _, h := range append([]handler(nil), m.handlers[event]...) {
		if h.owner == owner {
			if fn := m.resolveHandler(h.fn); fn != nil {
				_, _ = m.call(lua.CallHandler, owner, m.opts.World, fn, glua.LString(event))
			}
		}
	}
	m.emit()
}

// killLuaHandlers kills the Lua-level handlers owner registered.
func (m *Layer) killLuaHandlers(owner string) {
	ids := m.luaHandlers[owner]
	delete(m.luaHandlers, owner)
	delete(m.luaOwned, owner)
	if len(ids) == 0 {
		return
	}
	kill, ok := m.env.RawGetString("killAnonymousEventHandler").(*glua.LFunction)
	if !ok {
		return
	}
	for _, id := range ids {
		_, _ = m.call(lua.CallHandler, "mudlet", m.opts.World, kill, id)
	}
}

// luaHandlerCount is how many of owner's Lua-level handlers are still registered.
func (m *Layer) luaHandlerCount(owner string) int {
	ids := m.luaHandlers[owner]
	if len(ids) == 0 {
		return 0
	}
	h, ok := m.env.RawGetString("handlerTable").(*glua.LTable)
	if !ok {
		return len(ids)
	}
	_ = h
	return len(ids)
}

// ---------------------------------------------------------------- files

// pkgOf is the package the running call belongs to ("" for the player's own scripts).
func (m *Layer) pkgOf() string {
	name, _ := strings.CutPrefix(m.owner(), "pkg:")
	if name == m.owner() {
		return ""
	}
	return name
}

// checkAccess applies the package rule to a /profile path: a package's scripts use their own
// folder (/profile/<name>, /profile/packages/<name>) and what the player granted.
func (m *Layer) checkAccess(p string, write bool) error {
	name := m.pkgOf()
	if name == "" {
		return nil
	}
	if p == libPrefix || strings.HasPrefix(p, libPrefix+"/") || p == transPrefix || strings.HasPrefix(p, transPrefix+"/") {
		return nil
	}
	for _, own := range []string{HomeDir + "/" + name, HomeDir + "/packages/" + name} {
		if p == own || strings.HasPrefix(p, own+"/") {
			return nil
		}
	}
	if !write && p == HomeDir {
		return nil // listing the home itself
	}
	if m.opts.Packages != nil {
		return m.opts.Packages.Access(m.opts.World, name, p, write)
	}
	return fmt.Errorf("package %s may use only its own folder (/profile/%s)", name, name)
}

// pkgMount resolves /profile/<name>/... (and /profile/packages/<name>/..., where builds before
// the library kept a package's files) to a package's own folder.
func (m *Layer) pkgMount(p string) (vfs.FS, string, bool) {
	rest, ok := strings.CutPrefix(p, HomeDir+"/")
	if !ok || len(m.pkgDirs) == 0 {
		return nil, "", false
	}
	first, sub, _ := strings.Cut(rest, "/")
	if first == "packages" && sub != "" {
		if f, s2, ok := m.pkgMount(HomeDir + "/" + sub); ok {
			return f, s2, true
		}
	}
	d, ok := m.pkgDirs[first]
	if !ok {
		return nil, "", false
	}
	if sub == "" {
		sub = "."
	}
	return d, sub, true
}

// ---------------------------------------------------------------- Lua functions

func (m *Layer) installPackages() {
	host := func(L *glua.LState, fname string) PackageHost {
		if m.opts.Packages == nil {
			L.RaiseError("%s: this client has no package manager", fname)
		}
		return m.opts.Packages
	}
	list := func(linked bool) []mpkg.Record {
		if m.opts.Packages == nil {
			return nil
		}
		var out []mpkg.Record
		for _, r := range m.opts.Packages.List(m.opts.World) {
			if r.Kind == mpkg.KindMudlet && r.Linked == linked {
				out = append(out, r)
			}
		}
		return out
	}
	names := func(L *glua.LState, rs []mpkg.Record) int {
		t := L.NewTable()
		for _, r := range rs {
			t.Append(glua.LString(r.Name))
		}
		L.Push(t)
		return 1
	}
	report := func(what string) mpkg.Done {
		return func(msg string, err error) {
			if err != nil {
				m.r.Logf(lua.LogWarn, "mudlet", "%s: %v", what, err)
			} else if msg != "" {
				m.r.Logf(lua.LogInfo, "mudlet", "%s", msg)
			}
		}
	}
	m.fn("getPackages", func(L *glua.LState) int { return names(L, list(false)) })
	m.fn("getModules", func(L *glua.LState) int { return names(L, list(true)) })
	info := func(linked bool) glua.LGFunction {
		return func(L *glua.LState) int {
			name := L.CheckString(1)
			for _, r := range list(linked) {
				if !strings.EqualFold(r.Name, name) {
					continue
				}
				vals := map[string]string{}
				for k, v := range r.Info {
					vals[k] = v
				}
				for k, v := range m.pkgInfo[r.Name] {
					vals[k] = v
				}
				if L.GetTop() >= 2 && L.Get(2) != glua.LNil {
					if v, ok := vals[L.CheckString(2)]; ok {
						L.Push(glua.LString(v))
						return 1
					}
					L.Push(glua.LString(""))
					return 1
				}
				t := L.NewTable()
				for k, v := range vals {
					t.RawSetString(k, glua.LString(v))
				}
				L.Push(t)
				return 1
			}
			L.Push(glua.LNil)
			L.Push(glua.LString(fmt.Sprintf("package %q is not installed", name)))
			return 2
		}
	}
	m.fn("getPackageInfo", info(false))
	m.fn("getModuleInfo", info(true))
	setInfo := func(L *glua.LState) int {
		name, key, val := L.CheckString(1), L.CheckString(2), L.CheckString(3)
		if m.pkgInfo == nil {
			m.pkgInfo = map[string]map[string]string{}
		}
		if m.pkgInfo[name] == nil {
			m.pkgInfo[name] = map[string]string{}
		}
		m.pkgInfo[name][key] = val
		L.Push(glua.LTrue)
		return 1
	}
	m.fn("setPackageInfo", setInfo)
	m.fn("setModuleInfo", setInfo)
	// A script cannot install or link code, nor ask to: only the player does (/package).
	refuse := func(fname, command string) glua.LGFunction {
		return func(L *glua.LState) int {
			arg := L.CheckString(1)
			why := "a script cannot install code. Type " + command + " " + arg + " yourself."
			report(fname+"("+arg+")")("", errors.New(why))
			L.Push(glua.LFalse)
			L.Push(glua.LString(why))
			return 2
		}
	}
	m.fn("installPackage", refuse("installPackage", "/package install"))
	m.fn("installModule", refuse("installModule", "/package link"))
	uninstall := func(fname string) glua.LGFunction {
		return func(L *glua.LState) int {
			name := L.CheckString(1)
			host(L, fname).Uninstall(m.opts.World, name, report(fname+"("+name+")"))
			L.Push(glua.LTrue)
			return 1
		}
	}
	m.fn("uninstallPackage", uninstall("uninstallPackage"))
	m.fn("uninstallModule", uninstall("uninstallModule"))
	m.fn("reloadModule", func(L *glua.LState) int {
		name := L.CheckString(1)
		h := host(L, "reloadModule")
		gen := m.gen
		// after this call returns: the module's own code may be what is running
		m.r.Host().Schedule(0, func() {
			if m.gen == gen {
				report("reloadModule(" + name + ")")(h.Reload(m.opts.World, name))
			}
		})
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("getModulePath", func(L *glua.LState) int {
		name := L.CheckString(1)
		for _, r := range list(true) {
			if strings.EqualFold(r.Name, name) {
				L.Push(glua.LString(HomeDir + "/" + r.Name))
				return 1
			}
		}
		return warn(L, false, "module doesn't exist")
	})

	// keys, scripts and buttons by name
	onoff := func(fname, kind string, on bool) {
		m.fn(fname, func(L *glua.LState) int {
			name := idArg(L, 1)
			found := m.setPermEnabled(kind, name, on)
			if kind == "key" {
				for _, k := range m.tkeys {
					if !k.removed && strconv.Itoa(k.id) == name {
						k.off, found = !on, true
					}
				}
			}
			if !found && kind == "script" {
				return mxWarn(L, fmt.Sprintf("script '%s' not found", name))
			}
			L.Push(glua.LBool(found))
			return 1
		})
	}
	onoff("enableKey", "key", true)
	onoff("disableKey", "key", false)
	onoff("enableScript", "script", true)
	onoff("disableScript", "script", false)
	m.fn("tempKey", func(L *glua.LState) int {
		mods, i := 0, 1
		if L.GetTop() > 2 {
			mods, i = mxInt(L, "tempKey", 1, "key modifier", true), 2
		}
		code := mxInt(L, "tempKey", i, "key code", false)
		if code < 0 || code > qtKeyUnknown {
			return mxWarn(L, fmt.Sprintf("%d is not a key code", code))
		}
		switch L.Get(i + 1).(type) {
		case *glua.LFunction, glua.LString, glua.LNumber:
		default:
			L.RaiseError("tempKey: bad argument #%d type (lua script as string or function expected, got %s!)", i+1, luaTypename(L, i+1))
		}
		fn := m.codeArg(L, i+1, "tempKey")
		m.nextKey++
		m.tkeys = append(m.tkeys, &tkey{id: m.nextKey, code: code, mods: mods, fn: fn, owner: m.owner()})
		L.Push(glua.LNumber(m.nextKey))
		return 1
	})
	m.fn("killKey", func(L *glua.LState) int {
		id := idArg(L, 1)
		for _, k := range m.tkeys {
			if !k.removed && strconv.Itoa(k.id) == id {
				k.removed = true
				L.Push(glua.LTrue)
				return 1
			}
		}
		L.Push(glua.LFalse)
		return 1
	})
	m.fn("setTriggerStayOpen", func(L *glua.LState) int {
		name := L.CheckString(1)
		n := L.CheckInt(2)
		found := m.permNamed("trigger", name, func(p *pitem) { p.keep = n })
		// temp triggers too (TriggerUnit::setTriggerStayOpen looks every trigger up by name);
		// a fire that sets it keeps what it set (stayOpenSets)
		m.ts.stayOpenSets++
		for _, t := range m.trigs {
			if t.removed || t.name != name {
				continue
			}
			found = true
			if t.p != nil {
				t.p.keep = n
			} else {
				t.keep = n
			}
		}
		L.Push(glua.LBool(found))
		return 1
	})
}

// ---------------------------------------------------------------- Client.GUI

// clientGUI handles a game's Client.GUI message (GMCP JSON {version, url} or the raw
// "version\nurl" form) by handing it to the package manager, which applies the world's
// Automatic/Ask/Never setting.
func (m *Layer) clientGUI(data []byte) {
	if m.opts.Packages == nil {
		return
	}
	var o mpkg.GameOffer
	var j struct {
		Version any    `json:"version"`
		URL     string `json:"url"`
		SHA256  string `json:"sha256"`
	}
	if err := json.Unmarshal(data, &j); err == nil && j.URL != "" {
		o = mpkg.GameOffer{Version: fmt.Sprint(j.Version), URL: j.URL, SHA256: j.SHA256}
	} else {
		var s string
		if json.Unmarshal(data, &s) != nil {
			s = string(data)
		}
		v, u, _ := strings.Cut(strings.TrimSpace(s), "\n")
		o = mpkg.GameOffer{Version: strings.TrimSpace(v), URL: strings.TrimSpace(u)}
	}
	if o.URL == "" {
		return
	}
	pkgs := m.opts.Packages
	world := m.opts.World
	gen := m.gen
	m.r.Host().Schedule(0, func() {
		if m.gen == gen {
			pkgs.Offer(world, o)
		}
	})
}

// ---------------------------------------------------------------- buttons

// toolbarWinID names a toolbar's window.
func toolbarWinID(name string) string { return "mudlet:toolbar:" + name }

// syncToolbars shows each top-level button group as a docked toolbar of buttons (07: a row of
// button widgets in a docked box; push-down buttons show their state).
func (m *Layer) syncToolbars(want map[string]bool) {
	// a package's folder holds its toolbars (ActionUnit::getToolBarList)
	var bars []*pitem
	for _, tb := range m.items.buttons {
		if !tb.on() {
			continue
		}
		if isPackageFolder(tb.it) {
			for _, c := range tb.children {
				if c.on() && (c.it.Folder || len(c.children) > 0) {
					bars = append(bars, c)
				}
			}
			continue
		}
		if !tb.it.Folder && len(tb.children) == 0 {
			continue // a lone button outside a toolbar: Mudlet shows it in no toolbar either
		}
		bars = append(bars, tb)
	}
	{
		for _, bar := range bars {
			id := toolbarWinID(bar.it.Name + "#" + strconv.Itoa(bar.id))
			dir, dock := "row", "top"
			if bar.it.Orientation == 1 {
				dir, dock = "col", "left"
			}
			root := &ui.Node{ID: "bar", Widget: dir, Props: map[string]ui.Value{}}
			var add func(ps []*pitem)
			add = func(ps []*pitem) {
				for _, b := range ps {
					if !b.on() {
						continue
					}
					if len(b.children) > 0 && b.code == nil && b.it.Command == "" {
						add(b.children) // a menu: its buttons inline
						continue
					}
					text := b.it.Name
					if b.it.Push && b.push {
						text = "[" + text + "]"
					}
					root.Children = append(root.Children, &ui.Node{ID: ui.NodeID("b" + strconv.Itoa(b.id)), Widget: "button",
						Props: map[string]ui.Value{"text": text},
						On:    map[string]ui.Action{"click": {Callback: "button:" + strconv.Itoa(b.id) + ":click"}}})
				}
			}
			add(bar.children)
			if len(root.Children) == 0 {
				continue
			}
			want[id] = true
			spec := wm.WindowSpec{ID: id, Title: bar.it.Name, Surface: wm.Dock, Dock: dock}
			if dock == "top" {
				spec.Size.H = "2"
			} else {
				spec.Size.W = "16"
			}
			m.syncWindow(id, spec, root)
		}
	}
}

// buttonEvent runs a clicked button: a push-down button toggles and sends its down or up command.
func (m *Layer) buttonEvent(id, world string) bool {
	var hit *pitem
	walkAll(m.items.buttons, func(p *pitem) {
		if strconv.Itoa(p.id) == id && !p.removed {
			hit = p
		}
	})
	if hit == nil || !hit.active() {
		return hit != nil
	}
	cmd := hit.it.Command
	if hit.it.Push {
		hit.push = !hit.push
		if hit.push && hit.it.ButtonDown != "" {
			cmd = hit.it.ButtonDown
		}
		m.markDirty()
		// getButtonState() with no arguments: TConsoleModel::mButtonState, 2 down, 1 up
		m.ws.buttonState = 0
		if hit.push {
			m.ws.buttonState = 1
		}
	}
	if hit.code != nil {
		_, _ = m.call(lua.CallHandler, hit.owner, world, hit.code)
	}
	if cmd != "" {
		m.sendCommand(cmd, world)
	}
	m.emit()
	return true
}

// PackageOwners lists the package owners with something in the runtime (sorted).
func (m *Layer) PackageOwners() []string {
	seen := map[string]bool{}
	for _, l := range [][]*pitem{m.items.trigs, m.items.aliases, m.items.timers, m.items.keys, m.items.buttons, m.items.scripts} {
		for _, p := range l {
			seen[p.owner] = true
		}
	}
	var out []string
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var _ = path.Clean

// TargetFor is the package target of a world's Lua runtime: its Mudlet layer when it has one,
// else the runtime itself (Lua .wpk world packages only; Mudlet packages wait for Mudlet mode).
func TargetFor(rt *lua.Runtime) mpkg.Target {
	for _, e := range rt.Extensions() {
		if l, ok := e.(*Layer); ok && l.ok() {
			return l
		}
	}
	return nativeTarget{rt}
}

type nativeTarget struct{ rt *lua.Runtime }

func (nativeTarget) Mudlet() bool { return false }
func (nativeTarget) LoadMudlet(mpkg.Record, *mpkg.Archive, bool) error {
	return errors.New("this world does not run Mudlet mode")
}
func (t nativeTarget) LoadWPK(rec mpkg.Record, src []byte) error {
	if rec.Lang != "lua" {
		return fmt.Errorf("%s is a %s package; only Lua world packages run from /package so far", rec.Name, rec.Lang)
	}
	if rec.Std != nil {
		return loadStd(t.rt, rec, src)
	}
	t.rt.SetModules(rec.Owner(), rec.Modules)
	t.rt.SetListen(rec.Owner(), rec.Listen)
	if err := t.rt.LoadPackage(rec.Owner(), string(src), rec.Subscribe); err != nil {
		return err
	}
	// start(gnext) (3.3.12) runs in the record's world: gnext:subscribe is called there, and it is
	// refused unless the manifest's <subscribe> list (rec.Subscribe) names the package.
	return t.rt.StartPackage(rec.Owner(), rec.World)
}

// CallExport implements mpkg.Exporter for a world in Mudlet mode.
func (m *Layer) CallExport(world, id, name string, args []any) (any, error) {
	return callExport(m.r, world, id, name, args)
}

// CallExport implements mpkg.Exporter.
func (t nativeTarget) CallExport(world, id, name string, args []any) (any, error) {
	return callExport(t.rt, world, id, name, args)
}

func callExport(rt *lua.Runtime, world, id, name string, args []any) (any, error) {
	v, err := rt.CallExport("pkg:"+id, world, name, args)
	if errors.Is(err, lua.ErrNoExport) {
		return nil, mpkg.ErrNoExport
	}
	return v, err
}

// ExportNames implements mpkg.LinkedExporter.
func (m *Layer) ExportNames(_, id string) ([]string, error) { return exportNames(m.r, id) }

// CallLinkedExport implements mpkg.LinkedExporter.
func (m *Layer) CallLinkedExport(world, id, name string, args []any) (any, error) {
	return callLinked(m.r, world, id, name, args)
}

// ExportNames implements mpkg.LinkedExporter.
func (t nativeTarget) ExportNames(_, id string) ([]string, error) { return exportNames(t.rt, id) }

// CallLinkedExport implements mpkg.LinkedExporter.
func (t nativeTarget) CallLinkedExport(world, id, name string, args []any) (any, error) {
	return callLinked(t.rt, world, id, name, args)
}

func exportNames(rt *lua.Runtime, id string) ([]string, error) {
	names, err := rt.ExportNames("pkg:" + id)
	if errors.Is(err, lua.ErrClosed) {
		return nil, mpkg.ErrNotRunning
	}
	return names, err
}

func callLinked(rt *lua.Runtime, world, id, name string, args []any) (any, error) {
	v, err := rt.CallLinked("pkg:"+id, world, name, args)
	if errors.Is(err, lua.ErrNoExport) {
		return nil, mpkg.ErrNoExport
	}
	return v, err
}

func (t nativeTarget) Unload(rec mpkg.Record, uninstall bool) {
	t.rt.EndPackage(rec.Owner(), uninstall)
	t.rt.Unload(rec.Owner())
}
func (nativeTarget) Owned(string) map[string]int { return nil }

// loadStd runs a package of the standard with its core API (lua.Runtime.LoadStd).
func loadStd(rt *lua.Runtime, rec mpkg.Record, src []byte) error {
	h := rec.Std
	return rt.LoadStd(lua.PackageInfo{ID: rec.Name, Version: rec.Version, World: rec.World, ClientWide: h.ClientWide,
		Dir: rec.Path, Entry: rec.Entry, Allowed: h.Allowed, Ask: h.Ask, Storage: h.Storage, Subscribe: rec.Subscribe, Listen: rec.Listen,
		Modules: rec.Modules, Linked: h.Linked, Libraries: mpkg.LuaModules("", rec.Libs),
		LastRun: h.LastRun, SetLastRun: h.SetLastRun}, string(src))
}
