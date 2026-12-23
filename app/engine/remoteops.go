// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// remoteops.go: what the remote-control inspector reads from and asks of the engine beyond
// inspect.go: the console realms' evaluation, the API table, the Widget Manager's and the Package
// Manager's rows with where things run, and the Package Manager's switches. Nothing here has
// rules of its own: each reads the structures the windows read, or calls the same function the
// window's click calls.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/remotecontrol"
	"github.com/waypointmu/waypointmu/widgetset"
)

// RemoteEval runs code in a world's console realm (lua, js or tf), as the player's own authority,
// and waits for the answer. Never call it on the loop.
func (e *Engine) RemoteEval(lang, world, code string) devtools.Result {
	r := e.devtoolsEval(lang, e.actWorld(world), code) // a relay world's realm is its key's
	r.Lang, r.Session = lang, world
	return r
}

// RemoteABITable is the API table the realms register (the JS shape; Lua has a twin of most).
func (e *Engine) RemoteABITable() (string, []remotecontrol.ABIEntry) {
	out := make([]remotecontrol.ABIEntry, 0, len(js.API))
	for _, x := range js.API {
		out = append(out, remotecontrol.ABIEntry{Kind: string(x.Kind), Name: x.Path, Params: strings.Join(x.Params, ", ")})
	}
	return strconv.Itoa(core.APIVersion), out
}

// windowsOf lists a world's windows whose owner contains id ("" all of them), as inspector rows.
// On the loop.
func (e *Engine) windowsOf(world, id string) []remotecontrol.WidgetWindow {
	out := []remotecontrol.WidgetWindow{}
	if e.sc == nil {
		return out
	}
	m := e.sc.wms[e.attWorldKey(world)]
	if m == nil {
		return out
	}
	for _, w := range m.Windows("") {
		if id != "" && !strings.Contains(string(w.Owner), id) {
			continue
		}
		out = append(out, remotecontrol.WidgetWindow{ID: w.Spec.ID, Owner: string(w.Owner), Title: w.Spec.Title, Surface: string(w.Spec.Surface),
			Dock: w.Spec.Dock, Region: e.userWidgets().RegionFor(string(w.Owner)), Visible: !w.Hidden && !w.Minimised && !w.Hosted(),
			Width: w.Spec.Size.W, Height: w.Spec.Size.H})
	}
	return out
}

// RemoteWidgets is a world's widgets as the Widget Manager lists them, without changing anything
// (the window's own list also reconciles the rules; this only reads).
func (e *Engine) RemoteWidgets(world string) (remotecontrol.WidgetReport, error) {
	rep := remotecontrol.WidgetReport{World: world, Widgets: []remotecontrol.WidgetState{}}
	var err error
	if derr := e.Do(func() {
		if v, ok := e.world(world); ok {
			rep.World = v.Label // answers use the canonical label, whatever form the caller named it by
		}
		key := e.activationKey(world)
		rep.Key = key
		rep.Game = e.gameTypeOf(key)
		var l []widgetset.Status
		if l, err = e.userWidgets().List(key); err != nil {
			return
		}
		for _, st := range l {
			w := remotecontrol.WidgetState{ID: st.ID, Title: st.Title(), Package: st.Package, Script: st.Script, BuiltIn: st.BuiltIn,
				Enabled: st.Enabled, Running: st.Loaded, OnForAll: st.All && st.Enabled, Source: st.Source, Label: st.Label,
				Rules: widgetset.RuleSummary(st.Def, nil), Matched: st.Why, Suggested: st.Suggested, HeldBack: st.Held, Missing: st.Missing,
				Region: st.Region, Windows: []remotecontrol.WidgetWindow{}}
			if st.Activation != nil {
				b, _ := json.Marshal(st.Activation)
				_ = json.Unmarshal(b, &w.Activated)
			}
			switch {
			case st.Script != "":
				for _, win := range e.windowsOf(key, "") {
					if strings.Contains(win.Owner, "loadjs:"+baseName(st.Script)) || strings.Contains(win.Owner, "user~lua:"+st.Script) {
						w.Windows = append(w.Windows, win)
					}
				}
			case st.Package != "":
				w.Windows = e.windowsOf(key, st.Package)
			}
			rep.Widgets = append(rep.Widgets, w)
		}
	}); derr != nil {
		return rep, derr
	}
	return rep, err
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// RemotePackageReport is a world's packages as the Package Manager shows them: its rows for the
// world, with the activation, where the code runs and the widget each declares.
func (e *Engine) RemotePackageReport(world string) (remotecontrol.PackageReport, error) {
	rep := remotecontrol.PackageReport{World: world, Packages: []remotecontrol.PackageRow{}}
	var key string
	_ = e.Do(func() {
		key = e.activationKey(world)
		if v, ok := e.world(world); ok {
			rep.World = v.Label
		}
	})
	rep.Key = key
	items := e.Library([]string{key})
	err := e.Do(func() {
		m := e.pkgManager()
		var aw *attWorld
		if v, ok := e.world(world); ok && v.att != nil {
			aw = v.att
			rep.AttachedTo = aw.relay
		}
		running := map[string]bool{}
		for _, id := range m.Running(key) {
			running[id] = true
		}
		descs := m.WidgetDescriptors()
		needs := installedNeeds(m)
		// a default-on widget package the game holds back (its "never" rule): the row says so
		heldBack := map[string]string{}
		if l, lerr := e.userWidgets().List(key); lerr == nil {
			for _, st := range l {
				if st.Package != "" && st.Source == "held" {
					heldBack[st.Package] = st.Label
				}
			}
		}
		for _, it := range items {
			row := remotecontrol.PackageRow{ID: it.ID, Title: it.Title, Kind: it.Kind, Version: it.Version, Trust: it.Trust, Origin: it.Origin,
				Scope: it.Scope, Shipped: it.Shipped, Restorable: it.Restorable, State: it.State, StateText: it.StateText, Where: it.Where,
				Widget: it.Widget, Realms: []remotecontrol.PackageRealm{}}
			for _, lw := range it.Worlds {
				if lw.World == key || lw.World == world {
					row.WorldState, row.WorldWhy = lw.State, lw.Why
					row.Enabled = lw.State != "inactive" && lw.State != "excluded"
				}
			}
			row.CodeRunning = running[it.ID] || row.WorldState == "running"
			if raw, ok := descs[it.ID]; ok {
				row.Descriptor = raw
				if d, ok := widgetset.ParseDescriptor(it.ID, raw); ok {
					row.WidgetID = d.ID
				}
			}
			if mpkg.IsStdID(it.ID) {
				a := m.PackageActivation(key, it.ID)
				switch {
				case a.Suspended:
					row.Disabled = "switched off everywhere"
				case a.Removed:
					row.Disabled = "removed from this world"
				case a.Choice == "off":
					row.Disabled = "you turned it off here"
				case !a.Active && it.Shipped:
					row.Disabled = "comes with WaypointMU; not switched on here"
				}
			}
			if why, ok := heldBack[it.ID]; ok {
				row.Enabled, row.Disabled = false, why
			}
			if it.Default != nil {
				row.Default, row.DefaultWhy = it.Default.Text, it.Default.Reason
			}
			switch {
			case it.Restorable:
				row.Disabled = "not installed: comes with WaypointMU (restore it)"
			case row.WorldState == "failed" || row.WorldState == "breached" || row.WorldState == "stopped":
				row.Disabled = row.WorldState + ": " + row.WorldWhy
			}
			row.Realms = append(row.Realms, remotecontrol.PackageRealm{Realm: "client", Running: row.CodeRunning,
				Note: "this computer's engine runs a package for the world, a relay's world included"})
			if aw != nil {
				row.Realms = append(row.Realms, remotecontrol.PackageRealm{Realm: "relay",
					Note: "the relay's own engine runs its scripts for the session when no client controls it; it is not inspectable from here (see control)"})
			}
			reqs, deps := needs.of(it.ID)
			for _, n := range reqs {
				row.Requires = append(row.Requires, remotecontrol.PackageNeed{ID: n.ID, Range: n.Range, Kind: n.Kind, Optional: n.Optional})
			}
			row.Dependents = deps
			rep.Packages = append(rep.Packages, row)
		}
	})
	return rep, err
}

// RemotePackageOp runs one of the Package Manager's operations, by the window's own function.
func (e *Engine) RemotePackageOp(op, id, world string) (string, error) {
	switch op {
	case "activate", "deactivate", "global-on", "global-off", "restore":
	case "scope-global":
		// "Run client-wide": a re-activation the client-level prompt approved (the caller asked the person)
		return e.LibraryOp(LibOp{Op: "scope", ID: id, Arg: "global", Approved: true})
	default:
		return "", fmt.Errorf("not a switch: %s", op)
	}
	if (op == "activate" || op == "deactivate") && world == "" {
		return "", errors.New("which world?")
	}
	return e.LibraryOp(LibOp{Op: op, ID: id, World: world})
}

// RemoteSetVar sets a TinyFugue global or a world's setting by the player's authority (the
// remote-control server allows it only while acting is on).
func (e *Engine) RemoteSetVar(scope, world, name, value string) error {
	var err error
	if derr := e.Do(func() {
		switch scope {
		case "tf":
			if !validVarName(name) {
				err = fmt.Errorf("%q is not a variable name", name)
				return
			}
			e.in.SetVar(name, value)
		case "settings":
			if world == "" {
				err = errors.New("settings: which world?")
				return
			}
			ss := scriptSettings{e}
			if err = ss.book().Set(e.activationKey(world), name, value); err == nil {
				ss.save()
			}
		default:
			err = fmt.Errorf("scope is tf or settings, not %q", scope)
		}
		if err == nil {
			e.stateChanged("vars")
			e.stateChanged("worlds")
		}
	}); derr != nil {
		return derr
	}
	return err
}

func validVarName(n string) bool {
	if n == "" || len(n) > 128 {
		return false
	}
	for _, r := range n {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// stateChanged tells the watchers of the app-state tree, if anything made one, that the state at
// prefix may have changed. On the loop.
func (e *Engine) stateChanged(prefix string) {
	stateMu.Lock()
	r := stateRegs[e]
	stateMu.Unlock()
	if r != nil {
		r.Changed(prefix)
	}
}

// RemoteResetRealm gives a world's console realm a clean start: Lua forgets the globals the
// console made, JavaScript's console realm is closed and made again on the next evaluation.
func (e *Engine) RemoteResetRealm(lang, world string) error {
	world = e.actWorld(world)
	var err error
	if derr := e.Do(func() {
		switch lang {
		case "lua":
			if e.sc == nil {
				return
			}
			if rt, ok := e.sc.lua.Lookup(world); ok {
				rt.ResetConsole()
			}
		case "js":
			if e.sc != nil {
				if r := e.sc.console[world]; r != nil {
					delete(e.sc.console, world)
					r.Close()
				}
			}
		case "tf":
		default:
			err = fmt.Errorf("no realm for %q", lang)
		}
	}); derr != nil {
		return derr
	}
	return err
}
